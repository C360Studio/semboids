package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/processor/rule"
	"github.com/c360studio/semengine/service"
)

// fakeRules is a stub rule processor: the Rules/ApplyRules pair, tracking
// what each apply was given.
type fakeRules struct {
	mu        sync.Mutex
	defs      []rule.Definition
	applied   int
	failApply bool
	lastSet   []rule.Definition
	// afterRead, when set, runs after Rules has taken its copy and before it
	// returns, so a test can hold one toggle between its read and its apply.
	afterRead func()
}

func newFakeRules() *fakeRules {
	// The seven shipped rule IDs, spelled out rather than read from kindRules
	// so a renamed or missing ID there fails these tests.
	ids := []string{"predator-flee", "predator-clear", "predator-cull",
		"food-attract", "food-clear", "wind-bias", "wind-clear"}
	defs := make([]rule.Definition, 0, len(ids))
	for _, id := range ids {
		defs = append(defs, rule.Definition{ID: id, Type: "expression", Enabled: true})
	}
	return &fakeRules{defs: defs}
}

// Rules returns a copy of the live set, as *rule.Processor does.
func (f *fakeRules) Rules() []rule.Definition {
	f.mu.Lock()
	defs := append([]rule.Definition(nil), f.defs...)
	hook := f.afterRead
	f.mu.Unlock()
	if hook != nil {
		hook()
	}
	return defs
}

// ApplyRules replaces the live set whole, accepting a stale set as
// *rule.Processor does: it has no compare-and-swap.
func (f *fakeRules) ApplyRules(defs []rule.Definition) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failApply {
		return errors.New("refused: rule \"predator-flee\" apply[0]")
	}
	f.applied++
	f.lastSet = append([]rule.Definition(nil), defs...)
	f.defs = f.lastSet
	return nil
}

// enabledByID indexes a rule set's enabled flags by rule ID.
func enabledByID(defs []rule.Definition) map[string]bool {
	out := make(map[string]bool, len(defs))
	for _, d := range defs {
		out[d.ID] = d.Enabled
	}
	return out
}

// fakeSim is a stub sim exposing ClearModifierKind + the graph/population dials.
type fakeSim struct {
	cleared []string
	hz      float64
	spawned int
	churnHz float64
	// admit, when set, is how many of a requested wave the fake admits.
	admit func(n int) int
}

func (f *fakeSim) InputPorts() []component.Port  { return nil }
func (f *fakeSim) OutputPorts() []component.Port { return nil }
func (f *fakeSim) ConfigSchema() component.ConfigSchema {
	return component.ConfigSchema{}
}
func (f *fakeSim) Health() component.HealthStatus  { return component.HealthStatus{Healthy: true} }
func (f *fakeSim) DataFlow() component.FlowMetrics { return component.FlowMetrics{} }

func (f *fakeSim) ClearModifierKind(kind string) error {
	f.cleared = append(f.cleared, kind)
	return nil
}

func (f *fakeSim) SetGraphHz(hz float64) error {
	if hz < 0 {
		return http.ErrAbortHandler
	}
	f.hz = hz
	return nil
}
func (f *fakeSim) GraphHz() float64                                   { return f.hz }
func (f *fakeSim) GraphCounts() (snapshots, entities, dropped uint64) { return 3, 30, 1 }

func (f *fakeSim) SpawnBoids(n int) int {
	admitted := n
	if f.admit != nil {
		admitted = f.admit(n)
	}
	f.spawned += admitted
	return admitted
}
func (f *fakeSim) ChurnHz() float64 { return f.churnHz }
func (f *fakeSim) SetChurnHz(hz float64) error {
	if hz < 0 {
		return http.ErrAbortHandler
	}
	f.churnHz = hz
	return nil
}

// newTestService wires the API service with explicit application controls.
func newTestService(t *testing.T, withRules, withSim bool) (*Service, *http.ServeMux, *fakeRules, *fakeSim) {
	t.Helper()
	controls := &Controls{}
	rules := newFakeRules()
	sim := &fakeSim{}
	if withRules {
		controls.BindRules(rules)
	}
	if withSim {
		controls.BindSim(sim)
	}
	svc, err := NewWithControls(nil, &service.Dependencies{}, controls)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	s := svc.(*Service)
	mux := http.NewServeMux()
	s.RegisterHTTPHandlers("/boids", mux)
	return s, mux, rules, sim
}

