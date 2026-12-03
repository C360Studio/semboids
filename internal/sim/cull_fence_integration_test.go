//go:build integration

package sim

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/payloadregistry"
	"github.com/c360studio/semengine/pkg/lifecycle"
	"github.com/c360studio/semengine/pkg/projection"
	graphingest "github.com/c360studio/semengine/processor/graph-ingest"
	"github.com/c360studio/semengine/types"
	natspkg "github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semboids/internal/boidgraph"
	"github.com/c360studio/semboids/internal/natstest"
	"github.com/c360studio/semboids/internal/payloads"
)

// The cull fence's qualifier (add-cull-fence D4, task 2.3). Each schedule runs
// the sim's own fence (fenceReclaim, the reclaim waiter, the cull watcher)
// against a real graph-ingest with two lanes and a short ack wait, asserts its
// precondition, and on a missed precondition retries with a larger burst
// before reporting the schedule inconclusive.

const (
	fenceOrg      = "c360"
	fencePlatform = "semboids"
	// fenceAckWait is short so a delivery queued on a busy lane outlives it.
	fenceAckWait = "100ms"
	// fenceLanes is graph-ingest's lane count: the boid's lane and one other.
	fenceLanes = 2
	// fenceAttempts bounds the retries of a schedule whose precondition missed.
	fenceAttempts = 3
)

// fenceKey is boid id's entity ID.
func fenceKey(id uint32) string { return boidgraph.BoidEntityID(fenceOrg, fencePlatform, id) }

// laneOf is graph-ingest's lane for an entity ID: FNV-1a 64 over the ID mod
// the lane count (semengine internal/dispatch/keyed_pool.go laneFor).
func laneOf(entityID string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(entityID))
	return h.Sum64() % fenceLanes
}

// laneIDs returns n boid IDs from start up whose entities are on boid
// target's lane (same) or on the other lane.
func laneIDs(target uint32, same bool, start uint32, n int) []uint32 {
	want := laneOf(fenceKey(target))
	ids := make([]uint32, 0, n)
	for id := start; len(ids) < n; id++ {
		if (laneOf(fenceKey(id)) == want) == same {
			ids = append(ids, id)
		}
	}
	return ids
}

// snapshotBytes renders one boid snapshot message at position x with
// neighbors neighbor edges (more edges, a slower write).
func snapshotBytes(t *testing.T, id uint32, x float64, neighbors int) []byte {
	t.Helper()
	ns := make([]uint32, neighbors)
	for i := range ns {
		ns[i] = uint32(i)
	}
	e := &boidgraph.Entity{Boid: boidgraph.BoidState{ID: id, X: x, Neighbors: ns}, OrgID: fenceOrg, Platform: fencePlatform, Tick: 1, ObservedAt: time.Now()}
	data, err := json.Marshal(message.NewBaseMessage(e.Schema(), e, boidgraph.SnapshotSource))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// ingestLogs keeps graph-ingest's late-path debug lines: entity ID, sequence and
// which of the two outcomes the lane took.
type ingestLogs struct {
	mu    sync.Mutex
	lines []lateLine
	attrs []slog.Attr
}

type lateLine struct {
	entity string
	seq    uint64
	absent bool // dropped because the entity is absent, else applied late
}

func (l *ingestLogs) Enabled(context.Context, slog.Level) bool { return true }

func (l *ingestLogs) Handle(ctx context.Context, r slog.Record) error {
	// graph-ingest's warnings and errors (a Nak'd or failed delivery) stay
	// visible, so a failed schedule shows what graph-ingest did.
	if r.Level >= slog.LevelWarn {
		_ = slog.Default().Handler().Handle(ctx, r)
	}
	if !strings.HasPrefix(r.Message, "graph-ingest: input older than the newest applied") {
		return nil
	}
	line := lateLine{absent: strings.Contains(r.Message, "entity is absent")}
	r.Attrs(func(a slog.Attr) bool {
		switch a.Key {
		case "entity_id":
			line.entity = a.Value.String()
		case "seq":
			line.seq = a.Value.Uint64()
		}
		return true
	})
	l.mu.Lock()
	l.lines = append(l.lines, line)
	l.mu.Unlock()
	return nil
}

func (l *ingestLogs) WithAttrs([]slog.Attr) slog.Handler { return l }
func (l *ingestLogs) WithGroup(string) slog.Handler      { return l }

// late reports how graph-ingest settled entity's input at seq late, if it did.
func (l *ingestLogs) late(entity string, seq uint64) (absent, seen bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, line := range l.lines {
		if line.entity == entity && line.seq == seq {
			return line.absent, true
		}
	}
	return false, false
}

// deleteWitness wraps the reclaimer and keeps the entity state the delete was
// issued against: the authoritative read that preceded it.
type deleteWitness struct {
	inner    entityReclaimer
	mu       sync.Mutex
	lastRead map[string]graph.EntityState
	atDelete map[string]graph.EntityState
	deleted  map[string]bool  // a delete returned success
	lastErr  map[string]error // the latest delete error, for the report
}

func (w *deleteWitness) ReadAuthoritative(ctx context.Context, id string) (*graph.ExactEntity, error) {
	exact, err := w.inner.ReadAuthoritative(ctx, id)
	if err == nil {
		w.mu.Lock()
		w.lastRead[id] = *exact.Entity.Clone()
		w.mu.Unlock()
	}
	return exact, err
}

func (w *deleteWitness) Delete(ctx context.Context, req projection.DeleteMutation) (projection.MutationReceipt, error) {
	w.mu.Lock()
	w.atDelete[req.EntityID] = w.lastRead[req.EntityID]
	w.mu.Unlock()
	receipt, err := w.inner.Delete(ctx, req)
	w.mu.Lock()
	if err == nil {
		w.deleted[req.EntityID] = true
	} else {
		w.lastErr[req.EntityID] = err
	}
	w.mu.Unlock()
	return receipt, err
}

// awaitDeleted waits, within ctx, for the reclaim worker's delete of id to
// return success, and fails with the last delete error otherwise. Draining
// the stream does not join that worker, so tests wait on its result.
func (w *deleteWitness) awaitDeleted(t *testing.T, ctx context.Context, id string) {
	t.Helper()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		w.mu.Lock()
		ok, last := w.deleted[id], w.lastErr[id]
		w.mu.Unlock()
		if ok {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("the reclaim's delete of %s never succeeded (last delete error: %v): %v", id, last, ctx.Err())
		case <-tick.C:
		}
	}
}

