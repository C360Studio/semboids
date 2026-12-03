package boidgraph_test

import (
	"context"
	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/types"
	"testing"
	"time"
)

func testStopContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// createTestComponent builds one component through the registry's admission
// seam; SemEngine exposes no factory lookup.
func createTestComponent(reg *component.Registry, instance string, cfg types.ComponentConfig, deps component.Dependencies) (component.Discoverable, error) {
	return reg.CreateComponent(instance, cfg, deps, nil)
}
