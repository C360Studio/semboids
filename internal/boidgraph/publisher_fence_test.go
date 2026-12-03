package boidgraph

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/c360studio/semboids/internal/flock"
)

// gatedStream holds its first batch until release is closed, signalling
// entered when that batch starts, and logs every batch's return so a test can
// order it against a fence's return.
type gatedStream struct {
	fakeStream
	entered chan struct{}
	release chan struct{}
	log     *eventLog
	first   sync.Once
}

func (g *gatedStream) PublishBatchToStream(ctx context.Context, subject string, msgs [][]byte) error {
	g.first.Do(func() {
		close(g.entered)
		<-g.release
	})
	err := g.fakeStream.PublishBatchToStream(ctx, subject, msgs)
	g.log.add("batch returned")
	return err
}

type eventLog struct {
	mu     sync.Mutex
	events []string
}

func (l *eventLog) add(e string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, e)
}

func (l *eventLog) snapshot() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.events...)
}

// snapshotIDs builds a snapshot of the given boid IDs, no neighbors.
func snapshotIDs(tick uint64, ids ...uint32) Snapshot {
	boids := make([]flock.Boid, len(ids))
	for i, id := range ids {
		boids[i] = flock.Boid{ID: id}
	}
	return BuildSnapshot(tick, time.UnixMilli(1000), boids, nil)
}

// Correct: the fence answer waits for the in-flight batch carrying boid 7, and
// the snapshot queued behind it publishes only 6 and 8. Wrong: answering at
// once (a buffered request), filtering only snapshots offered after the fence,
// or letting Run's select pick the queued snapshot before the pending fence
// (a coin flip, hence the rounds: a mutant survives 20 with p = 2^-20).
//
// spec: graph-snapshots / The publisher stops publishing a culled boid
func TestPublisherFenceWaitsForInFlightBatchAndExcludesQueued(t *testing.T) {
	for range 20 {
		fenceRound(t)
	}
}

