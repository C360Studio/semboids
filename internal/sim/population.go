package sim

import "sync"

// populationState stages boid spawn/despawn deltas off the tick loop. The
// spawn API, the churn ticker, and the cull watcher all stage under the mutex;
// the tick loop drains once per tick and applies the deltas to the engine
// between ticks — the hot per-tick path never touches locks, KV, or lifecycle
// (ADR-001). Mirrors steeringState's stage/drain discipline.
type populationState struct {
	mu       sync.Mutex
	spawns   int
	removals []uint32
	// stagedRemovals numbers each stageRemoval call; appliedRemovals is the
	// number drained so far. Only the tick loop drains, so appliedRemovals
	// changes only there: a snapshot taken after a drain carries no boid
	// removed by a call numbered at or below it (add-cull-fence).
	stagedRemovals  uint64
	appliedRemovals uint64
	// pendingCreate holds engine-allocated IDs awaiting Manager.Create. The
	// tick loop stages them (fast, lock-only) after AddBoids; the off-loop
	// spawn-create goroutine drains and Creates at NATS pace — so a
	// create-melt backs up here, never onto the tick loop.
	pendingCreate []uint32

	// Population ceiling (fix-sim-self-measurement D4). live is the engine
	// population as of the last applied drain; inflight holds spawns drained
	// but not yet reflected in live, so a wave staged between drain and
	// applied cannot overshoot. maxBoids <= 0 means unbounded.
	maxBoids int
	live     int
	inflight int
}

func newPopulationState(maxBoids, live int) *populationState {
	return &populationState{maxBoids: maxBoids, live: live}
}

// stageSpawn queues up to n boids to add on the next tick, trimmed so live,
// in-flight and staged boids never exceed the ceiling, and returns how many it
// admitted.
func (p *populationState) stageSpawn(n int) int {
	if n <= 0 {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.maxBoids > 0 {
		n = max(0, min(n, p.maxBoids-p.live-p.inflight-p.spawns))
	}
	p.spawns += n
	return n
}

// applied records the engine population after the tick loop applied a drain.
func (p *populationState) applied(live int) {
	p.mu.Lock()
	p.live, p.inflight = live, 0
	p.mu.Unlock()
}

// stageRemoval queues boid IDs to remove on the next tick and returns the
// call's removal number: every snapshot whose removalsApplied is at or past it
// was taken after these boids left physics.
func (p *populationState) stageRemoval(ids ...uint32) uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(ids) == 0 {
		return p.stagedRemovals
	}
	p.removals = append(p.removals, ids...)
	p.stagedRemovals++
	return p.stagedRemovals
}

// removalsApplied returns the number of the last removal call drained.
func (p *populationState) removalsApplied() uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.appliedRemovals
}

// drain takes and clears the staged deltas — called once per tick by the loop.
// Returns (0, nil) when nothing is staged, so the tick loop skips the engine
// mutation entirely and a fixed-population run stays deterministic.
func (p *populationState) drain() (spawns int, removals []uint32) {
	p.mu.Lock()
	defer p.mu.Unlock()
	spawns, removals = p.spawns, p.removals
	p.inflight += spawns
	p.spawns, p.removals = 0, nil
	p.appliedRemovals = p.stagedRemovals
	return spawns, removals
}

// stageCreate queues engine-allocated IDs for the off-loop Manager.Create.
func (p *populationState) stageCreate(ids []uint32) {
	if len(ids) == 0 {
		return
	}
	p.mu.Lock()
	p.pendingCreate = append(p.pendingCreate, ids...)
	p.mu.Unlock()
}

// drainCreates takes and clears the pending-create IDs — the spawn-create
// goroutine's queue, independent of the tick loop's drain().
func (p *populationState) drainCreates() []uint32 {
	p.mu.Lock()
	defer p.mu.Unlock()
	ids := p.pendingCreate
	p.pendingCreate = nil
	return ids
}