func (w *deleteWitness) deletedFrom(id string) (graph.EntityState, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	s, ok := w.atDelete[id]
	return s, ok
}

// objects returns the objects of predicate in s.
func objects(s graph.EntityState, predicate string) []any {
	var out []any
	for _, tr := range s.Triples {
		if tr.Predicate == predicate {
			out = append(out, tr.Object)
		}
	}
	return out
}

// hasX reports whether s carries flock.position.x = x.
func hasX(s graph.EntityState, x float64) bool {
	for _, o := range objects(s, "flock.position.x") {
		if f, ok := o.(float64); ok && f == x {
			return true
		}
	}
	return false
}

// ackFloorRequester is the negative control's release (design D2 d): reached
// once the consumer's acknowledgement floor is at or past the fence.
type ackFloorRequester struct{ consumer jetstream.Consumer }

func (a ackFloorRequester) RequestClassified(ctx context.Context, _ string, data []byte, _ time.Duration) ([]byte, error) {
	var req graph.AppliedSequenceRequest
	if err := json.Unmarshal(data, &req); err != nil {
		return nil, err
	}
	info, err := a.consumer.Info(ctx)
	if err != nil {
		return nil, err
	}
	return json.Marshal(graph.AppliedSequenceResponse{Reached: info.AckFloor.Stream >= req.Sequence})
}

type fenceRig struct {
	nc        *natsclient.Client
	mgr       *lifecycle.Manager
	mutations *projection.MutationClient
	witness   *deleteWitness
	logs      *ingestLogs
	consumer  jetstream.Consumer
	c         *Component
}

// newFenceRig boots graph-ingest (two lanes, fenceAckWait, maxDeliver) on a
// fresh broker and a sim Component holding only the cull fence's parts.
func newFenceRig(t *testing.T, ctx context.Context, maxDeliver int, negativeControl bool) *fenceRig {
	t.Helper()
	nc := natstest.New(t)
	natstest.CreateStream(t, nc, "ENTITY", "entity.>")
	reg := payloadregistry.New()
	if err := payloads.Register(reg); err != nil {
		t.Fatal(err)
	}
	registry := component.NewRegistry()
	if err := graphingest.Register(registry); err != nil {
		t.Fatal(err)
	}
	logs := &ingestLogs{}
	deps := component.Dependencies{NATSClient: nc, PayloadRegistry: reg, Logger: slog.New(logs),
		Platform: types.PlatformMeta{Org: fenceOrg, Platform: fencePlatform}}
	startLifecycleComponent(t, ctx, registry, deps, "graph-ingest-fence", "graph-ingest", map[string]any{
		"ingest_lanes": fenceLanes,
		"ports": map[string]any{
			"inputs": []map[string]any{
				{"name": "entity_stream", "config": map[string]any{"kind": "jetstream", "stream_name": "ENTITY",
					"subjects": []any{"entity.>"}, "ack_wait": fenceAckWait, "max_deliver": maxDeliver}},
				{"name": "graph_mutations", "required": true, "config": map[string]any{"kind": "nats-request", "subject": "graph.mutation.>", "interface": map[string]any{"type": "semengine.graph.mutation", "version": "v1"}}},
			},
			"outputs": []map[string]any{{"name": "entity_states", "config": map[string]any{"kind": "kv-write", "bucket": "ENTITY_STATES"}}},
		},
	})
	mutations, err := projection.NewMutationClient(projection.MutationClientConfig{NATS: nc, Contracts: []projection.Contract{boidgraph.NeighborContract()}})
	if err != nil {
		t.Fatal(err)
	}
	mgr := lifecycle.NewManager(nc, slog.Default())
	if err := mgr.Register(boidgraph.BoidWorkflow()); err != nil {
		t.Fatal(err)
	}
	js, err := nc.JetStream()
	if err != nil {
		t.Fatal(err)
	}
	stream, err := js.Stream(ctx, "ENTITY")
	if err != nil {
		t.Fatal(err)
	}
	var consumer jetstream.Consumer
	for name := range stream.ConsumerNames(ctx).Name() {
		if consumer, err = stream.Consumer(ctx, name); err != nil {
			t.Fatal(err)
		}
	}
	if consumer == nil {
		t.Fatal("graph-ingest bound no ENTITY consumer")
	}

	witness := &deleteWitness{inner: mutations, lastRead: map[string]graph.EntityState{}, atDelete: map[string]graph.EntityState{}, deleted: map[string]bool{}, lastErr: map[string]error{}}
	pub := boidgraph.NewPublisher(nc, mutations, fenceOrg, fencePlatform, nil, slog.Default())
	c := &Component{
		logger: slog.Default(), org: fenceOrg, platform: fencePlatform,
		publisher: pub, fencer: pub, markers: nc, applied: nc,
		reclaimer: witness, buckets: nc, reclaims: newReclaimQueue(nil),
		drainPool: newDrainPool(defaultDrainConcurrency), population: newPopulationState(0, 0),
	}
	if negativeControl {
		c.applied = ackFloorRequester{consumer: consumer}
	}
	runCtx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Go(func() { pub.Run(runCtx) })
	wg.Go(func() { c.runReclaimWaiter(runCtx) })
	t.Cleanup(func() { cancel(); wg.Wait(); c.drainPool.wait() })
	return &fenceRig{nc: nc, mgr: mgr, mutations: mutations, witness: witness, logs: logs, consumer: consumer, c: c}
}