func fenceRound(t *testing.T) {
	t.Helper()
	log := &eventLog{}
	stream := &gatedStream{entered: make(chan struct{}), release: make(chan struct{}), log: log}
	p := NewPublisher(stream, nil, "c360", "semboids", nil, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go p.Run(ctx)

	if !p.Offer(snapshotIDs(1, 6, 7, 8)) {
		t.Fatal("Offer rejected with empty buffer")
	}
	<-stream.entered // batch for tick 1, carrying boid 7, is in flight
	if !p.Offer(snapshotIDs(2, 6, 7, 8)) {
		t.Fatal("Offer rejected the queued snapshot")
	}

	fenced := make(chan error, 1)
	go func() {
		err := p.Fence(ctx, 7, 1)
		log.add("fence returned")
		fenced <- err
	}()
	// Proving a negative (the answer has not come) needs a bounded wait: a
	// fence answered without waiting would log within this window, and the
	// fence is pending on Run before the batch is released.
	time.Sleep(20 * time.Millisecond)
	if got := log.snapshot(); len(got) != 0 {
		t.Fatalf("events before the in-flight batch was released = %v, want none", got)
	}
	close(stream.release)

	if err := <-fenced; err != nil {
		t.Fatalf("Fence: %v", err)
	}
	waitFor(t, func() bool { snaps, _, _ := p.Counts(); return snaps == 2 })

	want := []boidTick{{6, 1}, {7, 1}, {8, 1}, {6, 2}, {8, 2}}
	got := stream.recordedOrder(t)
	if len(got) != len(want) {
		t.Fatalf("published %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("published %v, want %v", got, want)
		}
	}
	// The fence answer's own log line may land after the tick-2 batch; what
	// must hold is that the tick-1 batch returned first.
	if events := log.snapshot(); events[0] != "batch returned" {
		t.Fatalf("events = %v, want the tick-1 batch to return before the fence", events)
	}
}

// Correct: a fenced boid whose neighbor set empties gets no reconcile — no
// write of the boid follows its fence. Wrong: the reconcile still fires.
//
// spec: graph-snapshots / The publisher stops publishing a culled boid
func TestPublisherFencedBoidGetsNoNeighborClear(t *testing.T) {
	stream := &fakeStream{}
	reconciler := &fakeReconciler{}
	p := NewPublisher(stream, reconciler, "c360", "semboids", nil, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go p.Run(ctx)

	p.Offer(snapshotWith(1, map[uint32][]uint32{0: {1}, 1: {0}}))
	waitFor(t, func() bool { return stream.count() == 2 })
	if err := p.Fence(ctx, 0, 1); err != nil {
		t.Fatalf("Fence: %v", err)
	}
	// Tick 2 still carries boid 0 with neighbors (queued before physics
	// removal); tick 3 empties both sets. Only boid 1's emptying may clear.
	p.Offer(snapshotWith(2, map[uint32][]uint32{0: {1}, 1: {0}}))
	waitFor(t, func() bool { snaps, _, _ := p.Counts(); return snaps == 2 })
	p.Offer(snapshotWith(3, nil))
	waitFor(t, func() bool { snaps, _, _ := p.Counts(); return snaps == 3 })

	calls := reconciler.calls()
	if len(calls) != 1 || calls[0].EntityID != BoidEntityID("c360", "semboids", 1) {
		t.Fatalf("reconciles = %+v, want exactly one, for boid 1", calls)
	}
}

// Correct: Fence gives up with the caller's context when Run is not taking
// requests. Wrong: it blocks forever or reports success.
//
// spec: graph-snapshots / The publisher stops publishing a culled boid
func TestPublisherFenceHonoursContext(t *testing.T) {
	p := NewPublisher(&fakeStream{}, nil, "c360", "semboids", nil, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := p.Fence(ctx, 7, 1); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Fence without Run = %v, want context.DeadlineExceeded", err)
	}
}

// Correct: a fence hides boid 2 only in snapshots taken before its physics
// removal (number 1) applied; a snapshot at removal 1 carrying ID 2 is a new
// boid handed the ID (a fresh allocator after restart) and publishes. Wrong:
// hiding the ID for the process lifetime, or also at the removal itself.
//
// spec: graph-snapshots / The publisher stops publishing a culled boid
func TestPublisherFenceHidesOnlyTheCulledBoid(t *testing.T) {
	stream := &fakeStream{}
	p := NewPublisher(stream, nil, "c360", "semboids", nil, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go p.Run(ctx)

	if err := p.Fence(ctx, 2, 1); err != nil {
		t.Fatalf("Fence: %v", err)
	}
	before := snapshotIDs(1, 0, 1, 2) // taken before removal 1 applied
	p.Offer(before)
	waitFor(t, func() bool { snaps, _, _ := p.Counts(); return snaps == 1 })
	after := snapshotIDs(2, 0, 1, 2) // removal 1 applied; this 2 is a new boid
	after.RemovalsApplied = 1
	p.Offer(after)
	waitFor(t, func() bool { snaps, _, _ := p.Counts(); return snaps == 2 })

	want := []boidTick{{0, 1}, {1, 1}, {0, 2}, {1, 2}, {2, 2}}
	got := stream.recordedOrder(t)
	if len(got) != len(want) {
		t.Fatalf("published %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("published %v, want %v", got, want)
		}
	}
}

// Correct (add-cull-fence D5): while boid 1's key is closed for an earlier
// boid's reclaim, a later boid on ID 1 is in no snapshot and its emptied
// neighbor set gets no reconcile, though both snapshots were taken after the
// earlier boid's removal; once the key opens it publishes like boid 0. And a
// snapshot taken before that removal stays fenced out even after the key
// opens. Wrong: publishing on the removal watermark alone (the old delete
// could then erase the successor), reconciling a held boid, or letting the
// opened key carry a stale snapshot.
//
// spec: graph-snapshots / The publisher stops publishing a culled boid
func TestPublisherClosedKeyHoldsALaterBoidUntilOpened(t *testing.T) {
	t.Run("held then opened", func(t *testing.T) {
		stream := &fakeStream{}
		reconciler := &fakeReconciler{}
		p := NewPublisher(stream, reconciler, "c360", "semboids", nil, nil)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go p.Run(ctx)

		if err := p.Fence(ctx, 1, 1); err != nil {
			t.Fatalf("Fence: %v", err)
		}
		p.CloseKey(1)
		for tick, neighbors := range []map[uint32][]uint32{{0: {1}, 1: {0}}, nil} {
			s := snapshotWith(uint64(tick+1), neighbors)
			s.RemovalsApplied = 1 // the earlier boid 1 has left physics
			p.Offer(s)
			waitFor(t, func() bool { snaps, _, _ := p.Counts(); return snaps == uint64(tick+1) })
		}
		p.OpenKey(1)
		opened := snapshotWith(3, nil)
		opened.RemovalsApplied = 1
		p.Offer(opened)
		waitFor(t, func() bool { snaps, _, _ := p.Counts(); return snaps == 3 })

		want := []boidTick{{0, 1}, {0, 2}, {0, 3}, {1, 3}}
		if got := stream.recordedOrder(t); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("published %v, want %v", got, want)
		}
		calls := reconciler.calls()
		if len(calls) != 1 || calls[0].EntityID != BoidEntityID("c360", "semboids", 0) {
			t.Fatalf("reconciles = %+v, want exactly one, for boid 0", calls)
		}
	})
	t.Run("opened key keeps the removal watermark", func(t *testing.T) {
		stream := &fakeStream{}
		p := NewPublisher(stream, nil, "c360", "semboids", nil, nil)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go p.Run(ctx)

		if err := p.Fence(ctx, 1, 1); err != nil {
			t.Fatalf("Fence: %v", err)
		}
		p.CloseKey(1)
		p.OpenKey(1)
		p.Offer(snapshotIDs(1, 0, 1)) // taken before removal 1: the culled boid
		waitFor(t, func() bool { snaps, _, _ := p.Counts(); return snaps == 1 })
		later := snapshotIDs(2, 0, 1)
		later.RemovalsApplied = 1
		p.Offer(later)
		waitFor(t, func() bool { snaps, _, _ := p.Counts(); return snaps == 2 })

		want := []boidTick{{0, 1}, {0, 2}, {1, 2}}
		if got := stream.recordedOrder(t); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("published %v, want %v", got, want)
		}
	})
}
