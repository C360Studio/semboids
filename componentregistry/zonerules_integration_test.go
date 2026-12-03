//go:build integration

package componentregistry

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/config"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/payloadregistry"
	"github.com/c360studio/semengine/pkg/lifecycle"
	"github.com/c360studio/semengine/processor/rule"
	"github.com/c360studio/semengine/service"
	"github.com/c360studio/semengine/types"
	natspkg "github.com/nats-io/nats.go"

	"github.com/c360studio/semboids/internal/api"
	"github.com/c360studio/semboids/internal/boidgraph"
	"github.com/c360studio/semboids/internal/natstest"
	"github.com/c360studio/semboids/internal/payloads"
)

// mod is one steering modifier as it arrives on boids.steering.
type mod struct {
	Kind   string
	BoidID string
	ZoneID string
}

func (m mod) String() string { return fmt.Sprintf("%s(boid %s, %s)", m.Kind, m.BoidID, m.ZoneID) }

// zoneRig is the shipped rule-processor block of configs/flock.json, built by
// the registry the host builds (RegisterWithControls, with the boid lifecycle
// manager) and loading the shipped rule files, against a test NATS. Zone
// events are published as the sim publishes them; modifiers are collected
// from boids.steering.
type zoneRig struct {
	t   *testing.T
	ctx context.Context
	nc  interface {
		Publish(context.Context, string, []byte) error
	}
	proc *rule.Processor
	mods chan mod
}

func startZoneRig(t *testing.T) *zoneRig {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	nc := natstest.New(t)

	mgr := lifecycle.NewManager(nc, slog.Default())
	if err := mgr.Register(boidgraph.BoidWorkflow()); err != nil {
		t.Fatalf("register boid workflow: %v", err)
	}
	registry := component.NewRegistry()
	if err := RegisterWithControls(registry, nil, mgr); err != nil {
		t.Fatal(err)
	}
	payloadReg := payloadregistry.New()
	if err := payloads.Register(payloadReg); err != nil {
		t.Fatalf("register payloads: %v", err)
	}

	// The shipped block, with the rule files resolved from this package's
	// directory instead of the repository root the binary runs from.
	data, err := os.ReadFile("../configs/flock.json")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.NewLoader().LoadFromBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	block := cfg.Components["rule-processor"]
	var raw map[string]any
	if err := json.Unmarshal(block.Config, &raw); err != nil {
		t.Fatal(err)
	}
	files, _ := raw["rules_files"].([]any)
	if len(files) != 3 {
		t.Fatalf("shipped rules_files = %v, want the three zone-steering files", files)
	}
	for i, f := range files {
		files[i] = "../" + f.(string)
	}
	raw["pack_id"] = "semboids-test"
	block.Config, _ = json.Marshal(raw)

	inst, err := registry.CreateComponent("rule-processor", block, component.Dependencies{
		NATSClient:      nc,
		Logger:          slog.Default(),
		Platform:        types.PlatformMeta{Org: "c360", Platform: "semboids"},
		PayloadRegistry: payloadReg,
	}, nil)
	if err != nil {
		t.Fatalf("build the shipped rule processor: %v", err)
	}
	proc, ok := inst.(*rule.Processor)
	if !ok {
		t.Fatalf("rule-processor built %T, want *rule.Processor", inst)
	}
	lc, _ := component.AsLifecycleComponent(inst)
	if err := lc.Initialize(); err != nil {
		t.Fatalf("initialize: %v", err)
	}

	mods := make(chan mod, 256)
	if _, err := nc.Subscribe(ctx, "boids.steering", func(_ context.Context, msg *natspkg.Msg) {
		var env struct {
			Properties map[string]any `json:"properties"`
		}
		if err := json.Unmarshal(msg.Data, &env); err != nil {
			t.Errorf("decode steering envelope: %v", err)
			return
		}
		mods <- mod{
			Kind:   fmt.Sprint(env.Properties["kind"]),
			BoidID: fmt.Sprint(env.Properties["boid_id"]),
			ZoneID: fmt.Sprint(env.Properties["zone_id"]),
		}
	}); err != nil {
		t.Fatalf("subscribe steering: %v", err)
	}

	if err := lc.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(func() {
		stop, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		_ = lc.Stop(stop)
	})
	return &zoneRig{t: t, ctx: ctx, nc: nc, proc: proc, mods: mods}
}

// event publishes one zone event exactly as the sim's publishTransition does:
// a BaseMessage-wrapped core.json.v1 payload keyed by the boid's entity ID.
func (r *zoneRig) event(boid uint32, zoneID, zoneType, event string) {
	r.t.Helper()
	payload := message.NewGenericJSON(map[string]any{
		"entity_id": boidgraph.BoidEntityID("c360", "semboids", boid),
		"boid_id":   boid,
		"zone_id":   zoneID,
		"zone_type": zoneType,
		"event":     event,
		"tick":      1,
	})
	data, err := json.Marshal(message.NewBaseMessage(payload.Schema(), payload, "semboids-sim"))
	if err != nil {
		r.t.Fatal(err)
	}
	if err := r.nc.Publish(r.ctx, "boids.zone.events", data); err != nil {
		r.t.Fatalf("publish zone event: %v", err)
	}
}

