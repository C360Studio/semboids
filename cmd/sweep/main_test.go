package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// substrateAtZero holds every substrate family the sweep reads, each at zero,
// so a window's validity turns on the tick counters alone.
func substrateAtZero() []sample {
	return []sample{
		{name: "semengine_datamanager_entities_updated_total"},
		{name: "semengine_jetstream_consumer_pending_messages", labels: map[string]string{"stream": "ENTITY", "consumer": "graph-ingest-entity-wildcard"}},
		{name: "semengine_graph_index_events_processed_total"},
		{name: "semengine_graph_index_kv_operations_total", labels: map[string]string{"operation": "put", "kv_bucket": "incoming"}},
		{name: "semengine_graph_ingest_mutation_rejections_total"},
		{name: "semengine_graph_ingest_predicate_contract_rejections_total"},
		{name: "semengine_graph_ingest_entity_state_contract_rejections_total"},
	}
}

// window builds start/end scrapes 90 s apart carrying the sim's tick counters
// (each side omitted when its tick value is < 0) and every substrate family.
func window(startTicks, endTicks, missed float64) (snapshot, snapshot) {
	t0 := time.Unix(1000, 0)
	start := snapshot{at: t0, samples: substrateAtZero()}
	end := snapshot{at: t0.Add(90 * time.Second), samples: substrateAtZero()}
	if startTicks >= 0 {
		start.samples = append(start.samples, sample{name: ticksMetric, value: startTicks}, sample{name: missedTicksMetric, value: 0})
	}
	if endTicks >= 0 {
		end.samples = append(end.samples, sample{name: ticksMetric, value: endTicks}, sample{name: missedTicksMetric, value: missed})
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

// parseScrape parses a literal exposition through the sweep's own parser.
func parseScrape(t *testing.T, at time.Time, text string) snapshot {
	t.Helper()
	samples, err := parseExposition(strings.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	return snapshot{at: at, samples: samples}
}

// Oracle: SemEngine alpha.11 family names, copied from their declarations
// (docs/migration/semengine-port/README.md § Metric consumers, name map), each
// with a positive sample so a wrong name reads 0 and fails. Over a 10 s window:
// ingest 1000 → 1500 = 50/s; ENTITY pending 40 → 70 (the other stream's 999 is
// excluded); index events 200 → 500 = 30/s; puts 100+60 → 400+260 = 50/s, of
// which incoming 60 → 260 = 20/s; amplification 50/30; rejections Δ 2, 3, 4.
//
// spec: ingest-telemetry / Campaign sweeps are reproducible
// spec: ingest-telemetry / Canonical-contract rejects are visible
func TestSummarizeReadsSemEngineFamilies(t *testing.T) {
	scrape := func(ticks, ingest, pending, events, putsOther, putsIncoming, mut, pred, ent float64) string {
		return fmt.Sprintf(`# TYPE semengine_datamanager_entities_updated_total counter
semengine_datamanager_entities_updated_total %v
semengine_jetstream_consumer_pending_messages{stream="ENTITY",consumer="graph-ingest-entity-wildcard"} %v
semengine_jetstream_consumer_pending_messages{stream="OTHER",consumer="x"} 999
semengine_graph_index_events_processed_total %v
semengine_graph_index_kv_operations_total{operation="put",kv_bucket="predicate"} %v
semengine_graph_index_kv_operations_total{operation="put",kv_bucket="incoming"} %v
semengine_graph_index_kv_operations_total{operation="get",kv_bucket="incoming"} 7777
semengine_graph_ingest_mutation_rejections_total{reason="x"} %v
semengine_graph_ingest_predicate_contract_rejections_total{reason="arity"} %v
semengine_graph_ingest_entity_state_contract_rejections_total{reason="arity"} %v
boids_physics_ticks_total %v
boids_physics_missed_ticks_total 0
`, ingest, pending, events, putsOther, putsIncoming, mut, pred, ent, ticks)
	}
	t0 := time.Unix(1000, 0)
	start := parseScrape(t, t0, scrape(0, 1000, 40, 200, 100, 60, 1, 1, 1))
	end := parseScrape(t, t0.Add(10*time.Second), scrape(300, 1500, 70, 500, 400, 260, 3, 4, 5))
	s := summarize(config{tickHz: 30, window: 10 * time.Second}, start, end, 300)
	for _, c := range []struct {
		name      string
		got, want float64
	}{
		{"ingested/s", s.IngestedPerS, 50},
		{"pending start", s.PendingStart, 40},
		{"pending end", s.PendingEnd, 70},
		{"index events/s", s.IndexEventsPerS, 30},
		{"index puts/s", s.IndexPutsPerS, 50},
		{"incoming puts/s", s.IncomingPutsPerS, 20},
		{"write amp", s.IndexWriteAmp, 50.0 / 30},
		{"mutation rejections", s.RejectionsDlt, 2},
		{"predicate rejections", s.PredicateRejectDlt, 3},
		{"entity-state rejections", s.EntityStateRejectDlt, 4},
	} {
		if fmt.Sprintf("%.9f", c.got) != fmt.Sprintf("%.9f", c.want) {
			t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
		}
	}
	if len(s.MissingFamilies) != 0 || !s.ValidWindow {
		t.Errorf("missing=%v valid=%v, want none and valid", s.MissingFamilies, s.ValidWindow)
	}
}

// Oracle: the seven families the sweep reads, in its listed order. A needed
// family absent at either scrape invalidates the window; an absent rejection
// family is listed but leaves a full-speed window valid.
//
// spec: ingest-telemetry / Campaign sweeps are reproducible
// spec: ingest-telemetry / Canonical-contract rejects are visible
func TestSummarizeListsMissingFamilies(t *testing.T) {
	cfg := config{tickHz: 30, window: 90 * time.Second}
	drop := func(ss []sample, name string) []sample {
		var out []sample
		for _, x := range ss {
			if x.name != name {
				out = append(out, x)
			}
		}
		return out
	}
	t0 := time.Unix(1000, 0)
	ticks := func(v float64) []sample { return []sample{{name: ticksMetric, value: v}, {name: missedTicksMetric}} }
	empty := summarize(cfg, snapshot{at: t0, samples: ticks(100)}, snapshot{at: t0.Add(90 * time.Second), samples: ticks(2800)}, 2700)
	want := []string{
		"semengine_datamanager_entities_updated_total",
		`semengine_jetstream_consumer_pending_messages{consumer="graph-ingest-entity-wildcard",stream="ENTITY"}`,
		"semengine_graph_index_events_processed_total",
		"semengine_graph_index_kv_operations_total",
		"semengine_graph_ingest_mutation_rejections_total",
		"semengine_graph_ingest_predicate_contract_rejections_total",
		"semengine_graph_ingest_entity_state_contract_rejections_total",
	}
	if fmt.Sprint(empty.MissingFamilies) != fmt.Sprint(want) || empty.ValidWindow || empty.Classification[:7] != "invalid" {
		t.Errorf("no substrate families: missing=%v valid=%v class=%q", empty.MissingFamilies, empty.ValidWindow, empty.Classification)
	}
	for i, name := range want {
		start, end := window(100, 2800, 0)
		end.samples = drop(end.samples, strings.SplitN(name, "{", 2)[0])
		s := summarize(cfg, start, end, 2700)
		wantValid := i >= 4 // rejection families do not invalidate
		if fmt.Sprint(s.MissingFamilies) != fmt.Sprint([]string{name}) || s.ValidWindow != wantValid {
			t.Errorf("%s absent at end: missing=%v valid=%v, want [%s] valid=%v", name, s.MissingFamilies, s.ValidWindow, name, wantValid)
		}
	}
	start, end := window(100, 2800, 0)
	start.samples = drop(start.samples, want[0])
	if s := summarize(cfg, start, end, 2700); s.ValidWindow || len(s.MissingFamilies) != 1 {
		t.Errorf("ingest family absent at start: missing=%v valid=%v, want listed and invalid", s.MissingFamilies, s.ValidWindow)
	}
}

// Oracle: graph-ingest's backlog is the one series labelled
// stream="ENTITY",consumer="graph-ingest-entity-wildcard". Another stream's
// series must not satisfy its presence, and another ENTITY consumer's 900
// pending must not be attributed to it: start 0 and end 0 here, literal.
//
// spec: ingest-telemetry / Campaign sweeps are reproducible
func TestSummarizeReadsOnlyGraphIngestBacklog(t *testing.T) {
	cfg := config{tickHz: 30, window: 90 * time.Second}
	const key = `semengine_jetstream_consumer_pending_messages{consumer="graph-ingest-entity-wildcard",stream="ENTITY"}`
	replace := func(ss []sample, with ...sample) []sample {
		var out []sample
		for _, x := range ss {
			if x.name != "semengine_jetstream_consumer_pending_messages" {
				out = append(out, x)
			}
		}
		return append(out, with...)
	}
	pending := func(stream, consumer string, v float64) sample {
		return sample{name: "semengine_jetstream_consumer_pending_messages",
			labels: map[string]string{"stream": stream, "consumer": consumer}, value: v}
	}

	// Only an unrelated series at the end scrape: graph-ingest's backlog is unknown.
	start, end := window(100, 2800, 0)
	end.samples = replace(end.samples, pending("OTHER", "x", 0), pending("ENTITY", "some-other-consumer", 0))
	s := summarize(cfg, start, end, 2700)
	if s.ValidWindow || fmt.Sprint(s.MissingFamilies) != fmt.Sprint([]string{key}) {
		t.Errorf("unrelated series only: missing=%v valid=%v, want [%s] and invalid", s.MissingFamilies, s.ValidWindow, key)
	}

	// A present zero beside a busy second ENTITY consumer: 0 → 0, valid.
	start, end = window(100, 2800, 0)
	start.samples = replace(start.samples, pending("ENTITY", "graph-ingest-entity-wildcard", 0), pending("ENTITY", "busy", 900))
	end.samples = replace(end.samples, pending("ENTITY", "graph-ingest-entity-wildcard", 0), pending("ENTITY", "busy", 1800))
	s = summarize(cfg, start, end, 2700)
	if s.PendingStart != 0 || s.PendingEnd != 0 || s.PendingTrend != 0 || !s.ValidWindow || len(s.MissingFamilies) != 0 {
		t.Errorf("busy second consumer: pending %v → %v (Δ %v) valid=%v missing=%v, want 0 → 0, valid, none missing",
			s.PendingStart, s.PendingEnd, s.PendingTrend, s.ValidWindow, s.MissingFamilies)
	}
}
