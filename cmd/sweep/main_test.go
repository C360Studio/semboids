package main

import (
	"fmt"
	"testing"
	"time"
)

// window builds start/end scrapes 90 s apart carrying the sim's tick counters
// (each side omitted when its tick value is < 0).
func window(startTicks, endTicks, missed float64) (snapshot, snapshot) {
	t0 := time.Unix(1000, 0)
	start := snapshot{at: t0}
	end := snapshot{at: t0.Add(90 * time.Second)}
	if startTicks >= 0 {
		start.samples = []sample{{name: ticksMetric, value: startTicks}, {name: missedTicksMetric, value: 0}}
	}
	if endTicks >= 0 {
		end.samples = []sample{{name: ticksMetric, value: endTicks}, {name: missedTicksMetric, value: missed}}
	}
	return start, end
}

// Oracle: at -tick-hz 30 over 90 s the 95% bar is 28.5 Hz, i.e. 2565 frames
// or ticks. 2700 is full speed; 2400 (26.67 Hz) is starved.
//
// spec: ingest-telemetry / Campaign sweeps are reproducible
func TestSummarizeRequiresSimTicksAndEgressFrames(t *testing.T) {
	cfg := config{tickHz: 30, window: 90 * time.Second}
	for _, tc := range []struct {
		name        string
		start, end  float64 // tick counter; -1 = absent
		missed      float64
		frames      int64
		wantValid   bool
		wantSimHz   float64
		wantMissed  float64
		wantPresent bool
	}{
		{"full speed", 100, 2800, 0, 2700, true, 30, 0, true},
		{"sim starved, egress fine", 100, 2500, 300, 2700, false, 400.0 / 15, 300, true},
		{"egress starved, sim fine", 100, 2800, 0, 2400, false, 30, 0, true},
		{"exactly 95% on both", 0, 2565, 0, 2565, true, 28.5, 0, true},
		{"tick counter absent", -1, -1, 0, 2700, false, 0, 0, false},
		// Present only at the end (sim restarted inside the window): the delta
		// reads 2700 / 90 = 30 Hz, but the start is unknown, so not a pass.
		{"tick counter absent at window start", -1, 2700, 0, 2700, false, 30, 0, false},
	} {
		start, end := window(tc.start, tc.end, tc.missed)
		s := summarize(cfg, start, end, tc.frames)
		if s.ValidWindow != tc.wantValid || s.TickCounterPresent != tc.wantPresent ||
			fmt.Sprintf("%.6f", s.SimTickHz) != fmt.Sprintf("%.6f", tc.wantSimHz) || s.MissedTicks != tc.wantMissed {
			t.Errorf("%s: valid=%v present=%v sim=%v missed=%v, want %v %v %v %v", tc.name,
				s.ValidWindow, s.TickCounterPresent, s.SimTickHz, s.MissedTicks,
				tc.wantValid, tc.wantPresent, tc.wantSimHz, tc.wantMissed)
		}
		if !tc.wantValid && s.Classification[:7] != "invalid" {
			t.Errorf("%s: classification %q, want invalid", tc.name, s.Classification)
		}
	}
}

// spec: ingest-telemetry / Campaign sweeps are reproducible
func TestExitCodeStopsCallerOnInvalidWindow(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want int
	}{
		{nil, 0},
		{errInvalidWindow, 3},
		{fmt.Errorf("window: %w", errInvalidWindow), 3},
		{fmt.Errorf("scrape (window start): connection refused"), 1},
	} {
		if got := exitCode(tc.err); got != tc.want {
			t.Errorf("exitCode(%v) = %d, want %d", tc.err, got, tc.want)
		}
	}
}

// A nonpositive target has no 95% bar, so no window can be valid under it —
// not even one with empty scrapes and zero frames (review round 1, finding 1).
//
// spec: ingest-telemetry / Campaign sweeps are reproducible
func TestNonpositiveTargetIsNeverValid(t *testing.T) {
	for _, hz := range []float64{0, -30} {
		cfg := config{tickHz: hz, window: 90 * time.Second}
		if err := cfg.validate(); err == nil {
			t.Errorf("tick-hz %v: validate accepted it", hz)
		}
		empty, emptyEnd := window(-1, -1, 0)
		if s := summarize(cfg, empty, emptyEnd, 0); s.ValidWindow {
			t.Errorf("tick-hz %v, absent counters and no frames: valid=true", hz)
		}
		start, end := window(100, 2800, 0)
		if s := summarize(cfg, start, end, 2700); s.ValidWindow {
			t.Errorf("tick-hz %v, full-speed evidence: valid=true", hz)
		}
	}
	if err := (config{tickHz: 30}).validate(); err != nil {
		t.Errorf("tick-hz 30: validate = %v, want nil", err)
	}
}
