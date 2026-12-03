package boidgraph

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/pkg/projection"

	"github.com/c360studio/semboids/internal/flock"
)

// Snapshot is one derived flock state handed from the sim's tick loop to
// the publisher goroutine. All data is copied — nothing references engine
// buffers.
type Snapshot struct {
	Tick  uint64
	At    time.Time
	Boids []BoidState
	// RemovalsApplied numbers the last staged physics removal applied before
	// this snapshot was taken; a fence scopes its exclusion with it.
	RemovalsApplied uint64
}

// StreamPublisher is the JetStream slice of the NATS client the publisher
// needs: one snapshot's boid entities are published as a single async batch
// (gh#470, semstreams beta.138) — pipelined past the per-ack RTT ceiling and
// joined on all acks before returning, so per-subject order is preserved.
type StreamPublisher interface {
	PublishBatchToStream(ctx context.Context, subject string, msgs [][]byte) error
}

// NeighborReconciler is the slice of the projection mutation client used on a
// boid's non-empty→empty neighbor transition. The stream-upsert path
// (MergeEntity/MergeTriples) is add/merge-only and cannot express now-zero: an
// arrival carrying no flock.neighbor.of triple leaves the resident edges in
// place (correct multi-writer merge; re-verified against beta.160 source —
// the fact-projection lane validates but still merges). A Reconcile with an
// empty desired set over the neighbor group is the beta.160 typed replacement
// for the removed graph.mutation.triple.remove (semstreams#578, resolved).
// The client exact-reads internally and never retries for the caller.
type NeighborReconciler interface {
	Reconcile(ctx context.Context, request projection.ReconcileMutation) (projection.MutationReceipt, error)
}

// Publisher consumes snapshots from a bounded buffer and publishes boid
// Graphables to graph-ingest. The producer side never blocks: Offer drops
// when the buffer is full (drop-oldest-in-spirit: the stale pending
// snapshot is superseded only by physics time, so dropping the new one is
// equivalent one tick later) and counts the drop.
type Publisher struct {
	pub        StreamPublisher
	reconciler NeighborReconciler
	logger     *slog.Logger
	orgID      string
	platform   string
	metrics    *publisherMetrics

	ch chan Snapshot
	// fence carries cull fence requests to Run. Unbuffered: a send completes
	// only when Run receives it between snapshots (add-cull-fence D1).
	fence chan fenceRequest

	published atomic.Uint64 // boid entities published
	snapshots atomic.Uint64 // snapshots fully published
	dropped   atomic.Uint64 // snapshots dropped at Offer

	// prevHadNeighbors tracks which boids had neighbors in the previous
	// snapshot. It is read and written only on the coordinator goroutine
	// (Run → publishSnapshot's post-join loop) — so no locking (D1).
	prevHadNeighbors map[uint32]bool

	// excluded maps a fenced (culled) boid ID to its physics removal number:
	// the boid is omitted from every snapshot marshalled after the fence whose
	// RemovalsApplied is below it, so only the culled boid is hidden, never a
	// later boid handed the same ID. An entry is dropped once a snapshot at or
	// past its removal is published. Run goroutine only, so no locking.
	excluded map[uint32]uint64

	// closed holds boid IDs whose graph key is held for an earlier boid's
	// reclaim (add-cull-fence D5): any boid on such an ID is omitted from
	// snapshots and neighbor reconciles until OpenKey. Written by the sim's
	// cull watcher and reclaim workers, read once per snapshot by Run.
	closedMu sync.Mutex
	closed   map[uint32]bool
}

// fenceRequest is one Fence call: the boid and its physics removal number.
type fenceRequest struct {
	id      uint32
	removal uint64
}

// hidden reports whether boid id is fenced out of snapshot s: its key is
// closed, or s was taken before the fenced boid's removal applied.
func (p *Publisher) hidden(s *Snapshot, id uint32, closed map[uint32]bool) bool {
	if closed[id] {
		return true
	}
	removal, ok := p.excluded[id]
	return ok && s.RemovalsApplied < removal
}

// CloseKey holds boid id's graph key: no snapshot marshalled from now on
// writes that ID and it gets no neighbor reconcile, until OpenKey. A batch
// already marshalled is not recalled; Fence is the barrier for the culled
// boid itself. Non-blocking, so the cull watcher can call it inline.
func (p *Publisher) CloseKey(id uint32) {
	p.closedMu.Lock()
	p.closed[id] = true
	p.closedMu.Unlock()
}

// OpenKey releases boid id's graph key once the earlier boid's delete has
// completed: a later boid on that ID publishes again, while snapshots taken
// before the earlier boid's removal stay fenced out.
func (p *Publisher) OpenKey(id uint32) {
	p.closedMu.Lock()
	delete(p.closed, id)
	p.closedMu.Unlock()
}