func (r *fenceRig) publish(t *testing.T, ctx context.Context, data []byte) uint64 {
	t.Helper()
	ack, err := r.nc.PublishToStreamWithAck(ctx, boidgraph.IngestSubject, data)
	if err != nil {
		t.Fatal(err)
	}
	return ack.Sequence
}

// burst publishes one snapshot per id, each with neighbors edges, as one
// batch.
func (r *fenceRig) burst(t *testing.T, ctx context.Context, ids []uint32, neighbors int) {
	t.Helper()
	msgs := make([][]byte, len(ids))
	for i, id := range ids {
		msgs[i] = snapshotBytes(t, id, 1, neighbors)
	}
	if err := r.nc.PublishBatchToStream(ctx, boidgraph.IngestSubject, msgs); err != nil {
		t.Fatal(err)
	}
}

// entity is a readiness read of boid id's entity, reporting false only on a
// classified not-found. Any other read error is an unanswered read, not
// absence: it is retried within ctx, so a request timeout under load is
// neither a failure nor taken for absence. Absence verdicts use readVerdict.
func (r *fenceRig) entity(t *testing.T, ctx context.Context, id uint32) (graph.EntityState, bool) {
	t.Helper()
	for {
		exact, err := r.mutations.ReadAuthoritative(ctx, fenceKey(id))
		if err == nil {
			return *exact.Entity, true
		}
		var me *projection.MutationError
		if errors.As(err, &me) && me.Kind == projection.MutationNotFound {
			return graph.EntityState{}, false
		}
		select {
		case <-ctx.Done():
			t.Fatalf("read %s: %v (last error: %v)", fenceKey(id), ctx.Err(), err)
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// drain waits until graph-ingest has nothing outstanding on the server and has
// worked through everything its client already holds on boid id's lane: a
// sentinel entity on that lane, published last, is applied.
func (r *fenceRig) drain(t *testing.T, ctx context.Context, id uint32, sentinel uint32) {
	t.Helper()
	until(t, ctx, "consumer idle", func() bool {
		info, err := r.consumer.Info(ctx)
		return err == nil && info.NumPending == 0 && info.NumAckPending == 0
	})
	if laneOf(fenceKey(sentinel)) != laneOf(fenceKey(id)) {
		t.Fatalf("sentinel %d is not on boid %d's lane", sentinel, id)
	}
	r.publish(t, ctx, snapshotBytes(t, sentinel, 1, 0))
	until(t, ctx, "sentinel applied", func() bool { _, ok := r.entity(t, ctx, sentinel); return ok })
}

func until(t *testing.T, ctx context.Context, what string, ready func() bool) {
	t.Helper()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for !ready() {
		select {
		case <-ctx.Done():
			t.Fatalf("%s: %v", what, ctx.Err())
		case <-tick.C:
		}
	}
}

// maxDeliveries collects the stream sequences JetStream gave up on.
func (r *fenceRig) maxDeliveries(t *testing.T, ctx context.Context) func(uint64) bool {
	t.Helper()
	var mu sync.Mutex
	seen := map[uint64]bool{}
	if _, err := r.nc.Subscribe(ctx, "$JS.EVENT.ADVISORY.CONSUMER.MAX_DELIVERIES.ENTITY.>",
		func(_ context.Context, msg *natspkg.Msg) {
			var adv struct {
				StreamSeq uint64 `json:"stream_seq"`
			}
			if json.Unmarshal(msg.Data, &adv) == nil {
				mu.Lock()
				seen[adv.StreamSeq] = true
				mu.Unlock()
			}
		}); err != nil {
		t.Fatal(err)
	}
	return func(seq uint64) bool { mu.Lock(); defer mu.Unlock(); return seen[seq] }
}

// attempt runs one schedule up to fenceAttempts times, doubling its burst
// each time its precondition misses. run returns a non-empty reason when the
// precondition missed; it fails t itself for a wrong outcome.
func attempt(t *testing.T, name string, run func(t *testing.T, burst int) (inconclusive string)) {
	t.Helper()
	burst := 600
	var reasons []string
	for i := range fenceAttempts {
		var reason string
		ok := t.Run(fmt.Sprintf("%s/attempt-%d", name, i+1), func(t *testing.T) { reason = run(t, burst) })
		if !ok {
			return
		}
		if reason == "" {
			return
		}
		reasons = append(reasons, fmt.Sprintf("burst %d: %s", burst, reason))
		burst *= 2
	}
	t.Fatalf("%s inconclusive after %d attempts: %s", name, fenceAttempts, strings.Join(reasons, "; "))
}

// heldSchedule is schedule (1): a pre-cull snapshot (x = 777) queued on the
// boid's lane behind a burst, ahead of the fence marker, held there past its
// only delivery's ack wait while the acknowledgement floor passes it. With
// graph-ingest's read the delete waits for the snapshot and then the marker;
// with the ack-floor release it is issued first and the snapshot recreates the
// boid.
func heldSchedule(negativeControl bool) func(t *testing.T, burst int) string {
	return func(t *testing.T, burst int) string {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		r := newFenceRig(t, ctx, 1, negativeControl)
		r.publish(t, ctx, snapshotBytes(t, 1, 1, 0))
		until(t, ctx, "boid 1 created", func() bool { _, ok := r.entity(t, ctx, 1); return ok })
		gaveUp := r.maxDeliveries(t, ctx)
		fillers := laneIDs(1, true, 1000, burst+1)

		// Sample whether the floor passes the held snapshot before it applies.
		var held uint64
		var sampling sync.WaitGroup
		passed := make(chan struct{})
		var once sync.Once
		var heldSeen atomic.Bool // the held snapshot was observed applied
		sampleCtx, stopSampling := context.WithCancel(ctx)
		defer stopSampling()

		r.burst(t, ctx, fillers[:burst], burst/2)
		held = r.publish(t, ctx, snapshotBytes(t, 1, 777, 0))
		sampling.Go(func() {
			tick := time.NewTicker(10 * time.Millisecond)
			defer tick.Stop()
			for {
				select {
				case <-sampleCtx.Done():
					return
				case <-tick.C:
				}
				info, err := r.consumer.Info(sampleCtx)
				if err != nil || info.AckFloor.Stream < held {
					continue
				}
				exact, err := r.mutations.ReadAuthoritative(sampleCtx, fenceKey(1))
				var me *projection.MutationError
				absent := errors.As(err, &me) && me.Kind == projection.MutationNotFound
				if absent || (err == nil && !hasX(*exact.Entity, 777)) {
					once.Do(func() { close(passed) })
				}
				return
			}
		})
		r.c.fenceReclaim(ctx, 1, 1, 1, fenceKey(1))
		// The other lane acks inputs newer than the held snapshot, which is
		// what moves the floor past a delivery JetStream gave up on. A probe
		// pulled while graph-ingest's consume callback waits for room on the
		// boid's lane outlives its own ack wait, so probes keep coming until the
		// held snapshot applies.
		sampling.Go(func() {
			for _, id := range laneIDs(1, false, 1000, 1000) {
				select {
				case <-sampleCtx.Done():
					return
				case <-time.After(20 * time.Millisecond):
				}
				if exact, err := r.mutations.ReadAuthoritative(sampleCtx, fenceKey(1)); err == nil && hasX(*exact.Entity, 777) {
					heldSeen.Store(true)
					return
				}
				_, _ = r.nc.PublishToStreamWithAck(sampleCtx, boidgraph.IngestSubject, snapshotBytes(t, id, 1, 0))
			}
		})
		r.witness.awaitDeleted(t, ctx, fenceKey(1))
		r.drain(t, ctx, 1, fillers[burst])
		stopSampling()
		sampling.Wait()

		atDelete, _ := r.witness.deletedFrom(fenceKey(1))
		after, present := readVerdict(t, ctx, r.mutations, 1)
		if hasX(atDelete, 777) || hasX(after, 777) {
			heldSeen.Store(true)
		}
		// With max_deliver 1 a held snapshot whose only delivery graph-ingest
		// could not apply (a retryable write or guard-read failure, Nak'd
		// without a log line) is never redelivered: nothing is left to recreate
		// the boid or to order the delete against, so the attempt is
		// inconclusive. A recreated boid still fails first.
		lost := "the held snapshot was never observed applied (its only delivery was not applied)"
		// The fence's outcome holds under any timing, so a wrong one fails
		// before the precondition is weighed.
		if !negativeControl {
			if present {
				t.Fatalf("boid 1 recreated after its reclaim: %+v", after.Triples)
			}
			if !hasX(atDelete, 777) || len(objects(atDelete, boidgraph.FencePredicate)) != 1 {
				if !heldSeen.Load() && len(objects(atDelete, boidgraph.FencePredicate)) == 1 {
					return lost
				}
				t.Fatalf("delete issued before the held snapshot and the marker applied: state at delete %+v", atDelete.Triples)
			}
		}
		select {
		case <-passed:
		default:
			return "the acknowledgement floor never passed the held snapshot before it applied"
		}
		if !gaveUp(held) {
			return "the held snapshot was never given up by JetStream (no MAX_DELIVERIES advisory)"
		}
		if negativeControl {
			if hasX(atDelete, 777) {
				return "the ack-floor release came after the held snapshot applied"
			}
			if (!present || !hasX(after, 777)) && !heldSeen.Load() {
				return lost
			}
			if !present || !hasX(after, 777) {
				t.Fatalf("negative control: the ack-floor release did not let the held snapshot recreate boid 1 (present=%v)", present)
			}
		}
		return ""
	}
}

// lateSchedule is schedule (2): a pre-cull snapshot's first delivery is held
// on the lane past its ack wait and redelivered (max_deliver 2) behind a second
// burst, so the redelivery reaches the lane after the marker applied and the
// boid was deleted. graph-ingest must settle it on its late path without
// recreating the boid, and the delete must not have waited for it.
func lateSchedule(t *testing.T, burst int) string {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	r := newFenceRig(t, ctx, 2, false)
	r.publish(t, ctx, snapshotBytes(t, 1, 1, 0))
	until(t, ctx, "boid 1 created", func() bool { _, ok := r.entity(t, ctx, 1); return ok })
	fillers := laneIDs(1, true, 1000, 2*burst+1)

	r.burst(t, ctx, fillers[:burst], burst/10)
	older := r.publish(t, ctx, snapshotBytes(t, 1, 777, 0))
	r.c.fenceReclaim(ctx, 1, 1, 1, fenceKey(1))
	r.burst(t, ctx, fillers[burst:2*burst], burst/10)
	// The outcome is judged before the log classifies the attempt: the
	// delete's own result is awaited (the stream drain does not join its
	// worker), then a boid that survives it is a failure whatever
	// graph-ingest logged, never an inconclusive attempt to retry (review
	// rounds 1 and 2, finding 4).
	r.witness.awaitDeleted(t, ctx, fenceKey(1))
	r.drain(t, ctx, 1, fillers[2*burst])
	absent, seen := r.logs.late(fenceKey(1), older)
	if after, present := readVerdict(t, ctx, r.mutations, 1); present {
		t.Fatalf("boid 1 recreated after its delete (late-path log seen=%v absent=%v): %+v", seen, absent, after.Triples)
	}
	if !seen {
		return "the older snapshot was never redelivered behind the marker"
	}
	if !absent {
		return "the older snapshot's redelivery reached the lane before the delete"
	}
	return ""
}

// lifecycleOnlySchedule is schedules (3) and (4): a boid that never had a
// snapshot, with the dial at zero, is culled through lifecycle — while the
// watcher runs (3), or before it starts, as a culled entry a new process finds
// at its initial sync (4). The marker applies, the boid is deleted, and no
// position fact is ever written.
func lifecycleOnlySchedule(beforeWatcher bool) func(t *testing.T, _ int) string {
	return func(t *testing.T, _ int) string {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		r := newFenceRig(t, ctx, 1, false)
		const id = 5
		cull := func() {
			if err := r.mgr.Create(ctx, boidgraph.NewBoidLifecycle(fenceKey(id))); err != nil {
				t.Fatal(err)
			}
			if err := r.mgr.Transition(ctx, boidgraph.BoidWorkflowName, fenceKey(id), boidgraph.PhaseCulled,
				lifecycle.TransitionSourceRule, "qualifier cull"); err != nil {
				t.Fatal(err)
			}
		}
		if beforeWatcher {
			cull()
		}
		watchCtx, stop := context.WithCancel(ctx)
		var wg sync.WaitGroup
		wg.Go(func() { r.c.runCullWatcher(watchCtx) })
		defer func() { stop(); wg.Wait() }()
		if !beforeWatcher {
			time.Sleep(200 * time.Millisecond) // let the watch attach; the cull then arrives as an update
			cull()
		}

		r.witness.awaitDeleted(t, ctx, fenceKey(id))
		r.drain(t, ctx, id, laneIDs(id, true, 1000, 1)[0])
		if after, present := readVerdict(t, ctx, r.mutations, id); present {
			t.Fatalf("boid %d present after its reclaim: %+v", id, after.Triples)
		}
		atDelete, _ := r.witness.deletedFrom(fenceKey(id))
		if len(objects(atDelete, boidgraph.FencePredicate)) != 1 {
			t.Fatalf("delete issued before the fence marker applied: %+v", atDelete.Triples)
		}
		if len(objects(atDelete, "flock.position.x")) != 0 {
			t.Fatalf("a position fact was written for a boid with no snapshot: %+v", atDelete.Triples)
		}
		if hz := r.c.GraphHz(); hz != 0 {
			t.Fatalf("graph dial = %v, want 0", hz)
		}
		return ""
	}
}

// readVerdict is an absence verdict: one authoritative read. A classified
// not-found is absent; any other read error fails the check, so a transport
// failure is never re-polled into a later not-found (task 7.4).
func readVerdict(t *testing.T, ctx context.Context, mutations *projection.MutationClient, id uint32) (graph.EntityState, bool) {
	t.Helper()
	exact, err := mutations.ReadAuthoritative(ctx, fenceKey(id))
	if err == nil {
		return *exact.Entity, true
	}
	var me *projection.MutationError
	if errors.As(err, &me) && me.Kind == projection.MutationNotFound {
		return graph.EntityState{}, false
	}
	t.Fatalf("absence verdict for %s: %v", fenceKey(id), err)
	return graph.EntityState{}, false
}

// within is until with its own bound, so a stuck step fails in seconds.
func within(t *testing.T, ctx context.Context, d time.Duration, what string, ready func() bool) {
	t.Helper()
	stepCtx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	until(t, stepCtx, what, ready)
}

// heldReclaimer is the sim's reclaimer seen by the restart schedules: it
// counts each key's successful deletes and, while armed for a key, holds that
// key's next Delete until released.
type heldReclaimer struct {
	inner   entityReclaimer
	mu      sync.Mutex
	holdKey string
	entered chan struct{}
	release chan struct{}
	ok      map[string]int
}

func (h *heldReclaimer) ReadAuthoritative(ctx context.Context, id string) (*graph.ExactEntity, error) {
	return h.inner.ReadAuthoritative(ctx, id)
}

func (h *heldReclaimer) Delete(ctx context.Context, req projection.DeleteMutation) (projection.MutationReceipt, error) {
	h.mu.Lock()
	held := h.holdKey == req.EntityID
	if held {
		h.holdKey = ""
	}
	h.mu.Unlock()
	if held {
		close(h.entered)
		// Stop cancels ctx, so a schedule that fails during the held window
		// still lets this worker, and the sim, stop within the deadline.
		select {
		case <-h.release:
		case <-ctx.Done():
			return projection.MutationReceipt{}, ctx.Err()
		}
	}
	receipt, err := h.inner.Delete(ctx, req)
	if err == nil {
		h.mu.Lock()
		h.ok[req.EntityID]++
		h.mu.Unlock()
	}
	return receipt, err
}

func (h *heldReclaimer) deletes(key string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.ok[key]
}

// countingSpawner counts each key's Create calls and successes.
type countingSpawner struct {
	inner     boidSpawner
	mu        sync.Mutex
	calls, ok map[string]int
}

func (s *countingSpawner) Create(ctx context.Context, p lifecycle.Participant) error {
	err := s.inner.Create(ctx, p)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls[p.EntityID()]++
	if err == nil {
		s.ok[p.EntityID()]++
	}
	return err
}

func (s *countingSpawner) counts(key string) (calls, ok int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls[key], s.ok[key]
}

// recordingFencer records each Fence's (id, removal) and passes everything
// through to the sim's publisher.
type recordingFencer struct {
	boidFencer
	mu     sync.Mutex
	fences map[uint32][]uint64
}

func (f *recordingFencer) Fence(ctx context.Context, id uint32, removal uint64) error {
	err := f.boidFencer.Fence(ctx, id, removal)
	if err == nil {
		f.mu.Lock()
		f.fences[id] = append(f.fences[id], removal)
		f.mu.Unlock()
	}
	return err
}

func (f *recordingFencer) removals(id uint32) []uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]uint64(nil), f.fences[id]...)
}

