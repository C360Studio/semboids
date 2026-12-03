package componentregistry

import (
	"os"
	"testing"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/composition"
	"github.com/c360studio/semengine/config"
	"github.com/c360studio/semengine/processor/rule"
)

// TestShippedFlowConfigPassesTheStrictDecoders judges the shipped flow file
// the way boot admission does, offline: composition.Validate runs each enabled
// component's factory declarer (its strict decode) and then the composition
// analysis, so a removed or unknown key, a graph mutation port naming another
// interface, or a required port nothing feeds fails here before anyone boots
// the binary. Disabled components are declared too, on a registry that also
// knows the rule processor, so the block #29 re-enables stays valid meanwhile.
//
// spec: zone-steering / Zone steering is suspended until the rule processor returns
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

	withRules := component.NewRegistry()
	if err := RegisterAll(withRules); err != nil {
		t.Fatal(err)
	}
	if err := rule.Register(withRules); err != nil {
		t.Fatal(err)
	}
	for name, c := range cfg.Components {
		if c.Enabled {
			continue
		}
		c.Enabled = true // declare it as #29 will run it
		if _, err := withRules.Declare(name, c); err != nil {
			t.Errorf("disabled component %q refused: %v", name, err)
		}
	}

	// #19: flock communities no longer come from graph-clustering.
	if _, ok := cfg.Components["graph-clustering"]; ok {
		t.Error("graph-clustering is still composed")
	}
	// D1: the rule processor stays in the file, switched off, until #29 registers it.
	rp, ok := cfg.Components["rule-processor"]
	if !ok || rp.Enabled {
		t.Errorf("rule-processor present=%v enabled=%v, want present and disabled", ok, rp.Enabled)
	}
}