// closedKeys copies the closed set for one snapshot.
func (p *Publisher) closedKeys() map[uint32]bool {
	p.closedMu.Lock()
	defer p.closedMu.Unlock()
	if len(p.closed) == 0 {
		return nil
	}
	out := make(map[uint32]bool, len(p.closed))
	for id := range p.closed {
		out[id] = true
	}
	return out
}

// NewPublisher creates a Publisher with a small buffer (capacity 2: one in
// flight, one pending). reg may be nil (tests), which disables the Prometheus
// pipeline metrics.
func NewPublisher(pub StreamPublisher, reconciler NeighborReconciler, orgID, platform string, reg *metric.MetricsRegistry, logger *slog.Logger) *Publisher {
	if logger == nil {
		logger = slog.Default()
	}
	return &Publisher{
		pub:              pub,
		reconciler:       reconciler,
		logger:           logger,
		orgID:            orgID,
		platform:         platform,
		metrics:          newPublisherMetrics(reg),
		ch:               make(chan Snapshot, 2),
		fence:            make(chan fenceRequest),
		prevHadNeighbors: make(map[uint32]bool),
		excluded:         make(map[uint32]uint64),
		closed:           make(map[uint32]bool),
	}
}

// Offer hands a snapshot to the publisher without blocking. Returns false
// (and counts a drop) when the buffer is full.
func (p *Publisher) Offer(s Snapshot) bool {
	select {
	case p.ch <- s:
		return true
	default:
		p.dropped.Add(1)
		p.metrics.incDropped()
		return false
	}
}

// Counts returns (snapshots published, boid entities published, snapshots
// dropped).
func (p *Publisher) Counts() (snapshots, entities, dropped uint64) {
	return p.snapshots.Load(), p.published.Load(), p.dropped.Load()
}

