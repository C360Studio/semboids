package sim

import (
	"math/rand/v2"
	"sync"
	"testing"
)

// spec: flock-physics / Population is mutable between ticks
func TestPopulationStateStagesAndDrains(t *testing.T) {
	p := newPopulationState(0, 0)
	p.stageSpawn(3)
	p.stageSpawn(2)
	p.stageRemoval(1, 4)
	p.stageRemoval(7)

	spawns, removals := p.drain()
	if spawns != 5 {
		t.Fatalf("spawns = %d, want 5", spawns)
	}
	if len(removals) != 3 || removals[0] != 1 || removals[1] != 4 || removals[2] != 7 {
		t.Fatalf("removals = %v, want [1 4 7]", removals)
	}

	// Drained → empty, so the tick loop skips the engine mutation.
	spawns, removals = p.drain()
	if spawns != 0 || removals != nil {
		t.Fatalf("after drain: %d/%v, want 0/nil", spawns, removals)
	}
}

// spec: flock-physics / Population is mutable between ticks
// TestPopulationStateConcurrentStaging exercises the mutex under -race:
// concurrent stagers plus a drainer must not race.
func TestPopulationStateConcurrentStaging(t *testing.T) {
	p := newPopulationState(0, 0)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(id uint32) {
			defer wg.Done()
			for range 100 {
				p.stageSpawn(1)
				p.stageRemoval(id)
			}
		}(uint32(i))
	}
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-done:
				return
			default:
				p.drain()
			}
		}
	}()
	wg.Wait()
	close(done)

	// Whatever's left drains cleanly.
	spawns, _ := p.drain()
	if spawns < 0 {
		t.Fatal("negative spawns")
	}
}

// spec: population-control / A population ceiling bounds spawn waves and churn
func TestPopulationCeilingTrimsWaves(t *testing.T) {
	// Spec scenario: 990 live, ceiling 1000, a wave of 50 admits 10.
	p := newPopulationState(1000, 990)
	if got := p.stageSpawn(50); got != 10 {
		t.Fatalf("990 live + 50: admitted %d, want 10", got)
	}
	if got := p.stageSpawn(5); got != 0 {
		t.Fatalf("staged to the ceiling, +5: admitted %d, want 0", got)
	}
	if spawns, _ := p.drain(); spawns != 10 {
		t.Fatalf("drained %d, want 10", spawns)
	}
	p.applied(1000)
	if got := p.stageSpawn(50); got != 0 {
		t.Fatalf("1000 live + 50: admitted %d, want 0", got)
	}

	// A wave staged between drain and applied must see the drained spawns as
	// in flight, or it overshoots: 5 live + 5 drained leaves no room under 10.
	p = newPopulationState(10, 5)
	p.stageSpawn(5)
	p.drain()
	if got := p.stageSpawn(3); got != 0 {
		t.Fatalf("5 live + 5 in flight under 10, +3: admitted %d, want 0", got)
	}
	p.applied(10)
	// Removals free room only once applied: 3 culled → 7 live → 3 admitted.
	p.stageRemoval(1, 2, 3)
	p.drain()
	p.applied(7)
	if got := p.stageSpawn(5); got != 3 {
		t.Fatalf("7 live under 10, +5: admitted %d, want 3", got)
	}

	// Ceiling 0 is unbounded (unit-test construction).
	if got := newPopulationState(0, 0).stageSpawn(1 << 20); got != 1<<20 {
		t.Fatalf("unbounded: admitted %d", got)
	}
}

// TestPopulationCeilingHistories drives random histories of stage, drain,
// apply and removal against a test-owned model of the engine population, and
// checks the requirement's laws after every step: live + in-flight + staged
// never exceeds the ceiling; a trimmed wave fills the flock exactly to the
// ceiling (no under-admission); every admitted boid reaches the engine.
// Seeded examples, not testing.F: the inputs are small integers and the
// boundary (partial and fully refused waves) is asserted reached below.
//
// spec: population-control / A population ceiling bounds spawn waves and churn
func TestPopulationCeilingHistories(t *testing.T) {
	var partial, refusedAll int
	for seed := range uint64(400) {
		rng := rand.New(rand.NewPCG(seed, 7))
		ceiling := 1 + rng.IntN(60)
		engine := rng.IntN(ceiling + 1) // seed population <= ceiling
		p := newPopulationState(ceiling, engine)
		staged, inflight, pendingRemovals := 0, 0, 0
		var drainedRemovals int
		requested, admittedTotal, appliedTotal := 0, 0, 0
		for step := range 80 {
			switch op := rng.IntN(4); op {
			case 0: // stage a wave
				n := 1 + rng.IntN(15)
				got := p.stageSpawn(n)
				if got < 0 || got > n {
					t.Fatalf("seed %d step %d: admitted %d of %d", seed, step, got, n)
				}
				requested += n
				admittedTotal += got
				staged += got
				if got < n {
					if engine+inflight+staged != ceiling {
						t.Fatalf("seed %d step %d: trimmed wave left %d of %d (engine %d in-flight %d staged %d)",
							seed, step, engine+inflight+staged, ceiling, engine, inflight, staged)
					}
					if got == 0 {
						refusedAll++
					} else {
						partial++
					}
				}
			case 1: // stage a removal of boids that exist
				if engine-pendingRemovals > 0 {
					p.stageRemoval(uint32(step))
					pendingRemovals++
				}
			case 2: // tick loop drains
				spawns, removals := p.drain()
				if spawns != staged {
					t.Fatalf("seed %d step %d: drained %d, model staged %d", seed, step, spawns, staged)
				}
				inflight += spawns
				staged = 0
				drainedRemovals += len(removals)
				pendingRemovals -= len(removals)
			case 3: // tick loop applies what it drained
				engine += inflight
				appliedTotal += inflight
				engine -= drainedRemovals
				inflight, drainedRemovals = 0, 0
				p.applied(engine)
			}
			if engine+inflight+staged > ceiling {
				t.Fatalf("seed %d step %d: %d boids over ceiling %d", seed, step, engine+inflight+staged, ceiling)
			}
		}
		if admittedTotal != appliedTotal+inflight+staged {
			t.Fatalf("seed %d: admitted %d != applied %d + in flight %d + staged %d",
				seed, admittedTotal, appliedTotal, inflight, staged)
		}
		if requested < admittedTotal {
			t.Fatalf("seed %d: admitted %d more than requested %d", seed, admittedTotal, requested)
		}
	}
	if partial == 0 || refusedAll == 0 {
		t.Fatalf("boundary not reached: partial waves %d, fully refused %d", partial, refusedAll)
	}
}
