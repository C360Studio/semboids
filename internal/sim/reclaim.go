package sim

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/c360studio/semengine/graph"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semboids/internal/boidgraph"
)

const (
	// reclaimPoll is the fence waiter's cadence while reclaims are pending.
	reclaimPoll = 250 * time.Millisecond
	// appliedReadTimeout bounds one appliedSequence request.
	appliedReadTimeout = 2 * time.Second
)

// boidFencer is the slice of boidgraph.Publisher a reclaim needs: stop
// publishing the boid that physics removal number removal takes out, and
// return once no batch carrying it can still start; and hold the boid's key
// closed to a later boid on the same ID until the reclaim's lifetime ends.
type boidFencer interface {
	Fence(ctx context.Context, id uint32, removal uint64) error
	keyGate
}

// markerPublisher publishes a fence marker and reports the stream sequence the
// stream gave it (*natsclient.Client satisfies it).
type markerPublisher interface {
	PublishToStreamWithAck(ctx context.Context, subject string, data []byte) (*jetstream.PubAck, error)
}

// appliedRequester is the request/reply slice the fence waiter uses to ask
// graph-ingest's supported appliedSequence verb (*natsclient.Client satisfies
// it). SemBoids never reads GRAPH_INGEST_APPLIED_SEQ itself (design Q2).
type appliedRequester interface {
	RequestClassified(ctx context.Context, subject string, data []byte, timeout time.Duration) ([]byte, error)
}

// appliedSequenceSubject is the appliedSequence verb's subject, taken from
// SemEngine's verb table rather than spelled here.
var appliedSequenceSubject = func() string {
	for _, v := range graph.QueryVerbs() {
		if v.Responder == graph.ResponderGraphIngest && v.Name == "appliedSequence" {
			return v.Subject
		}
	}
	panic("semengine graph.QueryVerbs has no graph-ingest appliedSequence verb")
}()

// pendingReclaim is one culled boid waiting for its fence to apply. seq 0
// means the marker publish failed: the boid is held, never released, until
// the next start re-fences it (design D2). id and gen name the key lifetime
// the delete completes (design D5).
type pendingReclaim struct {
	entityID string
	stream   string
	seq      uint64
	id       uint32
	gen      uint64
}

// gaugeSetter is the slice of a Prometheus gauge the queue writes.
type gaugeSetter interface{ Set(float64) }

// reclaimQueue holds the pending reclaims, written by drain-pool goroutines
// and read by the one waiter. gauge (nil without metrics) is set under the
// same lock as the map, so concurrent adds and removes cannot leave it
// reporting a stale size.
type reclaimQueue struct {
	mu      sync.Mutex
	pending map[string]pendingReclaim
	gauge   gaugeSetter
	wake    chan struct{}
}

func newReclaimQueue(gauge gaugeSetter) *reclaimQueue {
	return &reclaimQueue{pending: make(map[string]pendingReclaim), gauge: gauge, wake: make(chan struct{}, 1)}
}

// setGaugeLocked reports the map's size; the caller holds q.mu.
func (q *reclaimQueue) setGaugeLocked() {
	if q.gauge != nil {
		q.gauge.Set(float64(len(q.pending)))
	}
}

func (q *reclaimQueue) add(p pendingReclaim) {
	q.mu.Lock()
	q.pending[p.entityID] = p
	q.setGaugeLocked()
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *reclaimQueue) remove(entityID string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	delete(q.pending, entityID)
	q.setGaugeLocked()
}

func (q *reclaimQueue) list() []pendingReclaim {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]pendingReclaim, 0, len(q.pending))
	for _, p := range q.pending {
		out = append(out, p)
	}
	return out
}

// fenceReclaim runs on a drain-pool slot for each observed cull: the
// publisher stops carrying the boid, then one fence marker is published and
// its stream sequence F recorded. The delete waits for the waiter to see the
// boid applied through F (add-cull-fence D1, D2).
func (c *Component) fenceReclaim(ctx context.Context, id uint32, gen, removal uint64, entityID string) {
	if err := c.fencer.Fence(ctx, id, removal); err != nil {
		return // shutting down; the next start's initial sync re-fences it
	}
	p := pendingReclaim{entityID: entityID, id: id, gen: gen}
	now := time.Now()
	data, err := boidgraph.MarshalFenceMarker(entityID, strconv.FormatInt(now.UnixNano(), 10), now)
	if err == nil {
		var ack *jetstream.PubAck
		if ack, err = c.markers.PublishToStreamWithAck(ctx, boidgraph.FenceSubject, data); err == nil {
			p.stream, p.seq = ack.Stream, ack.Sequence
		}
	}
	if err != nil {
		c.metrics.observeFenceError()
		c.logger.Warn("reclaim fence: marker not published; boid held until restart",
			slog.String("entity", entityID), slog.String("error", err.Error()))
	}
	c.reclaims.add(p)
}

// runReclaimWaiter polls pending reclaims every reclaimPoll while any are
// pending, and sleeps otherwise.
func (c *Component) runReclaimWaiter(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.reclaims.wake:
		}
		ticker := time.NewTicker(reclaimPoll)
		for len(c.reclaims.list()) > 0 {
			select {
			case <-ctx.Done():
				ticker.Stop()
				return
			case <-ticker.C:
			}
			c.pollReclaims(ctx)
		}
		ticker.Stop()
	}
}

// pollReclaims asks graph-ingest once per pending boid whether its input at
// F, or a newer one, is applied in the stream's current generation, and hands
// each released boid to today's fenced delete. Not reached, a read error and a
// failed marker publish all hold the boid; no absence of state licenses a
// delete (design D2, D3). SemEngine answers "nothing recorded" and "not yet
// applied" alike (reached false), so both are held and gauged; only failed
// reads and publishes are counted as errors.
func (c *Component) pollReclaims(ctx context.Context) {
	for _, p := range c.reclaims.list() {
		if p.seq == 0 {
			continue
		}
		reached, err := c.appliedThrough(ctx, p)
		if err != nil {
			c.metrics.observeFenceError()
			c.logger.Debug("reclaim fence: applied-sequence read failed; holding",
				slog.String("entity", p.entityID), slog.String("error", err.Error()))
			continue
		}
		if !reached {
			continue
		}
		c.reclaims.remove(p.entityID)
		c.drainPool.submit(ctx, func() {
			if c.deleteEntity(ctx, p.entityID) {
				ended, parked := c.lifetimes.deleteCompleted(p.id, p.gen, c.keyGate())
				c.resumeSuccessor(p.id, ended, parked)
			}
		})
	}
}

// appliedThrough asks graph-ingest's appliedSequence verb about p.
func (c *Component) appliedThrough(ctx context.Context, p pendingReclaim) (bool, error) {
	req, err := json.Marshal(graph.AppliedSequenceRequest{EntityID: p.entityID, Stream: p.stream, Sequence: p.seq})
	if err != nil {
		return false, err
	}
	reply, err := c.applied.RequestClassified(ctx, appliedSequenceSubject, req, appliedReadTimeout)
	if err != nil {
		return false, err
	}
	var resp graph.AppliedSequenceResponse
	if err := json.Unmarshal(reply, &resp); err != nil {
		return false, fmt.Errorf("decode appliedSequence reply: %w", err)
	}
	return resp.Reached, nil
}
