package componentregistry

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/composition"
	"github.com/c360studio/semengine/config"
)

// TestShippedFlowConfigPassesTheStrictDecoders judges the shipped flow file
// the way boot admission does, offline: composition.Validate runs each enabled
// component's factory declarer (its strict decode) and then the composition
// analysis, so a removed or unknown key, a graph mutation port naming another
// interface, or a required port nothing feeds fails here before anyone boots
// the binary. The rule processor is enabled and the sim's steering input is
// required again, so a flow that loses the publisher of boids.steering fails
// the orphaned-port check (port-zone-steering-rules D4).
//
// spec: zone-steering / Rules translate transitions into steering modifiers
// spec: flock-egress / At-most-once browser broadcast
func TestShippedFlowConfigPassesTheStrictDecoders(t *testing.T) {
	data, err := os.ReadFile("../configs/flock.json")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.NewLoader().LoadFromBytes(data)
	if err != nil {
		t.Fatalf("load configs/flock.json: %v", err)
	}

	built := component.NewRegistry() // the factories the binary registers
	if err := RegisterAll(built); err != nil {
		t.Fatal(err)
	}
	result, err := composition.Validate(built, cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range result.Errors {
		t.Errorf("boot would refuse: %s on %s/%s: %s", f.Type, f.Component, f.Port, f.Message)
	}

	for name, c := range cfg.Components {
		if !c.Enabled {
			t.Errorf("component %q is shipped disabled", name)
		}
	}

	// #19: flock communities no longer come from graph-clustering.
	if _, ok := cfg.Components["graph-clustering"]; ok {
		t.Error("graph-clustering is still composed")
	}
	// #29: the rule processor runs and the sim requires its steering input.
	if rp, ok := cfg.Components["rule-processor"]; !ok || !rp.Enabled {
		t.Errorf("rule-processor present=%v enabled=%v, want present and enabled", ok, rp.Enabled)
	}
	var simCfg struct {
		Ports struct {
			Inputs []struct {
				Name     string `json:"name"`
				Required bool   `json:"required"`
			} `json:"inputs"`
		} `json:"ports"`
	}
	if err := json.Unmarshal(cfg.Components["sim"].Config, &simCfg); err != nil {
		t.Fatalf("decode sim config: %v", err)
	}
	steering := false
	for _, in := range simCfg.Ports.Inputs {
		if in.Name == "steering" {
			steering = in.Required
		}
	}
	if !steering {
		t.Error("sim steering input is not required")
	}
}