// spec: zone-steering / Rule toggling changes behavior live
func TestGetRulesDerivesFromRuleConfig(t *testing.T) {
	_, mux, fake, _ := newTestService(t, true, true)
	fake.defs[0].Enabled = false // predator-flee

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/boids/rules", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /boids/rules = %d: %s", rec.Code, rec.Body)
	}
	var states map[string]bool
	if err := json.Unmarshal(rec.Body.Bytes(), &states); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if states["flee"] || !states["attract"] || !states["wind"] {
		t.Fatalf("states = %v, want flee=false others=true", states)
	}
}

// spec: zone-steering / Rule toggling changes behavior live
func TestToggleFlipsRulePairAndClears(t *testing.T) {
	_, mux, fake, sim := newTestService(t, true, true)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/boids/rules/flee",
		strings.NewReader(`{"enabled": false}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT toggle = %d: %s", rec.Code, rec.Body)
	}

	if fake.applied != 1 {
		t.Fatalf("apply calls = %d, want 1", fake.applied)
	}
	// Both rules of the pair flipped, the complete set handed back (6 steering
	// rules + the predator-cull lifecycle rule): ApplyRules replaces the set
	// whole, so a missing rule would be removed.
	if len(fake.lastSet) != 7 {
		t.Fatalf("apply carried %d rules, want the complete set of 7", len(fake.lastSet))
	}
	want := map[string]bool{
		"predator-flee": false, "predator-clear": false, "predator-cull": true,
		"food-attract": true, "food-clear": true, "wind-bias": true, "wind-clear": true,
	}
	if got := enabledByID(fake.lastSet); !reflect.DeepEqual(got, want) {
		t.Fatalf("applied enabled flags = %v, want %v", got, want)
	}
	// Active modifiers cleared on disable.
	if len(sim.cleared) != 1 || sim.cleared[0] != "flee" {
		t.Fatalf("cleared = %v, want [flee]", sim.cleared)
	}

	// Re-enable: no clear call.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/boids/rules/flee",
		strings.NewReader(`{"enabled": true}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("re-enable = %d: %s", rec.Code, rec.Body)
	}
	if len(sim.cleared) != 1 {
		t.Fatalf("cleared on enable: %v", sim.cleared)
	}
}

func TestToggleRejections(t *testing.T) {
	_, mux, _, _ := newTestService(t, true, true)
	tests := []struct {
		name   string
		method string
		path   string
		body   string
		want   int
	}{
		{"unknown kind", http.MethodPut, "/boids/rules/teleport", `{"enabled": false}`, http.StatusNotFound},
		{"bad body", http.MethodPut, "/boids/rules/flee", `{}`, http.StatusBadRequest},
		{"wrong method on toggle", http.MethodGet, "/boids/rules/flee", "", http.StatusMethodNotAllowed},
		{"wrong method on list", http.MethodPut, "/boids/rules", `{}`, http.StatusMethodNotAllowed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body)))
			if rec.Code != tt.want {
				t.Fatalf("%s %s = %d, want %d", tt.method, tt.path, rec.Code, tt.want)
			}
		})
	}
}

