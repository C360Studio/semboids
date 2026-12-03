package sim

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/pkg/errs"
	natspkg "github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/c360studio/semboids/internal/boidgraph"
)

// fenceLog records the reclaim's external calls in order.
type fenceLog struct {
	mu     sync.Mutex
	events []string
}

func (l *fenceLog) add(e string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, e)
}

type fakeFencer struct{ log *fenceLog }

func (f *fakeFencer) Fence(_ context.Context, id uint32, _ uint64) error {
	f.log.add("fence " + strconv.FormatUint(uint64(id), 10))
	return nil
}

func (f *fakeFencer) CloseKey(id uint32) { f.log.add("close " + strconv.FormatUint(uint64(id), 10)) }
func (f *fakeFencer) OpenKey(id uint32)  { f.log.add("open " + strconv.FormatUint(uint64(id), 10)) }

type fakeMarkers struct {
	log     *fenceLog
	ack     *jetstream.PubAck
	err     error
	subject string
	data    []byte
}

func (f *fakeMarkers) PublishToStreamWithAck(_ context.Context, subject string, data []byte) (*jetstream.PubAck, error) {
	f.log.add("publish " + subject)
	f.subject, f.data = subject, data
	return f.ack, f.err
}

// fakeApplied answers every appliedSequence request with reply/err and keeps
// the requests it saw.
type fakeApplied struct {
	mu       sync.Mutex
	reply    []byte
	err      error
	subjects []string
	bodies   []string
}

func (f *fakeApplied) RequestClassified(_ context.Context, subject string, data []byte, _ time.Duration) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.subjects = append(f.subjects, subject)
	f.bodies = append(f.bodies, string(data))
	return f.reply, f.err
}

const boid7 = "c360.semboids.sim.flock.boid.7"

// Correct: the publisher is fenced before the marker is published, the marker
// is identity-only and goes to the boid's ENTITY stream subject, and the
// reclaim is held at the stream sequence the ack reported. Wrong: publishing
// the marker before the fence, or recording any other sequence.
//
// spec: boid-lifecycle / Reclamation waits until no queued snapshot can recreate the boid
func TestFenceReclaimFencesThenPublishesMarker(t *testing.T) {
	log := &fenceLog{}
	markers := &fakeMarkers{log: log, ack: &jetstream.PubAck{Stream: "ENTITY", Sequence: 10}}
	c := &Component{logger: slog.Default(), fencer: &fakeFencer{log: log}, markers: markers, reclaims: newReclaimQueue(nil)}

	c.fenceReclaim(context.Background(), 7, 1, 1, boid7)

	if len(log.events) != 2 || log.events[0] != "fence 7" || log.events[1] != "publish entity.boid.fence" {
		t.Fatalf("calls = %v, want [fence 7, publish entity.boid.fence]", log.events)
	}
	var wire struct {
		Payload map[string]any `json:"payload"`
	}
	if err := json.Unmarshal(markers.data, &wire); err != nil {
		t.Fatalf("decode marker: %v", err)
	}
	if wire.Payload["entity_id"] != boid7 || wire.Payload["token"] == "" {
		t.Fatalf("marker payload = %v, want entity_id %s and a token", wire.Payload, boid7)
	}
	for _, physics := range []string{"boid", "x", "y", "vx", "vy", "neighbors"} {
		if _, ok := wire.Payload[physics]; ok {
			t.Fatalf("marker payload carries %q: %v", physics, wire.Payload)
		}
	}
	got := c.reclaims.list()
	if len(got) != 1 || got[0] != (pendingReclaim{entityID: boid7, stream: "ENTITY", seq: 10, id: 7, gen: 1}) {
		t.Fatalf("pending = %+v, want one (boid 7, ENTITY, 10)", got)
	}
}