// expect waits for the next modifier and requires it to be want: any other
// modifier arriving first, or none within the bound, fails.
func (r *zoneRig) expect(want mod) {
	r.t.Helper()
	select {
	case got := <-r.mods:
		if got != want {
			r.t.Fatalf("next modifier = %v, want %v", got, want)
		}
	case <-time.After(10 * time.Second):
		r.t.Fatalf("no modifier within 10s, want %v", want)
	}
}

// expectSet waits for len(want) modifiers and requires them to be want in any
// order: the processor evaluates different boids' events on separate lanes, so
// only one boid's modifiers keep their order.
func (r *zoneRig) expectSet(want ...mod) {
	r.t.Helper()
	remaining := make(map[mod]int, len(want))
	for _, m := range want {
		remaining[m]++
	}
	for range want {
		select {
		case got := <-r.mods:
			if remaining[got] == 0 {
				r.t.Fatalf("modifier %v arrived, want only %v", got, want)
			}
			remaining[got]--
		case <-time.After(10 * time.Second):
			r.t.Fatalf("modifiers still missing after 10s, want %v", want)
		}
	}
}

// TestShippedZoneRulesSteerEveryFamily drives the shipped rule files with the
// events the sim publishes. Expected modifiers are literals from the spec: an
// entry yields the family's kind, an exit yields cancel, for the same boid and
// zone, and five crossings of one zone yield five of each (the engine's default
// firing cap would stop at three).
//
// spec: zone-steering / Rules translate transitions into steering modifiers
func TestShippedZoneRulesSteerEveryFamily(t *testing.T) {
	r := startZoneRig(t)

	for i, f := range []struct{ zoneID, zoneType, kind string }{
		{"pred-1", "predator", "flee"},
		{"food-1", "food", "attract"},
		{"wind-1", "wind", "wind"},
	} {
		boid := uint32(10 + i)
		id := fmt.Sprint(boid)
		r.event(boid, f.zoneID, f.zoneType, "entered")
		r.expect(mod{f.kind, id, f.zoneID})
		r.event(boid, f.zoneID, f.zoneType, "exited")
		r.expect(mod{"cancel", id, f.zoneID})
	}

	for crossing := 1; crossing <= 5; crossing++ {
		r.event(100, "pred-1", "predator", "entered")
		r.expect(mod{"flee", "100", "pred-1"})
		r.event(100, "pred-1", "predator", "exited")
		r.expect(mod{"cancel", "100", "pred-1"})
	}
}

// TestZoneRuleToggleThroughTheAPI toggles the predator pair through the boids
// API bound to the running processor. A boid that entered before the toggle
// off and left while it was off still has a matching record, so its entry after
// the toggle on must steer through while_true; a boid entering while the rule
// is off gets nothing. The processor evaluates each boid's events in order on
// that boid's lane and reads the live rule set when an evaluation starts, so a
// food entry on each affected boid, answered before the toggle back on, proves
// that boid's predator events were evaluated with the pair off; a flee or
// cancel they wrongly emitted would arrive in place of, or before, its attract.
//
// spec: zone-steering / Rule toggling changes behavior live
func TestZoneRuleToggleThroughTheAPI(t *testing.T) {
	r := startZoneRig(t)
	controls := &api.Controls{}
	controls.BindRules(r.proc)
	svc, err := api.NewWithControls(nil, &service.Dependencies{}, controls)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	svc.(*api.Service).RegisterHTTPHandlers("/boids", mux)
	toggle := func(enabled bool) {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/boids/rules/flee",
			strings.NewReader(fmt.Sprintf(`{"enabled": %t}`, enabled))))
		if rec.Code != http.StatusOK {
			t.Fatalf("toggle flee %t = %d: %s", enabled, rec.Code, rec.Body)
		}
	}

	r.event(200, "pred-1", "predator", "entered")
	r.expect(mod{"flee", "200", "pred-1"})

	toggle(false)
	r.event(200, "pred-1", "predator", "exited")
	r.event(201, "pred-1", "predator", "entered")
	r.event(200, "food-1", "food", "entered")
	r.event(201, "food-1", "food", "entered")
	r.expectSet(mod{"attract", "200", "food-1"}, mod{"attract", "201", "food-1"})

	toggle(true)
	r.event(200, "pred-1", "predator", "entered")
	r.expect(mod{"flee", "200", "pred-1"})

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/boids/rules", nil))
	var states map[string]bool
	if err := json.Unmarshal(rec.Body.Bytes(), &states); err != nil || !states["flee"] {
		t.Fatalf("GET /boids/rules = %s (%v), want flee enabled", rec.Body, err)
	}
}
