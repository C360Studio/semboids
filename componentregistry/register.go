// Package componentregistry provides registration for all semboids
// components: the SemEngine components the flow consumes plus the
// semboids-owned sim input. Mirrors the sibling pattern in semdragons.
package componentregistry

import (
	"encoding/json"
	"fmt"

	"github.com/c360studio/semengine/component"
	wsoutput "github.com/c360studio/semengine/output/websocket"
	"github.com/c360studio/semengine/pkg/lifecycle"
	graphclustering "github.com/c360studio/semengine/processor/graph-clustering"
	graphindex "github.com/c360studio/semengine/processor/graph-index"
	graphingest "github.com/c360studio/semengine/processor/graph-ingest"
	"github.com/c360studio/semengine/processor/rule"

	"github.com/c360studio/semboids/internal/api"
	"github.com/c360studio/semboids/internal/sim"
)

// RegisterAll registers all components semboids uses with the given registry,
// with no lifecycle manager and no live controls.
func RegisterAll(registry *component.Registry) error {
	return RegisterWithControls(registry, nil, nil)
}

// RegisterWithControls registers each upstream component directly, the rule
// processor with the host's lifecycle manager (the predator-cull rule's
// lifecycle_transition needs it), and the sim with a factory that receives the
// same manager and, when controls is non-nil, binds the sim's live controls at
// construction. The rule control is bound by the host after composition
// (port-zone-steering-rules D1).
func RegisterWithControls(registry *component.Registry, controls *api.Controls, manager *lifecycle.Manager) error {
	upstream := []func(*component.Registry) error{
		wsoutput.Register,        // frames → browser
		graphingest.Register,     // zone + boid entities → ENTITY_STATES
		graphindex.Register,      // relationship indexes
		graphclustering.Register, // flock communities (COMMUNITY_INDEX); removed by #27
		func(r *component.Registry) error { return registerRules(r, manager) }, // zone transitions → steering
	}
	for _, register := range upstream {
		if err := register(registry); err != nil {
			return err
		}
	}

	factory := sim.NewFactory(manager)
	if controls != nil {
		build := factory
		factory = func(raw json.RawMessage, deps component.Dependencies) (component.Discoverable, error) {
			comp, err := build(raw, deps)
			if err != nil {
				return nil, err
			}
			control, ok := comp.(api.SimControl)
			if !ok {
				return nil, fmt.Errorf("sim does not implement application sim control")
			}
			controls.BindSim(control)
			return comp, nil
		}
	}
	return sim.RegisterWithFactory(registry, factory)
}

// registerRules registers the rule processor with manager, or with no
// lifecycle manager when manager is nil: RegisterWith refuses a nil pointer in
// the interface, and a processor built without one refuses a pack holding a
// lifecycle action, so only a host with a manager can run predator-cull.
func registerRules(registry *component.Registry, manager *lifecycle.Manager) error {
	if manager == nil {
		return rule.Register(registry)
	}
	return rule.RegisterWith(registry, rule.Extensions{LifecycleManager: manager})
}
