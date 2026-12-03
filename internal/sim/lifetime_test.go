package sim

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/lifecycle"
	"github.com/c360studio/semengine/pkg/projection"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semboids/internal/boidgraph"
)

// fakeEntry is one ENTITY_STATES watch delivery.
type fakeEntry struct {
	jetstream.KeyValueEntry
	key   string
	value []byte
	op    jetstream.KeyValueOp
}

func (e fakeEntry) Key() string                     { return e.key }
func (e fakeEntry) Value() []byte                   { return e.value }
func (e fakeEntry) Operation() jetstream.KeyValueOp { return e.op }

// fakeKV hands the cull watcher an ordered watch the test feeds one entry at
// a time; an unbuffered send returns once the watcher took the entry.
type fakeKV struct {
	jetstream.KeyValue
	updates chan jetstream.KeyValueEntry
}

func (k *fakeKV) WatchAll(context.Context, ...jetstream.WatchOpt) (jetstream.KeyWatcher, error) {
	return k, nil
}
func (k *fakeKV) Updates() <-chan jetstream.KeyValueEntry { return k.updates }
func (k *fakeKV) Stop() error                             { return nil }

type fakeBuckets struct{ kv *fakeKV }

func (b fakeBuckets) WaitForBucket(context.Context, string, time.Duration) (jetstream.KeyValue, error) {
	return b.kv, nil
}

// culledValue is an ENTITY_STATES value carrying phase=culled.
var culledValue = []byte(`{"triples":[{"predicate":"` + boidgraph.BoidPhasePredicate + `","object":"` + boidgraph.PhaseCulled + `"}]}`)

// gatedDeleter is the reclaimer: reads succeed, and each Delete waits for a
// value on its release channel (nil: return at once) and returns it.
type gatedDeleter struct {
	mu      sync.Mutex
	deletes []string
	release chan error
}

func (g *gatedDeleter) ReadAuthoritative(context.Context, string) (*graph.ExactEntity, error) {
	return &graph.ExactEntity{KVRevision: 1}, nil
}

func (g *gatedDeleter) Delete(_ context.Context, req projection.DeleteMutation) (projection.MutationReceipt, error) {
	g.mu.Lock()
	g.deletes = append(g.deletes, req.EntityID)
	g.mu.Unlock()
	if g.release == nil {
		return projection.MutationReceipt{}, nil
	}
	return projection.MutationReceipt{}, <-g.release
}

func (g *gatedDeleter) count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.deletes)
}

// createdIDs returns the entity IDs the spawner was asked to create.
func (f *fakeSpawner) createdIDs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, 0, len(f.created))
	for _, p := range f.created {
		out = append(out, p.EntityID())
	}
	return out
}

// watchRig is a Component running the real cull watcher over a fake ordered
// watch, with the reclaim waiter's parts faked: the fence and marker succeed
// and every applied-sequence read answers reached.
type watchRig struct {
	c       *Component
	kv      *fakeKV
	log     *fenceLog
	deleter *gatedDeleter
	spawner *fakeSpawner
}

func newWatchRig(t *testing.T, deleter *gatedDeleter) *watchRig {
	t.Helper()
	log := &fenceLog{}
	kv := &fakeKV{updates: make(chan jetstream.KeyValueEntry)}
	spawner := &fakeSpawner{}
	c := &Component{
		logger: slog.Default(), org: "c360", platform: "semboids",
		fencer: &fakeFencer{log: log}, buckets: fakeBuckets{kv: kv},
		markers:   &fakeMarkers{log: log, ack: &jetstream.PubAck{Stream: "ENTITY", Sequence: 10}},
		applied:   &fakeApplied{reply: []byte(`{"reached":true}`)},
		reclaimer: deleter, spawner: spawner,
		reclaims: newReclaimQueue(nil), drainPool: newDrainPool(4),
		population: newPopulationState(0, 2), seedCount: 2,
	}
	c.population.holdSpawns()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.runCullWatcher(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done; c.drainPool.wait() })
	return &watchRig{c: c, kv: kv, log: log, deleter: deleter, spawner: spawner}
}

// send delivers entries in order, then a non-boid barrier entry: when the
// barrier is taken, the watcher has finished every entry before it.
func (r *watchRig) send(entries ...jetstream.KeyValueEntry) {
	for _, e := range append(entries, fakeEntry{key: "c360.semboids.sim.zone.predator.1", value: []byte(`{}`)}) {
		r.kv.updates <- e
	}
}

func culled(id uint32) jetstream.KeyValueEntry {
	return fakeEntry{key: boidgraph.BoidEntityID("c360", "semboids", id), value: culledValue, op: jetstream.KeyValuePut}
}

