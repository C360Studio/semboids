package sim

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/c360studio/semengine/component"

	"github.com/c360studio/semboids/internal/boidgraph"
)

// declaredSubjects resolves output port definitions and returns the ENTITY
// stream subjects and the request subjects they declare.
func declaredSubjects(t *testing.T, ports *component.PortConfig) (stream, requests []string) {
	t.Helper()
	_, outputs, err := resolveSimPorts(ports)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range outputs {
		switch cfg := p.Config.(type) {
		case component.JetStreamPort:
			if cfg.StreamName == "ENTITY" {
				stream = append(stream, cfg.Subjects...)
			}
		case component.NATSRequestPort:
			requests = append(requests, cfg.Subject)
		}
	}
	return stream, requests
}

// Correct (review round 1, non-blocking): the default and the shipped sim
// ports declare every subject the cull fence uses at runtime — the snapshot
// and fence-marker subjects on the ENTITY stream and graph-ingest's
// appliedSequence request. Wrong: a runtime subject missing from discovery.
//
// spec: boid-lifecycle / Reclamation waits until no queued snapshot can recreate the boid
func TestDeclaredPortsCoverFenceSubjects(t *testing.T) {
	raw, err := os.ReadFile("../../configs/flock.json")
	if err != nil {
		t.Fatal(err)
	}
	var shipped struct {
		Components map[string]struct {
			Config struct {
				Ports *component.PortConfig `json:"ports"`
			} `json:"config"`
		} `json:"components"`
	}
	if err := json.Unmarshal(raw, &shipped); err != nil {
		t.Fatal(err)
	}
	if shipped.Components["sim"].Config.Ports == nil {
		t.Fatal("configs/flock.json declares no sim ports; the check would read the defaults")
	}
	for name, ports := range map[string]*component.PortConfig{
		"default":            DefaultConfig().Ports,
		"configs/flock.json": shipped.Components["sim"].Config.Ports,
	} {
		stream, requests := declaredSubjects(t, ports)
		for _, want := range []string{boidgraph.IngestSubject, boidgraph.FenceSubject} {
			if !slices.Contains(stream, want) {
				t.Errorf("%s: ENTITY stream subjects %v lack %s", name, stream, want)
			}
		}
		if !slices.Contains(requests, appliedSequenceSubject) {
			t.Errorf("%s: request subjects %v lack %s", name, requests, appliedSequenceSubject)
		}
	}
}