// Correct: each reply decides one boid — only reached:true releases it to the
// fenced delete, with the request naming the boid, the marker's stream and F
// = 10 exactly; not reached, a read error, an undecodable reply and a failed
// marker publish (seq 0, never asked about) all hold it. Wrong: releasing on
// error or on absence, or asking about F-1 or F+1. The generation comparison
// and "applied 9 holds, 10 and 11 release" are graph-ingest's answer
// (semengine processor/graph-ingest/applied_sequence.go); the integration
// qualifier exercises them.
//
// spec: boid-lifecycle / Reclamation waits until no queued snapshot can recreate the boid
func TestPollReclaimsReleasesOnlyWhenReached(t *testing.T) {
	const wantBody = `{"entity_id":"c360.semboids.sim.flock.boid.7","stream":"ENTITY","sequence":10}`
	cases := []struct {
		name        string
		pending     pendingReclaim
		reply       string
		err         error
		wantAsked   bool
		wantDeleted bool
	}{
		{"reached releases", pendingReclaim{entityID: boid7, stream: "ENTITY", seq: 10, id: 7, gen: 1}, `{"reached":true}`, nil, true, true},
		{"not reached holds", pendingReclaim{entityID: boid7, stream: "ENTITY", seq: 10, id: 7, gen: 1}, `{"reached":false}`, nil, true, false},
		{"read error holds", pendingReclaim{entityID: boid7, stream: "ENTITY", seq: 10, id: 7, gen: 1}, "", errors.New("no responders"), true, false},
		{"bad reply holds", pendingReclaim{entityID: boid7, stream: "ENTITY", seq: 10, id: 7, gen: 1}, `not json`, nil, true, false},
		{"unpublished marker holds unasked", pendingReclaim{entityID: boid7, id: 7, gen: 1}, `{"reached":true}`, nil, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			applied := &fakeApplied{reply: []byte(tc.reply), err: tc.err}
			reclaimer := &fakeReclaimer{revision: 42}
			c := &Component{
				logger: slog.Default(), applied: applied, reclaimer: reclaimer,
				reclaims: newReclaimQueue(nil), drainPool: newDrainPool(1),
			}
			c.reclaims.add(tc.pending)

			c.pollReclaims(context.Background())
			c.drainPool.wait()

			if asked := len(applied.bodies) > 0; asked != tc.wantAsked {
				t.Fatalf("asked = %v, want %v", asked, tc.wantAsked)
			}
			if tc.wantAsked {
				if applied.subjects[0] != "graph.ingest.query.appliedSequence" || applied.bodies[0] != wantBody {
					t.Fatalf("request = %s %s, want graph.ingest.query.appliedSequence %s",
						applied.subjects[0], applied.bodies[0], wantBody)
				}
			}
			deleted := len(reclaimer.deleted) == 1 && reclaimer.deleted[0].EntityID == boid7
			if deleted != tc.wantDeleted || len(reclaimer.deleted) > 1 {
				t.Fatalf("deletes = %+v, want deleted=%v", reclaimer.deleted, tc.wantDeleted)
			}
			if held := len(c.reclaims.list()) == 1; held == tc.wantDeleted {
				t.Fatalf("pending = %+v after poll, want held=%v", c.reclaims.list(), !tc.wantDeleted)
			}
		})
	}
}

// Correct: a failed marker publish still records the boid as pending (gauged,
// never released). Wrong: dropping it, or releasing it to the delete.
//
// spec: boid-lifecycle / Reclamation waits until no queued snapshot can recreate the boid
func TestFenceReclaimHoldsOnMarkerPublishError(t *testing.T) {
	log := &fenceLog{}
	markers := &fakeMarkers{log: log, err: errors.New("stream unavailable")}
	c := &Component{logger: slog.Default(), fencer: &fakeFencer{log: log}, markers: markers, reclaims: newReclaimQueue(nil)}

	c.fenceReclaim(context.Background(), 7, 1, 1, boid7)

	got := c.reclaims.list()
	if len(got) != 1 || got[0] != (pendingReclaim{entityID: boid7, id: 7, gen: 1}) {
		t.Fatalf("pending = %+v, want boid 7 held with no fence sequence", got)
	}
}

// snapshotRecorder is a StreamPublisher that keeps each published boid ID.
type snapshotRecorder struct {
	mu  sync.Mutex
	ids []uint32
}

func (r *snapshotRecorder) PublishBatchToStream(_ context.Context, _ string, msgs [][]byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, m := range msgs {
		var wire struct {
			Payload struct {
				Boid struct {
					ID uint32 `json:"id"`
				} `json:"boid"`
			} `json:"payload"`
		}
		if err := json.Unmarshal(m, &wire); err != nil {
			return err
		}
		r.ids = append(r.ids, wire.Payload.Boid.ID)
	}
	return nil
}

func (r *snapshotRecorder) published() []uint32 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]uint32(nil), r.ids...)
}