func deleted(id uint32) jetstream.KeyValueEntry {
	return fakeEntry{key: boidgraph.BoidEntityID("c360", "semboids", id), op: jetstream.KeyValueDelete}
}

// replayed is the watch's end-of-initial-replay marker.
var replayed jetstream.KeyValueEntry

// count returns how many logged fence events equal e.
func (r *watchRig) count(e string) int {
	r.log.mu.Lock()
	defer r.log.mu.Unlock()
	n := 0
	for _, got := range r.log.events {
		if got == e {
			n++
		}
	}
	return n
}

// release drives the fenced reclaims: the queued fenceReclaim runs, then one
// poll answers reached and the delete runs.
func (r *watchRig) release() {
	r.c.drainPool.wait()
	r.c.pollReclaims(context.Background())
}

// Correct (add-cull-fence D5): a spawn requested before the watcher's
// initial replay is not allocated until the replay ends, so by then the
// retained culled boid 2's lifetime is open and a fresh boid handed ID 2 is
// parked, not created. Removals still drain while spawns are held. Wrong:
// admitting spawns at start or on the first entry, or creating the boid on
// ID 2 while its predecessor's reclaim is open.
//
// spec: boid-lifecycle / A spawn reusing a culled boid's ID waits for its delete
func TestSpawnsWaitForTheCullWatchersReplay(t *testing.T) {
	r := newWatchRig(t, &gatedDeleter{release: make(chan error)})
	if r.c.population.stageSpawn(1) != 1 {
		t.Fatal("spawn refused")
	}
	if spawns, _ := r.c.population.drain(); spawns != 0 {
		t.Fatalf("spawns drained before the watch started: %d", spawns)
	}
	r.send(culled(2))
	spawns, removals := r.c.population.drain()
	if spawns != 0 || fmt.Sprint(removals) != "[2]" {
		t.Fatalf("mid-replay drain = %d spawns, removals %v; want 0 and [2]", spawns, removals)
	}
	r.send(replayed)
	if spawns, _ := r.c.population.drain(); spawns != 1 {
		t.Fatalf("drain after replay = %d spawns, want 1", spawns)
	}
	// The fresh allocator hands that spawn ID 2 (seeds 0 and 1).
	r.c.population.stageCreate([]uint32{2})
	r.c.createPending(context.Background())
	r.c.drainPool.wait()
	if got := r.spawner.createdIDs(); len(got) != 0 {
		t.Fatalf("created %v while boid 2's reclaim is open, want none", got)
	}
}

// Correct: the key opens, and the parked successor's Create runs as a
// successor, only once the delete worker has returned success and the
// ordered watch has delivered the key's delete, whichever comes last. A
// failed delete never opens it, even with the watch delete seen. Wrong:
// opening on either completion alone, or on a failed delete.
//
// spec: boid-lifecycle / A reused boid ID is reclaimed once per lifetime
func TestKeyOpensOnlyAfterDeleteAndWatchDelete(t *testing.T) {
	for _, order := range []string{"delete then watch", "watch then delete", "failed delete then watch"} {
		t.Run(order, func(t *testing.T) {
			deleter := &gatedDeleter{release: make(chan error, 1)}
			r := newWatchRig(t, deleter)
			r.send(culled(2), replayed)
			r.c.population.stageCreate([]uint32{2})
			r.c.createPending(context.Background())

			first, second := func() {}, func() {}
			deleteStep := func() {
				if strings.HasPrefix(order, "failed") {
					deleter.release <- &projection.MutationError{Kind: projection.MutationCommitUnknown}
				} else {
					deleter.release <- nil
				}
				r.release()
				r.c.drainPool.wait()
			}
			watchStep := func() { r.send(deleted(2)) }
			if order == "watch then delete" {
				first, second = watchStep, deleteStep
			} else {
				first, second = deleteStep, watchStep
			}

			first()
			r.c.createPending(context.Background())
			r.c.drainPool.wait()
			if r.count("open 2") != 0 || len(r.spawner.createdIDs()) != 0 {
				t.Fatalf("after one completion: opens %d, creates %v; want 0 and none",
					r.count("open 2"), r.spawner.createdIDs())
			}
			second()
			r.c.createPending(context.Background())
			r.c.drainPool.wait()
			wantOpen, wantCreates := 1, "[c360.semboids.sim.flock.boid.2]"
			if strings.HasPrefix(order, "failed") {
				wantOpen, wantCreates = 0, "[]"
			}
			if r.count("open 2") != wantOpen || fmt.Sprint(r.spawner.createdIDs()) != wantCreates {
				t.Fatalf("after both: opens %d, creates %v; want %d and %s",
					r.count("open 2"), r.spawner.createdIDs(), wantOpen, wantCreates)
			}
		})
	}
}

