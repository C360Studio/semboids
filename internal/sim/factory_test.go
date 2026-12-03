package sim

import (
	"encoding/json"
	"testing"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/pkg/lifecycle"
)

// spec: migration-qualification / The host owns substrate work it starts on SemEngine
func TestFactoryGivesTheSimTheHostsManager(t *testing.T) {
	build := func(t *testing.T, factory component.Factory) *Component {
		t.Helper()
		d, err := factory(json.RawMessage(`{"graph_hz":0}`), component.Dependencies{})
		if err != nil {
			t.Fatal(err)
		}
		return d.(*Component)
	}

	t.Run("the host's manager is the spawner", func(t *testing.T) {
		spawner := &fakeSpawner{}
		if got := build(t, newFactory(spawner)).spawner; got != boidSpawner(spawner) {
			t.Fatalf("spawner = %v, want the host's", got)
		}
	})
	t.Run("no manager leaves spawning off", func(t *testing.T) {
		// A nil *Manager stored in the interface would compare non-nil and turn
		// spawn and cull on with nothing behind them.
		if got := build(t, NewFactory((*lifecycle.Manager)(nil))).spawner; got != nil {
			t.Fatalf("spawner = %#v, want nil", got)
		}
	})
}

// spec: migration-qualification / The host owns substrate work it starts on SemEngine
func TestNewComponentRefusalReturnsANilComponent(t *testing.T) {
	d, err := NewComponent(json.RawMessage(`{`), component.Dependencies{})
	if err == nil {
		t.Fatal("malformed config accepted")
	}
	if d != nil {
		t.Fatalf("component = %#v, want a nil interface beside the error", d)
	}
}
