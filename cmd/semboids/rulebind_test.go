package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/c360studio/semboids/internal/api"
	"github.com/c360studio/semengine/processor/rule"
	"github.com/c360studio/semengine/service"
)

// stubRules is a rule control holding one enabled predator-flee rule.
type stubRules struct{}

func (stubRules) Rules() []rule.Definition {
	return []rule.Definition{{ID: "predator-flee", Type: "expression", Enabled: true}}
}
func (stubRules) ApplyRules([]rule.Definition) error { return nil }

// TestBindRuleControl: the sole composed processor drives the API; none leaves
// rule requests at 503; two or more fail boot (port-zone-steering-rules D1).
// The oracle is what GET /boids/rules answers, not the binding's internals.
//
// spec: zone-steering / Rule toggling changes behavior live
func TestBindRuleControl(t *testing.T) {
	tests := []struct {
		name       string
		processors []stubRules
		wantErr    bool
		wantStatus int
	}{
		{"none", nil, false, http.StatusServiceUnavailable},
		{"one", []stubRules{{}}, false, http.StatusOK},
		{"two", []stubRules{{}, {}}, true, http.StatusServiceUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			controls := &api.Controls{}
			err := bindRuleControl(controls, tt.processors)
			if (err != nil) != tt.wantErr {
				t.Fatalf("bindRuleControl error = %v, want error %v", err, tt.wantErr)
			}
			svc, err := api.NewWithControls(nil, &service.Dependencies{}, controls)
			if err != nil {
				t.Fatal(err)
			}
			mux := http.NewServeMux()
			svc.(*api.Service).RegisterHTTPHandlers("/boids", mux)
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/boids/rules", nil))
			if rec.Code != tt.wantStatus {
				t.Fatalf("GET /boids/rules = %d, want %d", rec.Code, tt.wantStatus)
			}
		})
	}
}
