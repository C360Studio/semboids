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

	"github.com/c360studio/semboids/internal/api"
	"github.com/c360studio/semboids/internal/sim"
)

// RegisterAll registers all components semboids uses with the given registry,
// with no lifecycle manager and no live controls.
func RegisterAll(registry *component.Registry) error {
	return RegisterWithControls(registry, nil, nil)
}

// RegisterWithControls registers each upstream component directly and the sim
// with a factory that receives the host's lifecycle manager and, when controls
// is non-nil, binds the sim's live controls at construction.
//
// The rule processor is left out, so zone steering is off and rule toggles answer
// "not available" (design D4).
// shortcut: no rule processor on the port branch, register it with rule.RegisterWith and the lifecycle manager in #29
func RegisterWithControls(registry *component.Registry, controls *api.Controls, manager *lifecycle.Manager) error {
	upstream := []func(*component.Registry) error{
		wsoutput.Register,        // frames → browser
		graphingest.Register,     // zone + boid entities → ENTITY_STATES
		graphindex.Register,      // relationship indexes
		graphclustering.Register, // flock communities (COMMUNITY_INDEX); removed by #27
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
