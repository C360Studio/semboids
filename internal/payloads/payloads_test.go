package payloads

import (
	"slices"
	"testing"

	"github.com/c360studio/semengine/payloadregistry"
)

// spec: migration-qualification / Payloads are registered per package from one list
func TestRegisterDeclaresTheBinaryPayloadSet(t *testing.T) {
	reg := payloadregistry.New()
	if err := Register(reg); err != nil {
		t.Fatalf("Register: %v", err)
	}

	// Oracle: domain.category.version of the five registrations SemBoids reads
	// (message/generic_json.go, pkg/lifecycle/harness_entity.go,
	// internal/zone/payload.go, internal/boidgraph/payload.go and fence.go).
	want := []string{"boids.boid.v1", "boids.fence.v1", "boids.zone.v1", "core.json.v1", "lifecycle.harness.v1"}
	var got []string
	for key := range reg.List() {
		got = append(got, key)
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("registered types = %v, want %v", got, want)
	}

	if err := Register(reg); err == nil {
		t.Fatal("second Register on the same registry succeeded; want a duplicate-type error")
	}
}