// Correct (review round 1 finding 1, the reviewer's reproduction): after a
// restart seeded with boids 0 and 1, a retained culled entry for boid 2 is
// fenced; the next spawn is handed ID 2 by the fresh allocator, and every live
// boid — 2 included — publishes. Wrong: the fence hides ID 2 for the process
// lifetime ("spawned [2], live=3, published [0 1]"), or a removal staged in the
// same drain as the spawn removes the new boid.
//
// spec: graph-snapshots / The publisher stops publishing a culled boid
func TestRetainedCullDoesNotHideASpawnReusingItsID(t *testing.T) {
	for _, sameDrain := range []bool{false, true} {
		t.Run(fmt.Sprintf("same-drain=%v", sameDrain), func(t *testing.T) {
			c, _ := newTestComponent(t, 2, 30)
			rec := &snapshotRecorder{}
			pub := boidgraph.NewPublisher(rec, nil, "c360", "semboids", nil, slog.Default())
			c.snapshots = pub
			if err := c.SetGraphHz(30); err != nil { // a snapshot every tick
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			go pub.Run(ctx)

			removal := c.population.stageRemoval(2) // initial sync: retained culled boid 2
			if err := pub.Fence(ctx, 2, removal); err != nil {
				t.Fatal(err)
			}
			if !sameDrain {
				c.applyPopulation()
			}
			if c.SpawnBoids(1) != 1 {
				t.Fatal("spawn refused")
			}
			c.applyPopulation()
			c.engine.Tick()
			c.maybeSnapshot(time.Now())
			waitForSnapshots(t, pub, 1)

			live := map[uint32]bool{}
			for _, b := range c.engine.Boids() {
				live[b.ID] = true
			}
			if !live[2] || len(live) != 3 {
				t.Fatalf("live boids = %v, want 0, 1 and the spawned 2", live)
			}
			published := map[uint32]bool{}
			for _, id := range rec.published() {
				published[id] = true
			}
			for id := range live {
				if !published[id] {
					t.Fatalf("live boid %d not published; published %v", id, rec.published())
				}
			}
		})
	}
}

func waitForSnapshots(t *testing.T, pub *boidgraph.Publisher, n uint64) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if snaps, _, _ := pub.Counts(); snaps >= n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("snapshot never published")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// pausingGauge forwards to a real gauge but holds its first Set until
// released, so a test can stop one writer mid-update and run another.
type pausingGauge struct {
	inner   prometheus.Gauge
	once    sync.Once
	entered chan struct{}
	release chan struct{}
}

func (g *pausingGauge) Set(v float64) {
	first := false
	g.once.Do(func() { first = true })
	if first {
		close(g.entered)
		<-g.release
	}
	g.inner.Set(v)
}

// Correct (review round 1 finding 2): the gauge ends equal to the queue's
// size however two writers interleave. Writer A is paused inside its gauge
// update; writer B then runs to completion if it can; A resumes. Wrong: the
// gauge set outside the queue's lock, where B's Set(2) lands first and A's
// stale Set(1) last (or, removing, a drained queue reported pending).
//
// spec: boid-lifecycle / Reclamation waits until no queued snapshot can recreate the boid
func TestReclaimGaugeTracksQueueUnderInterleaving(t *testing.T) {
	cases := []struct {
		name    string
		seed    []string
		a, b    func(q *reclaimQueue)
		wantLen int
	}{
		{"two adds", nil,
			func(q *reclaimQueue) { q.add(pendingReclaim{entityID: "a"}) },
			func(q *reclaimQueue) { q.add(pendingReclaim{entityID: "b"}) }, 2},
		{"two removes", []string{"a", "b"},
			func(q *reclaimQueue) { q.remove("a") },
			func(q *reclaimQueue) { q.remove("b") }, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gauge := prometheus.NewGauge(prometheus.GaugeOpts{Name: "reclaims_pending_test"})
			q := newReclaimQueue(nil)
			for _, id := range tc.seed {
				q.add(pendingReclaim{entityID: id})
			}
			g := &pausingGauge{inner: gauge, entered: make(chan struct{}), release: make(chan struct{})}
			q.gauge = g

			aDone, bDone := make(chan struct{}), make(chan struct{})
			go func() { tc.a(q); close(aDone) }()
			<-g.entered // A is inside its gauge update
			go func() { tc.b(q); close(bDone) }()
			// B either finishes now (a gauge written outside the lock) or
			// waits for A's lock; give it the chance before resuming A.
			select {
			case <-bDone:
			case <-time.After(100 * time.Millisecond):
			}
			close(g.release)
			<-aDone
			<-bDone

			if got := len(q.list()); got != tc.wantLen {
				t.Fatalf("queue size = %d, want %d", got, tc.wantLen)
			}
			if got := metricValue(t, gauge); got != float64(tc.wantLen) {
				t.Fatalf("pending gauge = %v, want %d", got, tc.wantLen)
			}
		})
	}
}

// scriptedApplied answers successive appliedSequence requests from a script
// and counts the requests it saw.
type scriptedApplied struct {
	mu      sync.Mutex
	script  []appliedReply
	answers int
}

type appliedReply struct {
	data []byte
	err  error
}

func (s *scriptedApplied) RequestClassified(context.Context, string, []byte, time.Duration) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.script[s.answers]
	s.answers++
	return r.data, r.err
}

func (s *scriptedApplied) asked() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.answers
}