// TestUnavailableWithoutRuleProcessor: a flow that disables the rule processor
// binds no rule control, and both rule requests answer 503 (design D4).
//
// TestConcurrentTogglesOfTwoKindsBothLand: two chips switched off at once must
// both stay off. The rule processor replaces its set whole and accepts a stale
// one, so a toggle that read the set before another applied would put the
// other kind back on (review round 1). The first toggle is held between its
// read and its apply until the second has read too or 200ms pass; the bound
// only limits how long a serialized handler is given to show it does not read,
// so a correct handler passes whatever the scheduling.
//
// spec: zone-steering / Rule toggling changes behavior live
func TestConcurrentTogglesOfTwoKindsBothLand(t *testing.T) {
	_, mux, fake, sim := newTestService(t, true, true)
	var reads atomic.Int32
	read := make(chan struct{}, 2)
	release := make(chan struct{})
	fake.afterRead = func() {
		n := reads.Add(1)
		read <- struct{}{}
		if n == 1 {
			<-release
		}
	}

	codes := make([]int, 2)
	var wg sync.WaitGroup
	toggle := func(i int, kind string) {
		defer wg.Done()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/boids/rules/"+kind,
			strings.NewReader(`{"enabled": false}`)))
		codes[i] = rec.Code
	}
	wg.Add(2)
	go toggle(0, "wind")
	<-read // the wind toggle holds its copy of the set
	go toggle(1, "flee")
	select {
	case <-read: // an unserialized flee toggle read the same, stale set
	case <-time.After(200 * time.Millisecond):
	}
	close(release)
	wg.Wait()
	fake.afterRead = nil

	if codes[0] != http.StatusOK || codes[1] != http.StatusOK {
		t.Fatalf("toggle responses = %v, want both 200", codes)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/boids/rules", nil))
	var states map[string]bool
	if err := json.Unmarshal(rec.Body.Bytes(), &states); err != nil {
		t.Fatalf("decode: %v", err)
	}
	want := map[string]bool{"flee": false, "attract": true, "wind": false, "cull": true}
	if !reflect.DeepEqual(states, want) {
		t.Fatalf("final rule states = %v, want %v", states, want)
	}
	cleared := append([]string(nil), sim.cleared...)
	sort.Strings(cleared)
	if !reflect.DeepEqual(cleared, []string{"flee", "wind"}) {
		t.Fatalf("cleared = %v, want [flee wind]", cleared)
	}
}

// TestToggleRefusals: a kind whose rules are not in the live set is 404 and
// changes nothing; a set the processor refuses is 400 and clears no modifiers.
//
// spec: zone-steering / Rule toggling changes behavior live
func TestToggleRefusals(t *testing.T) {
	t.Run("rules not loaded", func(t *testing.T) {
		_, mux, fake, _ := newTestService(t, true, true)
		fake.defs = fake.defs[:5] // no wind-bias, no wind-clear
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/boids/rules/wind",
			strings.NewReader(`{"enabled": false}`)))
		if rec.Code != http.StatusNotFound || fake.applied != 0 {
			t.Fatalf("toggle of unloaded kind = %d with %d applies, want 404 and none", rec.Code, fake.applied)
		}
	})
	t.Run("apply refused", func(t *testing.T) {
		_, mux, fake, sim := newTestService(t, true, true)
		fake.failApply = true
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/boids/rules/flee",
			strings.NewReader(`{"enabled": false}`)))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("refused apply = %d, want 400", rec.Code)
		}
		if len(sim.cleared) != 0 {
			t.Fatalf("cleared %v after a refused apply, want none", sim.cleared)
		}
		if !enabledByID(fake.Rules())["predator-flee"] {
			t.Fatal("a refused apply changed the live set")
		}
	})
}

// spec: zone-steering / Rule toggling changes behavior live
func TestUnavailableWithoutRuleProcessor(t *testing.T) {
	_, mux, _, _ := newTestService(t, false, false)
	for _, req := range []*http.Request{
		httptest.NewRequest(http.MethodGet, "/boids/rules", nil),
		httptest.NewRequest(http.MethodPut, "/boids/rules/flee", strings.NewReader(`{"enabled": false}`)),
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s %s without rule processor = %d, want 503", req.Method, req.URL.Path, rec.Code)
		}
		if got, want := strings.TrimSpace(rec.Body.String()), "zone rules are unavailable on this substrate"; got != want {
			t.Fatalf("%s %s body = %q, want %q", req.Method, req.URL.Path, got, want)
		}
	}
}

