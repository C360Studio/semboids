//go:build integration

package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/c360studio/semboids/internal/natstest"
)

// TestBuiltBinaryExitsThreeOnInvalidWindow runs the built sweep binary — the
// invocation `task sweep` uses — against a real broker and fake API/metrics
// endpoints. No frames arrive and the tick counter stays at 0, so the window
// is invalid and the process must exit 3, not 1 (review round 1, finding 3).
// A nonpositive target must fail with 1 before the dial is touched (finding 1).
//
// spec: ingest-telemetry / Campaign sweeps are reproducible
func TestBuiltBinaryExitsThreeOnInvalidWindow(t *testing.T) {
	nc := natstest.New(t)

	var dialPuts atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut && r.URL.Path == "/boids/graph/hz" {
			dialPuts.Add(1)
			_, _ = fmt.Fprint(w, `{"hz":1}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer api.Close()
	metrics := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, "boids_physics_ticks_total 0\nboids_physics_missed_ticks_total 0\n")
	}))
	defer metrics.Close()

	bin := filepath.Join(t.TempDir(), "sweep")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build sweep: %v\n%s", err, out)
	}
	runSweep := func(tickHz string) (int, string) {
		cmd := exec.Command(bin, "-hz", "1", "-window", "1s", "-warmup", "0s", "-tick-hz", tickHz,
			"-api", api.URL+"/boids", "-metrics", metrics.URL, "-nats", nc.URLs())
		out, err := cmd.CombinedOutput()
		var exitErr *exec.ExitError
		switch {
		case err == nil:
			return 0, string(out)
		case errors.As(err, &exitErr):
			return exitErr.ExitCode(), string(out)
		default:
			t.Fatalf("run sweep: %v\n%s", err, out)
			return -1, ""
		}
	}

	code, out := runSweep("30")
	if code != 3 || !strings.Contains(out, "INVALID window") {
		t.Fatalf("starved window: exit %d, want 3 with an INVALID summary\n%s", code, out)
	}
	if dialPuts.Load() != 1 {
		t.Fatalf("dial PUTs = %d, want 1", dialPuts.Load())
	}

	code, out = runSweep("0")
	if code != 1 || !strings.Contains(out, "-tick-hz must be > 0") {
		t.Fatalf("tick-hz 0: exit %d, want 1 with a tick-hz error\n%s", code, out)
	}
	if dialPuts.Load() != 1 {
		t.Fatalf("tick-hz 0 touched the dial: PUTs = %d, want still 1", dialPuts.Load())
	}
}