// Fence stops the publisher from publishing the boid id that physics removal
// number removal takes out, and returns once no batch carrying it can still
// reach the stream: Run takes the request only between snapshots, so the
// in-flight batch has returned, and it records the exclusion before it
// marshals the next snapshot, queued ones included. Snapshots taken after the
// removal applied (RemovalsApplied >= removal) are not filtered: they cannot
// carry the culled boid, and a boid there with the same ID is a new one. It
// returns ctx.Err() when ctx ends first (including when Run is not running).
// The tick loop and Offer are untouched.
func (p *Publisher) Fence(ctx context.Context, id uint32, removal uint64) error {
	select {
	case p.fence <- fenceRequest{id: id, removal: removal}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Run consumes and publishes snapshots until ctx is cancelled.
//
// INVARIANT (D1/D2): snapshots are consumed strictly one at a time —
// publishSnapshot dispatches a whole snapshot as one async batch and joins on
// every ack before returning, so every publish for snapshot N completes
// before snapshot N+1 begins. Each boid appears at most once per snapshot and
// all publish to one subject (in-order per connection), so no entity's
// updates can reorder across snapshots. A future "pipeline snapshots" change
// that consumed concurrently would break this and the ordering test in
// publisher_test.go pins it.
//
// A pending fence request is taken before the next snapshot (select alone
// picks at random), so a snapshot queued when the fence was asked for never
// carries the fenced boid.
func (p *Publisher) Run(ctx context.Context) {
	for {
		select {
		case req := <-p.fence:
			p.exclude(req)
			continue
		default:
		}
		select {
		case <-ctx.Done():
			return
		case s := <-p.ch:
			p.publishSnapshot(ctx, s)
		case req := <-p.fence:
			p.exclude(req)
		}
	}
}

// exclude records a fenced boid; Run goroutine only.
func (p *Publisher) exclude(req fenceRequest) {
	p.excluded[req.id] = req.removal
	delete(p.prevHadNeighbors, req.id)
}

// publishSnapshot marshals every boid as a BaseMessage-wrapped Graphable and
// publishes the whole snapshot as one async batch, then issues predicate
// removals for boids whose neighbor sets emptied.
//
// The batch (gh#470's PublishBatchToStream) pipelines all the snapshot's
// publishes past the per-ack RTT ceiling — the instrument sits two orders
// above any plausible substrate melt (D2) — and waits for every ack before
// returning, holding the one-snapshot-at-a-time invariant. Stateful
// bookkeeping (prevHadNeighbors + removals) then runs on this coordinator
// goroutine after the batch joins.
func (p *Publisher) publishSnapshot(ctx context.Context, s Snapshot) {
	start := time.Now()
	closed := p.closedKeys()

	msgs := make([][]byte, 0, len(s.Boids))
	for i := range s.Boids {
		b := s.Boids[i]
		if p.hidden(&s, b.ID, closed) {
			continue
		}
		entity := &Entity{
			Boid: b, OrgID: p.orgID, Platform: p.platform,
			Tick: s.Tick, ObservedAt: s.At,
		}
		baseMsg := message.NewBaseMessage(entity.Schema(), entity, SnapshotSource)
		data, err := json.Marshal(baseMsg)
		if err != nil {
			p.logger.Error("marshal boid entity", slog.Uint64("boid", uint64(b.ID)), slog.Any("error", err))
			continue
		}
		msgs = append(msgs, data)
	}

	if err := p.pub.PublishBatchToStream(ctx, IngestSubject, msgs); err != nil {
		// A batch error means a connection fault or some acks failed; the
		// counters below only advance on a fully-acked batch so achieved-rate
		// metrics never overcount a partial melt window.
		p.logger.Warn("publish snapshot batch",
			slog.Uint64("tick", s.Tick), slog.Int("boids", len(msgs)), slog.Any("error", err))
	} else {
		p.published.Add(uint64(len(msgs)))
		p.metrics.addEntities(len(msgs))
	}

	// Coordinator-only: neighbor-empty transitions. prevHadNeighbors is read
	// and written on this single goroutine, so no locking (D1).
	for i := range s.Boids {
		b := s.Boids[i]
		if p.hidden(&s, b.ID, closed) {
			delete(p.prevHadNeighbors, b.ID)
			continue // a culled or held boid gets no neighbor reconcile either
		}
		had := p.prevHadNeighbors[b.ID]
		has := len(b.Neighbors) > 0
		if had && !has {
			p.clearNeighbors(ctx, b.ID)
		}
		p.prevHadNeighbors[b.ID] = has
	}

	// Every later snapshot is at or past these removals: their boids are gone.
	for id, removal := range p.excluded {
		if s.RemovalsApplied >= removal {
			delete(p.excluded, id)
		}
	}

	p.snapshots.Add(1)
	p.metrics.incSnapshot()
	p.metrics.observeDuration(time.Since(start).Seconds())
}

// neighborClearRetries bounds the clear's retry loop. A retried Reconcile
// re-reads the authoritative revision inside the client, so each attempt is
// self-repairing; conflicts here come from the boid's own in-flight snapshot
// writes and drain within a snapshot period.
const neighborClearRetries = 3

// clearNeighbors reconciles a boid's neighbor group to empty after its
// neighbor set transitioned non-empty→empty — the stream merge cannot express
// now-zero (see NeighborReconciler). Retry policy per design D2: retry
// definite non-commits (revision conflict, no responder), treat a missing
// entity as already-clear (reclaim raced us), and never blind-retry an
// ambiguous outcome. Exhaustion or ambiguity is logged and counted; the count
// sentinel (flock.neighbor.count=0) plus the next emptying transition bound
// the visible staleness.
func (p *Publisher) clearNeighbors(ctx context.Context, id uint32) {
	if p.reconciler == nil {
		return
	}
	req := projection.ReconcileMutation{
		Contract: NeighborContractName,
		Group:    NeighborGroup,
		EntityID: BoidEntityID(p.orgID, p.platform, id),
		Metadata: projection.MutationMetadata{Source: SnapshotSource},
	}
	for attempt := 1; attempt <= neighborClearRetries; attempt++ {
		_, err := p.reconciler.Reconcile(ctx, req)
		if err == nil {
			return
		}
		var me *projection.MutationError
		if errors.As(err, &me) {
			switch me.Kind {
			case projection.MutationNotFound:
				return // entity already reclaimed — nothing to clear
			case projection.MutationRevisionConflict, projection.MutationUnavailable:
				if attempt < neighborClearRetries {
					continue // definite non-commit — safe to retry
				}
			case projection.MutationCommitUnknown:
				p.logger.Warn("clear emptied neighbor set: ambiguous outcome, not retried",
					slog.Uint64("boid", uint64(id)), slog.Any("error", err))
				p.metrics.incNeighborClearFailure()
				return
			}
		}
		p.logger.Warn("clear emptied neighbor set",
			slog.Uint64("boid", uint64(id)), slog.Int("attempts", attempt), slog.Any("error", err))
		p.metrics.incNeighborClearFailure()
		return
	}
}

// BuildSnapshot copies engine state into a Snapshot (the engine buffer is
// only valid until the next tick — everything is copied out). neighbors
// maps boid ID to neighbor IDs (from flock.Engine.SnapshotNeighbors, whose
// slices are already fresh allocations).
func BuildSnapshot(tick uint64, at time.Time, boids []flock.Boid, neighbors map[uint32][]uint32) Snapshot {
	states := make([]BoidState, len(boids))
	for i, b := range boids {
		states[i] = BoidState{
			ID: b.ID, X: b.Pos.X, Y: b.Pos.Y, VX: b.Vel.X, VY: b.Vel.Y,
			Neighbors: neighbors[b.ID],
		}
	}
	return Snapshot{Tick: tick, At: at, Boids: states}
}
