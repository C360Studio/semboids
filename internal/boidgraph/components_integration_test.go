//go:build integration

// Package boidgraph_test's integration helper: starting real
// SemEngine components (graph-ingest, graph-index) for the snapshot, probe
// and migration tests. Flock grouping is tested in internal/api.
package boidgraph_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/types"
)

// startComponent creates and starts a lifecycle component, failing the test
// on any error and registering cleanup.
func startComponent(
	t *testing.T, ctx context.Context, registry *component.Registry,
	deps component.Dependencies, instance, factory string, cfg map[string]any,
) {
	t.Helper()
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal %s config: %v", instance, err)
	}
	inst, err := createTestComponent(registry, instance, types.ComponentConfig{
		Type: types.ComponentTypeProcessor, Name: factory, Enabled: true, Config: raw,
	}, deps)
	if err != nil {
		t.Fatalf("create %s: %v", instance, err)
	}
	lc, ok := component.AsLifecycleComponent(inst)
	if !ok {
		t.Fatalf("%s is not a lifecycle component", instance)
	}
	if err := lc.Initialize(); err != nil {
		t.Fatalf("initialize %s: %v", instance, err)
	}
	if err := lc.Start(ctx); err != nil {
		t.Fatalf("start %s: %v", instance, err)
	}
	t.Cleanup(func() { _ = lc.Stop(testStopContext(t)) })
}