func TestGraphDialRoundTrip(t *testing.T) {
	_, mux, _, sim := newTestService(t, true, true)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/boids/graph/hz",
		strings.NewReader(`{"hz": 10}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT graph/hz = %d: %s", rec.Code, rec.Body)
	}
	if sim.hz != 10 {
		t.Fatalf("dial = %v, want 10", sim.hz)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/boids/graph", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET graph = %d: %s", rec.Code, rec.Body)
	}
	var state struct {
		Hz        float64 `json:"hz"`
		Snapshots uint64  `json:"snapshots"`
		Dropped   uint64  `json:"dropped"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &state); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if state.Hz != 10 || state.Snapshots != 3 || state.Dropped != 1 {
		t.Fatalf("graph state = %+v", state)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/boids/graph/hz",
		strings.NewReader(`{}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing hz = %d, want 400", rec.Code)
	}
}

func TestToggleWorksWithoutSim(t *testing.T) {
	_, mux, _, _ := newTestService(t, true, false)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/boids/rules/wind",
		strings.NewReader(`{"enabled": false}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("toggle without sim = %d: %s", rec.Code, rec.Body)
	}
}

// spec: zone-steering / Rule toggling changes behavior live
func TestCullToggleSkipsModifierClear(t *testing.T) {
	_, mux, fake, sim := newTestService(t, true, true)
	fake.defs[2].Enabled = false // predator-cull starts off

	// Enable cull: the predator-cull rule flips on.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/boids/rules/cull",
		strings.NewReader(`{"enabled": true}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("enable cull = %d: %s", rec.Code, rec.Body)
	}
	if got := enabledByID(fake.lastSet); len(fake.lastSet) != 7 || !got["predator-cull"] {
		t.Fatalf("cull toggle applied %v, want all 7 rules with predator-cull enabled", got)
	}

	// Disable cull: cull has no TTL'd modifier, so the clearer must be skipped.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/boids/rules/cull",
		strings.NewReader(`{"enabled": false}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("disable cull = %d: %s", rec.Code, rec.Body)
	}
	for _, k := range sim.cleared {
		if k == cullKind {
			t.Fatal("ClearModifierKind called for cull — should be skipped")
		}
	}
}

func TestPopulationEndpoints(t *testing.T) {
	_, mux, _, sim := newTestService(t, true, true)

	// Spawn wave.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/boids/population/spawn",
		strings.NewReader(`{"n": 25}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("spawn = %d: %s", rec.Code, rec.Body)
	}
	if sim.spawned != 25 {
		t.Fatalf("spawned = %d, want 25", sim.spawned)
	}

	// Churn dial.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/boids/population/churn-hz",
		strings.NewReader(`{"hz": 4}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("churn = %d: %s", rec.Code, rec.Body)
	}
	if sim.churnHz != 4 {
		t.Fatalf("churnHz = %v, want 4", sim.churnHz)
	}

	// Rejections.
	for _, tc := range []struct {
		method, path, body string
		want               int
	}{
		{http.MethodPost, "/boids/population/spawn", `{"n": 0}`, http.StatusBadRequest},
		{http.MethodPost, "/boids/population/spawn", `{}`, http.StatusBadRequest},
		{http.MethodGet, "/boids/population/spawn", ``, http.StatusMethodNotAllowed},
		{http.MethodPut, "/boids/population/churn-hz", `{"hz": -1}`, http.StatusBadRequest},
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
		if rec.Code != tc.want {
			t.Fatalf("%s %s [%s] = %d, want %d", tc.method, tc.path, tc.body, rec.Code, tc.want)
		}
	}
}

// spec: population-control / Spawn waves add boids on demand
func TestSpawnResponseReportsRequestedAdmittedRefused(t *testing.T) {
	for _, tc := range []struct {
		name  string
		admit func(int) int
		want  map[string]float64
	}{
		{"full wave", nil, map[string]float64{"requested": 50, "admitted": 50, "refused": 0}},
		{"990 live under 1000", func(int) int { return 10 }, map[string]float64{"requested": 50, "admitted": 10, "refused": 40}},
		{"at the ceiling", func(int) int { return 0 }, map[string]float64{"requested": 50, "admitted": 0, "refused": 50}},
	} {
		_, mux, _, sim := newTestService(t, false, true)
		sim.admit = tc.admit
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/boids/population/spawn",
			strings.NewReader(`{"n": 50}`)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d, want 200 (a refused wave is a normal answer): %s", tc.name, rec.Code, rec.Body)
		}
		var got map[string]float64
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("%s: decode %q: %v", tc.name, rec.Body, err)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s: body %v, want %v", tc.name, got, tc.want)
		}
	}
}
