package sim

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semstreams/component"
	"github.com/c360studio/semstreams/metric"
)

// spec: population-control / A population ceiling bounds spawn waves and churn
func TestComponentCeilingConfig(t *testing.T) {
	disc, err := NewComponent(json.RawMessage(`{}`), component.Dependencies{})
	if err != nil {
		t.Fatalf("NewComponent: %v", err)
	}
	if got := disc.(*Component).config.MaxBoids; got != 1000 {
		t.Fatalf("default max_boids = %d, want 1000", got)
	}
	_, err = NewComponent(json.RawMessage(`{"boids": 1001}`), component.Dependencies{})
	if err == nil || !strings.Contains(err.Error(), "max_boids") {
		t.Fatalf("1001 boids under the default ceiling: err = %v, want a max_boids rejection", err)
	}
	if _, err = NewComponent(json.RawMessage(`{"boids": 1000}`), component.Dependencies{}); err != nil {
		t.Fatalf("1000 boids at the ceiling: %v", err)
	}
}

// spec: population-control / A population ceiling bounds spawn waves and churn
func TestComponentSpawnBoidsCountsRefused(t *testing.T) {
	disc, err := NewComponent(json.RawMessage(`{"boids": 200, "max_boids": 205}`),
		component.Dependencies{MetricsRegistry: metric.NewMetricsRegistry()})
	if err != nil {
		t.Fatalf("NewComponent: %v", err)
	}
	comp := disc.(*Component)
	if got := comp.SpawnBoids(10); got != 5 {
		t.Fatalf("200 live under 205, +10: admitted %d, want 5", got)
	}
	if got := comp.SpawnBoids(3); got != 0 {
		t.Fatalf("at the ceiling, +3: admitted %d, want 0", got)
	}
	if got := metricValue(t, comp.metrics.refused); got != 8 {
		t.Fatalf("spawns_refused_total = %v, want 8 (5 + 3)", got)
	}
}

// TestComponentTickLoopRecordsLivePopulation proves the tick loop feeds the
// ceiling: without the live count recorded after a drain, a culled boid would
// never free room.
//
// spec: population-control / A population ceiling bounds spawn waves and churn
func TestComponentTickLoopRecordsLivePopulation(t *testing.T) {
	comp, frames, _ := newTestComponentCfg(t, map[string]any{
		"boids": 10, "max_boids": 12, "tick_hz": 200, "seed": 42,
	})
	victim := comp.engine.Boids()[0].ID
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := comp.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { _ = comp.Stop(testStopContext(t)) }()

	waitPopulation := func(want int) {
		t.Helper()
		deadline := time.After(2 * time.Second)
		for {
			select {
			case data := <-frames:
				if _, boids := decodeFrame(t, data); len(boids) == want {
					return
				}
			case <-deadline:
				t.Fatalf("timed out waiting for population %d", want)
			}
		}
	}
	if got := comp.SpawnBoids(5); got != 2 {
		t.Fatalf("10 live under 12, +5: admitted %d, want 2", got)
	}
	waitPopulation(12)
	comp.population.stageRemoval(victim)
	waitPopulation(11)
	if got := comp.SpawnBoids(5); got != 1 {
		t.Fatalf("11 live under 12 after a removal, +5: admitted %d, want 1", got)
	}
}