// fenceRigUnit is a Component holding only the cull fence's parts, with
// registered lifecycle metrics, a fake marker publish and the delete spy.
func fenceRigUnit(t *testing.T, markers *fakeMarkers, applied appliedRequester) (*Component, *fakeReclaimer) {
	t.Helper()
	m := newLifecycleMetrics(metric.NewMetricsRegistry())
	reclaimer := &fakeReclaimer{revision: 42}
	c := &Component{
		logger: slog.Default(), metrics: m, fencer: &fakeFencer{log: markers.log}, markers: markers,
		applied: applied, reclaimer: reclaimer, drainPool: newDrainPool(1),
		reclaims: newReclaimQueue(m.reclaimsPending()),
	}
	return c, reclaimer
}

// Correct (finding 3 ruling, option A): one reclaim enqueued through the
// normal path. Two "not reached" answers (one fixture covers a missing
// record, a lower sequence and another generation, which SemEngine answers
// alike) hold it: pending 1, errors 0, deletes 0. A failed request, a
// classified server error and an undecodable reply each hold it and add one
// error. A "reached" answer then releases it: pending 0, no further error,
// exactly one fenced delete for the boid. Wrong: counting a false answer as
// an error, deleting on any answer but reached, or a gauge that counts polls.
//
// spec: boid-lifecycle / Reclamation waits until no queued snapshot can recreate the boid
func TestFenceMetricsFollowTheReadOutcome(t *testing.T) {
	notReached := appliedReply{data: []byte(`{"reached":false}`)}
	applied := &scriptedApplied{script: []appliedReply{
		notReached, notReached,
		{err: natspkg.ErrNoResponders},
		{err: errs.WrapTransient(errors.New("read applied-sequence record"), "graph-ingest", "appliedSequence", "read")},
		{data: []byte(`not json`)},
		{data: []byte(`{"reached":true}`)},
	}}
	markers := &fakeMarkers{log: &fenceLog{}, ack: &jetstream.PubAck{Stream: "ENTITY", Sequence: 10}}
	c, reclaimer := fenceRigUnit(t, markers, applied)
	c.fenceReclaim(context.Background(), 7, 1, 1, boid7)

	poll := func(step string, wantPending, wantErrors float64, wantDeletes int) {
		t.Helper()
		c.pollReclaims(context.Background())
		c.drainPool.wait()
		if got := metricValue(t, c.metrics.pending); got != wantPending {
			t.Fatalf("%s: pending gauge = %v, want %v", step, got, wantPending)
		}
		if got := metricValue(t, c.metrics.fenceErrors); got != wantErrors {
			t.Fatalf("%s: fence errors = %v, want %v", step, got, wantErrors)
		}
		if got := len(reclaimer.deleted); got != wantDeletes {
			t.Fatalf("%s: deletes = %d, want %d", step, got, wantDeletes)
		}
	}
	poll("first not reached", 1, 0, 0)
	poll("second not reached", 1, 0, 0)
	poll("request failure", 1, 1, 0)
	poll("classified server error", 1, 2, 0)
	poll("undecodable reply", 1, 3, 0)
	poll("reached", 0, 3, 1)
	if d := reclaimer.deleted[0]; d.EntityID != boid7 || d.ExpectedRevision != 42 {
		t.Fatalf("delete = %+v, want boid 7 at revision 42", d)
	}
	if applied.asked() != 6 {
		t.Fatalf("reads = %d, want 6", applied.asked())
	}
}

// Correct (finding 3 ruling): a failed marker publish holds the boid
// (pending 1) and counts one error; polling it then makes no read, issues no
// delete and adds no error. Wrong: retrying the read, counting the hold on
// every poll, or releasing it.
//
// spec: boid-lifecycle / Reclamation waits until no queued snapshot can recreate the boid
func TestFenceMetricsOnMarkerPublishFailure(t *testing.T) {
	applied := &scriptedApplied{}
	markers := &fakeMarkers{log: &fenceLog{}, err: errors.New("stream unavailable")}
	c, reclaimer := fenceRigUnit(t, markers, applied)
	c.fenceReclaim(context.Background(), 7, 1, 1, boid7)

	for _, step := range []string{"after publish failure", "after a poll"} {
		if got := metricValue(t, c.metrics.pending); got != 1 {
			t.Fatalf("%s: pending gauge = %v, want 1", step, got)
		}
		if got := metricValue(t, c.metrics.fenceErrors); got != 1 {
			t.Fatalf("%s: fence errors = %v, want 1", step, got)
		}
		if applied.asked() != 0 || len(reclaimer.deleted) != 0 {
			t.Fatalf("%s: reads = %d deletes = %d, want 0 and 0", step, applied.asked(), len(reclaimer.deleted))
		}
		c.pollReclaims(context.Background())
		c.drainPool.wait()
	}
}