// Correct: culled updates repeated within one lifetime (the marker's own
// write, a queued snapshot) start one reclaim: one removal, one fence, one
// marker, one delete. After the lifetime ends, a later cull of a boid on the
// same ID is a new lifetime with its own removal, fence, marker and delete.
// Wrong: a process-long seen set (the second boid is never reclaimed) or
// none (a reclaim per update).
//
// spec: boid-lifecycle / A reused boid ID is reclaimed once per lifetime
func TestRepeatedCulledUpdatesAreOneReclaimPerLifetime(t *testing.T) {
	r := newWatchRig(t, &gatedDeleter{})
	r.send(replayed, culled(2), culled(2), culled(2))
	r.release()
	r.c.drainPool.wait()
	r.send(culled(2), deleted(2))
	if r.count("fence 2") != 1 || r.count("publish entity.boid.fence") != 1 || r.deleter.count() != 1 || r.count("open 2") != 1 {
		t.Fatalf("first lifetime: fences %d markers %d deletes %d opens %d; want 1 each",
			r.count("fence 2"), r.count("publish entity.boid.fence"), r.deleter.count(), r.count("open 2"))
	}
	if _, removals := r.c.population.drain(); fmt.Sprint(removals) != "[2]" {
		t.Fatalf("first lifetime removals = %v, want [2]", removals)
	}

	r.send(culled(2), culled(2)) // the successor on ID 2 is culled
	r.release()
	r.c.drainPool.wait()
	r.send(deleted(2))
	if r.count("fence 2") != 2 || r.count("publish entity.boid.fence") != 2 || r.deleter.count() != 2 || r.count("open 2") != 2 {
		t.Fatalf("second lifetime: fences %d markers %d deletes %d opens %d; want 2 each",
			r.count("fence 2"), r.count("publish entity.boid.fence"), r.deleter.count(), r.count("open 2"))
	}
	if _, removals := r.c.population.drain(); fmt.Sprint(removals) != "[2]" {
		t.Fatalf("second lifetime removals = %v, want [2]", removals)
	}
}

// Correct: a delete completion from an ended lifetime cannot end the next
// one; only that lifetime's own delete and watch delete open the key.
// Wrong: matching completions by ID alone.
//
// spec: boid-lifecycle / A reused boid ID is reclaimed once per lifetime
func TestStaleDeleteCompletionCannotEndTheNextLifetime(t *testing.T) {
	var l keyLifetimes
	gate := &fakeFencer{log: &fenceLog{}}
	first, _ := l.begin(2, gate)
	l.deleteCompleted(2, first, gate)
	if ended, _ := l.keyDeleted(2, gate); !ended {
		t.Fatal("first lifetime did not end on its delete and watch delete")
	}
	second, ok := l.begin(2, gate)
	if !ok || second == first {
		t.Fatalf("second lifetime = %d (opened %v), want a new one", second, ok)
	}
	if ended, _ := l.deleteCompleted(2, first, gate); ended {
		t.Fatal("a stale delete completion ended the next lifetime")
	}
	if ended, _ := l.keyDeleted(2, gate); ended {
		t.Fatal("the next lifetime ended without its own delete completion")
	}
	if ended, _ := l.deleteCompleted(2, second, gate); !ended {
		t.Fatal("the next lifetime did not end on its own completions")
	}
}

// phaseReader answers the authoritative read with an entity carrying phase
// ("" for none).
type phaseReader struct {
	gatedDeleter
	phase string
}

func (r *phaseReader) ReadAuthoritative(_ context.Context, id string) (*graph.ExactEntity, error) {
	e := &graph.EntityState{ID: id}
	if r.phase != "" {
		e.Triples = []message.Triple{{Subject: id, Predicate: boidgraph.BoidPhasePredicate, Object: r.phase}}
	}
	return &graph.ExactEntity{Entity: e, KVRevision: 1}, nil
}

// scriptedSpawner answers Create from script, then nil, counting calls.
type scriptedSpawner struct {
	mu     sync.Mutex
	script []error
	calls  int
}

func (s *scriptedSpawner) Create(context.Context, lifecycle.Participant) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	if s.calls <= len(s.script) {
		return s.script[s.calls-1]
	}
	return nil
}

