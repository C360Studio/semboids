package componentregistry

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"testing"

	"github.com/c360studio/semboids/internal/api"
	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/service"
	"github.com/c360studio/semengine/types"
)

// spec: migration-qualification / Rules and browser delivery remain live
func TestFactoryBindsControlsAfterServiceConstruction(t *testing.T) {
	controls := &api.Controls{}
	registry := component.NewRegistry()
	if err := RegisterWithControls(registry, controls, nil); err != nil {
		t.Fatal(err)
	}
	svc, err := api.NewWithControls(nil, &service.Dependencies{}, controls)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	svc.(*api.Service).RegisterHTTPHandlers("/boids", mux)
	check := func(want int) {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/boids/graph", nil))
		if rec.Code != want {
			t.Fatalf("GET graph=%d: %s", rec.Code, rec.Body)
		}
	}
	check(http.StatusServiceUnavailable)
	nc, err := natsclient.NewClient("nats://localhost:4222")
	if err != nil {
		t.Fatal(err)
	}
	_, err = registry.CreateComponent("sim", types.ComponentConfig{
		Type: types.ComponentTypeInput, Name: "sim", Enabled: true, Config: json.RawMessage(`{"graph_hz":0}`),
	}, component.Dependencies{NATSClient: nc, Platform: types.PlatformMeta{Org: "c360", Platform: "test"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	check(http.StatusOK)
	for name, registration := range registry.ListFactories() {
		if registration.Ports == nil {
			t.Errorf("%s lost its static ports", name)
		}
	}
}

// spec: migration-qualification / The host owns substrate work it starts on SemEngine
func TestRegisterWithControlsRegistersTheFlowWithoutTheRuleProcessor(t *testing.T) {
	registry := component.NewRegistry()
	if err := RegisterWithControls(registry, nil, nil); err != nil {
		t.Fatal(err)
	}
	var got []string
	for name := range registry.ListFactories() {
		got = append(got, name)
	}
	sort.Strings(got)
	want := []string{"graph-clustering", "graph-index", "graph-ingest", "sim", "websocket"}
	if !slices.Equal(got, want) {
		t.Fatalf("registered factories = %v, want %v", got, want)
	}
}