// countingMarkers counts the fence markers published per entity.
type countingMarkers struct {
	inner markerPublisher
	mu    sync.Mutex
	n     map[string]int
}

func (m *countingMarkers) PublishToStreamWithAck(ctx context.Context, subject string, data []byte) (*jetstream.PubAck, error) {
	ack, err := m.inner.PublishToStreamWithAck(ctx, subject, data)
	var wire struct {
		Payload struct {
			EntityID string `json:"entity_id"`
		} `json:"payload"`
	}
	if err == nil && json.Unmarshal(data, &wire) == nil {
		m.mu.Lock()
		m.n[wire.Payload.EntityID]++
		m.mu.Unlock()
	}
	return ack, err
}

func (m *countingMarkers) count(key string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.n[key]
}

// liveBoids is the physics population as of the tick loop's last applied
// drain, read under the population lock (the engine is the tick loop's).
func liveBoids(c *Component) int {
	c.population.mu.Lock()
	defer c.population.mu.Unlock()
	return c.population.live
}

// phase returns s's lifecycle phase, "" without one.
func phase(s graph.EntityState) string {
	for _, o := range objects(s, boidgraph.BoidPhasePredicate) {
		if p, ok := o.(string); ok {
			return p
		}
	}
	return ""
}

// restartSpawnSchedule extends schedule (4) through a successor (option B,
// design D5): the real sim restarts seeded with boids 0 and 1 against a
// retained lifecycle-only culled entry for boid 2, and a fresh spawn is handed
// ID 2 either before the retained boid's delete has completed or after it was
// witnessed and the boid is authoritatively absent. The successor must stay
// out of lifecycle and the graph until that delete completes, then become
// active with fresh positions; culled in turn, it gets its own removal,
// marker and delete and ends authoritatively absent.
func restartSpawnSchedule(spawnBeforeDelete bool) func(t *testing.T, _ int) string {
	return func(t *testing.T, _ int) string {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		nc := natstest.New(t)
		natstest.CreateStream(t, nc, "ENTITY", "entity.>")
		reg := payloadregistry.New()
		if err := payloads.Register(reg); err != nil {
			t.Fatal(err)
		}
		mgr := lifecycle.NewManager(nc, slog.Default())
		if err := mgr.Register(boidgraph.BoidWorkflow()); err != nil {
			t.Fatal(err)
		}
		registry := component.NewRegistry()
		if err := graphingest.Register(registry); err != nil {
			t.Fatal(err)
		}
		if err := RegisterWithFactory(registry, NewFactory(mgr)); err != nil {
			t.Fatal(err)
		}
		deps := component.Dependencies{NATSClient: nc, PayloadRegistry: reg, Logger: slog.Default(),
			Platform: types.PlatformMeta{Org: fenceOrg, Platform: fencePlatform}}
		startLifecycleComponent(t, ctx, registry, deps, "graph-ingest-restart", "graph-ingest", map[string]any{
			"ports": map[string]any{
				"inputs": []map[string]any{
					{"name": "entity_stream", "config": map[string]any{"kind": "jetstream", "stream_name": "ENTITY", "subjects": []any{"entity.>"}}},
					{"name": "graph_mutations", "required": true, "config": map[string]any{"kind": "nats-request", "subject": "graph.mutation.>", "interface": map[string]any{"type": "semengine.graph.mutation", "version": "v1"}}},
				},
				"outputs": []map[string]any{{"name": "entity_states", "config": map[string]any{"kind": "kv-write", "bucket": "ENTITY_STATES"}}},
			},
		})
		mutations, err := projection.NewMutationClient(projection.MutationClientConfig{NATS: nc, Contracts: []projection.Contract{boidgraph.NeighborContract()}})
		if err != nil {
			t.Fatal(err)
		}
		js, err := nc.JetStream()
		if err != nil {
			t.Fatal(err)
		}
		stream, err := js.Stream(ctx, "ENTITY")
		if err != nil {
			t.Fatal(err)
		}
		// drained is a readiness wait: graph-ingest holds nothing undelivered
		// or unacknowledged.
		drained := func() bool {
			for name := range stream.ConsumerNames(ctx).Name() {
				c, err := stream.Consumer(ctx, name)
				if err != nil {
					return false
				}
				info, err := c.Info(ctx)
				if err != nil || info.NumPending != 0 || info.NumAckPending != 0 {
					return false
				}
			}
			return true
		}
		// read is for readiness waits only: present, or not yet.
		read := func(id uint32) (graph.EntityState, bool) {
			exact, err := mutations.ReadAuthoritative(ctx, fenceKey(id))
			if err != nil {
				return graph.EntityState{}, false
			}
			return *exact.Entity, true
		}
		key2 := fenceKey(2)

		// The previous process's retained culled entry, lifecycle facts only:
		// any position fact on key 2 is the successor's.
		if err := mgr.Create(ctx, boidgraph.NewBoidLifecycle(key2)); err != nil {
			t.Fatal(err)
		}
		if err := mgr.Transition(ctx, boidgraph.BoidWorkflowName, key2, boidgraph.PhaseCulled,
			lifecycle.TransitionSourceRule, "previous process"); err != nil {
			t.Fatal(err)
		}

		simCfg, err := json.Marshal(map[string]any{"boids": 2, "max_boids": 10, "tick_hz": 30, "graph_hz": 10, "seed": 7})
		if err != nil {
			t.Fatal(err)
		}
		inst, err := createTestComponent(registry, "sim-restart", types.ComponentConfig{
			Type: types.ComponentTypeInput, Name: "sim", Enabled: true, Config: simCfg,
		}, deps)
		if err != nil {
			t.Fatal(err)
		}
		sim := inst.(*Component)
		if err := sim.Initialize(); err != nil {
			t.Fatal(err)
		}
		reclaimer := &heldReclaimer{inner: sim.reclaimer, ok: map[string]int{}}
		if spawnBeforeDelete {
			reclaimer.holdKey, reclaimer.entered, reclaimer.release = key2, make(chan struct{}), make(chan struct{})
		}
		spawner := &countingSpawner{inner: sim.spawner, calls: map[string]int{}, ok: map[string]int{}}
		fencer := &recordingFencer{boidFencer: sim.fencer, fences: map[uint32][]uint64{}}
		markers := &countingMarkers{inner: sim.markers, n: map[string]int{}}
		sim.reclaimer, sim.spawner, sim.fencer, sim.markers = reclaimer, spawner, fencer, markers
		if err := sim.Start(ctx); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := sim.Stop(testStopContext(t)); err != nil {
				t.Errorf("sim did not stop within its deadline: %v", err)
			}
		})

		if spawnBeforeDelete {
			if sim.SpawnBoids(1) != 1 {
				t.Fatal("spawn refused")
			}
			// The marker has applied and the delete was issued; it is held.
			select {
			case <-reclaimer.entered:
			case <-ctx.Done():
				t.Fatal("the retained boid 2's delete was never issued")
			}
			within(t, ctx, 20*time.Second, "the successor flies (3 boids in physics)", func() bool { return liveBoids(sim) == 3 })
			// While the delete is held, boid 0 keeps moving in the graph and
			// key 2 stays the retained culled boid: no Create, no position.
			var xs []any
			within(t, ctx, 20*time.Second, "boid 0 publishes three positions", func() bool {
				s, ok := read(0)
				if ok {
					if x := objects(s, "flock.position.x"); len(x) == 1 && (len(xs) == 0 || x[0] != xs[len(xs)-1]) {
						xs = append(xs, x[0])
					}
				}
				return len(xs) >= 3
			})
			held, present := readVerdict(t, ctx, mutations, 2)
			if !present || phase(held) != boidgraph.PhaseCulled || len(objects(held, "flock.position.x")) != 0 {
				t.Fatalf("key 2 during the held delete: present=%v %+v; want the retained culled boid, no position", present, held.Triples)
			}
			if calls, _ := spawner.counts(key2); calls != 0 {
				t.Fatalf("successor Creates while the delete is held = %d, want 0", calls)
			}
			close(reclaimer.release)
		} else {
			within(t, ctx, 20*time.Second, "the retained boid 2's delete succeeds", func() bool { return reclaimer.deletes(key2) == 1 })
			within(t, ctx, 20*time.Second, "graph-ingest drained", drained)
			if _, present := readVerdict(t, ctx, mutations, 2); present {
				t.Fatal("retained boid 2 present after its witnessed delete")
			}
			if sim.SpawnBoids(1) != 1 {
				t.Fatal("spawn refused")
			}
		}

		// The successor at ID 2 is admitted: one successful Create, active,
		// with fresh positions.
		within(t, ctx, 20*time.Second, "the successor is created at ID 2", func() bool { _, ok := spawner.counts(key2); return ok == 1 })
		within(t, ctx, 20*time.Second, "the successor is active with a position", func() bool {
			s, ok := read(2)
			return ok && phase(s) == boidgraph.PhaseActive && len(objects(s, "flock.position.x")) == 1
		})
		first := fencer.removals(2)
		if len(first) != 1 || reclaimer.deletes(key2) != 1 || markers.count(key2) != 1 {
			t.Fatalf("retained boid 2's lifetime: removals %v deletes %d markers %d; want one each",
				first, reclaimer.deletes(key2), markers.count(key2))
		}

		// Stop periodic snapshots, then cull the successor. The marker's own
		// write repeats the culled update within the lifetime.
		if err := sim.SetGraphHz(0); err != nil {
			t.Fatal(err)
		}
		if err := mgr.Transition(ctx, boidgraph.BoidWorkflowName, key2, boidgraph.PhaseCulled,
			lifecycle.TransitionSourceRule, "qualifier cull of the successor"); err != nil {
			t.Fatal(err)
		}
		within(t, ctx, 20*time.Second, "the successor's own delete succeeds", func() bool { return reclaimer.deletes(key2) == 2 })
		within(t, ctx, 20*time.Second, "the successor leaves physics", func() bool { return liveBoids(sim) == 2 })
		removals := fencer.removals(2)
		if len(removals) != 2 || removals[1] <= removals[0] || sim.population.removalsApplied() < removals[1] {
			t.Fatalf("removals for ID 2 = %v (applied %d); want a second, later removal, applied", removals, sim.population.removalsApplied())
		}
		within(t, ctx, 20*time.Second, "graph-ingest drained", drained)
		if s, present := readVerdict(t, ctx, mutations, 2); present {
			t.Fatalf("the successor is present after its reclaim: %+v", s.Triples)
		}
		if markers.count(key2) != 2 || reclaimer.deletes(key2) != 2 {
			t.Fatalf("markers %d deletes %d for ID 2; want 2 and 2 (one per lifetime)", markers.count(key2), reclaimer.deletes(key2))
		}
		return ""
	}
}

// spec: boid-lifecycle / Reclamation waits until no queued snapshot can recreate the boid
// spec: graph-snapshots / The publisher stops publishing a culled boid
func TestReclaimedBoidRejectsDelayedPreCullSnapshot(t *testing.T) {
	attempt(t, "queued-ahead", heldSchedule(false))
	attempt(t, "queued-ahead-ack-floor-negative-control", heldSchedule(true))
	attempt(t, "delayed-past-fence", lateSchedule)
	attempt(t, "no-snapshot-dial-zero", lifecycleOnlySchedule(false))
	attempt(t, "restart-lifecycle-only", lifecycleOnlySchedule(true))
}

// spec: boid-lifecycle / A spawn reusing a culled boid's ID waits for its delete
// spec: boid-lifecycle / A reused boid ID is reclaimed once per lifetime
// spec: graph-snapshots / The publisher stops publishing a culled boid
func TestReusedBoidIDWaitsForItsPredecessorsDelete(t *testing.T) {
	attempt(t, "spawn-before-old-delete", restartSpawnSchedule(true))
	attempt(t, "spawn-after-old-delete", restartSpawnSchedule(false))
}