// Correct: an "already exists" answer is decided by the entity's phase. A
// successor finding any phase fails after one call: a phase establishes
// neither who wrote it nor which lifetime owns the key. A seed or ordinary
// spawn finding any phase is reattached. No phase means the boid's
// first snapshot created the entity between Create's read and its create:
// Create is retried and attaches. Seeds are never parked. Wrong: a successor
// reported created onto its predecessor, or a boid left without a phase
// because the race counted as success.
//
// spec: boid-lifecycle / A spawn reusing a culled boid's ID waits for its delete
func TestSuccessorCreateFailsOnAlreadyManaged(t *testing.T) {
	exists := fmt.Errorf("lifecycle: create: %w", lifecycle.ErrAlreadyExists)
	cases := []struct {
		name      string
		successor bool
		phase     string
		wantErr   bool
		wantCalls int
	}{
		{"successor on its predecessor's culled phase", true, boidgraph.PhaseCulled, true, 1},
		{"successor on an active phase", true, boidgraph.PhaseActive, true, 1},
		{"seed reattaches to a retained phase", false, boidgraph.PhaseCulled, false, 1},
		{"successor racing its first snapshot", true, "", false, 2},
		{"spawn racing its first snapshot", false, "", false, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spawner := &scriptedSpawner{script: []error{exists}}
			reader := phaseReader{phase: tc.phase}
			c := &Component{logger: slog.Default(), spawner: spawner, reclaimer: &reader}
			err := c.createWithRetry(context.Background(), "c360.semboids.sim.flock.boid.2", tc.successor)
			if (err != nil) != tc.wantErr || spawner.calls != tc.wantCalls {
				t.Fatalf("err = %v after %d Creates; want error %v after %d", err, spawner.calls, tc.wantErr, tc.wantCalls)
			}
			if tc.wantErr && !errors.Is(err, lifecycle.ErrAlreadyExists) {
				t.Fatalf("err = %v, want ErrAlreadyExists", err)
			}
		})
	}

	spawner := &fakeSpawner{}
	s := &Component{logger: slog.Default(), org: "c360", platform: "semboids", spawner: spawner,
		population: newPopulationState(0, 2), drainPool: newDrainPool(1), seedCount: 2}
	s.lifetimes.begin(1, nil)
	s.population.stageCreate([]uint32{1})
	s.createPending(context.Background())
	s.drainPool.wait()
	if got := fmt.Sprint(spawner.createdIDs()); got != "[c360.semboids.sim.flock.boid.1]" {
		t.Fatalf("seed creates = %s, want boid 1 created despite its open lifetime", got)
	}
}

// Correct (round 3 ruling, finding 1): ENTITY_STATES is shared, so only this
// sim's full canonical key drives local state. Another platform's culled boid
// 2 starts no local reclaim; after the local delete worker succeeds, another
// platform's delete of its boid 2 followed by a duplicate local culled update
// leaves the local key closed, the successor parked and one marker
// published, until the local key's own delete arrives. Wrong: matching keys
// by the numeric suffix (the foreign delete ends the local lifetime and the
// duplicate starts a second reclaim).
//
// spec: boid-lifecycle / A reused boid ID is reclaimed once per lifetime
func TestForeignKeyCannotDriveTheLocalLifetime(t *testing.T) {
	foreign := boidgraph.BoidEntityID("c360", "other", 2)
	r := newWatchRig(t, &gatedDeleter{})
	r.send(replayed, fakeEntry{key: foreign, value: culledValue, op: jetstream.KeyValuePut})
	if r.count("close 2") != 0 || r.count("fence 2") != 0 {
		t.Fatalf("another platform's cull touched local boid 2: closes %d fences %d", r.count("close 2"), r.count("fence 2"))
	}

	r.send(culled(2))
	r.c.population.stageCreate([]uint32{2})
	r.c.createPending(context.Background())
	r.release()
	r.c.drainPool.wait()
	if r.deleter.count() != 1 {
		t.Fatalf("local deletes = %d, want 1", r.deleter.count())
	}
	r.send(fakeEntry{key: foreign, op: jetstream.KeyValueDelete}, culled(2))
	r.c.createPending(context.Background())
	r.c.drainPool.wait()
	if opens, markers, creates := r.count("open 2"), r.count("publish entity.boid.fence"), r.spawner.createdIDs(); opens != 0 || markers != 1 || len(creates) != 0 {
		t.Fatalf("before the local delete notification: opens %d markers %d creates %v; want 0, 1 and none", opens, markers, creates)
	}

	r.send(deleted(2))
	r.c.createPending(context.Background())
	r.c.drainPool.wait()
	if opens, markers, creates := r.count("open 2"), r.count("publish entity.boid.fence"), fmt.Sprint(r.spawner.createdIDs()); opens != 1 || markers != 1 || creates != "[c360.semboids.sim.flock.boid.2]" {
		t.Fatalf("after the local delete notification: opens %d markers %d creates %s; want 1, 1 and boid 2", opens, markers, creates)
	}
}
