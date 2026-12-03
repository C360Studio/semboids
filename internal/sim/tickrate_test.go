package sim

import (
	"math"
	"testing"
	"time"

	"github.com/c360studio/semstreams/metric"
	"github.com/prometheus/client_golang/prometheus"
)

// Hand-derived oracle values. At 30 Hz the period truncates to 33,333,333 ns,
// so 30 periods are 10 ns short of 1 s and a 1 s window closes on the 31st
// interval: 31 / (31 × 33,333,333 ns) = 30.0000003 Hz. At 0.5 Hz the period is
// 2 s and the window is W = max(1 s, 3 × 2 s) = 6 s. Gaps and the first rate
// window anchor at the first delivered tick, never at begin.
const rateTolerance = 1e-5

// spec: flock-physics / The tick loop measures its achieved rate and dropped ticks
func TestTickMeterWindowScalesWithPeriod(t *testing.T) {
	for _, tc := range []struct {
		hz   float64
		want time.Duration
	}{
		{30, time.Second},      // 3 periods = 100 ms < 1 s floor
		{0.5, 6 * time.Second}, // 3 periods = 6 s
		{1, 3 * time.Second},
	} {
		if got := newTickMeter(tc.hz).window; got != tc.want {
			t.Errorf("tick_hz %v: window = %v, want %v", tc.hz, got, tc.want)
		}
	}
}

// spec: flock-physics / The tick loop measures its achieved rate and dropped ticks
func TestTickMeterCountsDroppedTicks(t *testing.T) {
	const p = 33_333_333 * time.Nanosecond // 30 Hz period
	t0 := time.Unix(1000, 0)
	for _, tc := range []struct {
		name string
		gap  time.Duration
		want int
	}{
		{"punctual", p, 0},
		{"1.4 periods is jitter", p * 14 / 10, 0},
		{"1.5 periods drops one (50 ms is 1.5000000 periods)", 50 * time.Millisecond, 1},
		{"3 periods drops two (spec: 100 ms at 30 Hz)", 100 * time.Millisecond, 2},
		{"10 periods drops nine", 10 * p, 9},
	} {
		m := newTickMeter(30)
		m.begin(t0)
		if missed, _, _ := m.tick(t0.Add(p)); missed != 0 {
			t.Fatalf("%s: first punctual tick missed %d", tc.name, missed)
		}
		if missed, _, _ := m.tick(t0.Add(p + tc.gap)); missed != tc.want {
			t.Errorf("%s: missed = %d, want %d", tc.name, missed, tc.want)
		}
	}
}

// spec: flock-physics / The tick loop measures its achieved rate and dropped ticks
func TestTickMeterRateAndHealth(t *testing.T) {
	const p30 = 33_333_333 * time.Nanosecond
	t0 := time.Unix(1000, 0)

	t.Run("full speed 30 Hz is healthy", func(t *testing.T) {
		m := newTickMeter(30)
		m.begin(t0)
		var closedAt int
		var rate float64
		missedTotal := 0
		// Anchored at tick 1, the window closes on tick 32 (31 intervals).
		for k := 1; k <= 32; k++ {
			missed, closed, r := m.tick(t0.Add(time.Duration(k) * p30))
			missedTotal += missed
			if closed {
				closedAt, rate = k, r
			}
		}
		if closedAt != 32 || math.Abs(rate-30) > rateTolerance || missedTotal != 0 {
			t.Fatalf("closed at %d rate %v missed %d, want 32 / 30 / 0", closedAt, rate, missedTotal)
		}
		if ok, status := m.health(t0.Add(32*p30+10*time.Millisecond), 30); !ok || status != "running" {
			t.Fatalf("health = %v %q, want healthy running", ok, status)
		}
	})

	t.Run("half speed 30 Hz degrades", func(t *testing.T) {
		m := newTickMeter(30)
		m.begin(t0)
		// Ticks every 2 periods, anchored at tick 1: 15 intervals span 30
		// periods (10 ns short of 1 s), so the window closes on tick 17 after
		// 16 intervals over 32 periods: 16 / 1.0667 s = 15 Hz. Ticks 2..17
		// each drop one.
		var rate float64
		missedTotal := 0
		for k := 1; k <= 17; k++ {
			missed, closed, r := m.tick(t0.Add(time.Duration(2*k) * p30))
			missedTotal += missed
			if closed {
				rate = r
			}
		}
		if math.Abs(rate-15) > rateTolerance || missedTotal != 16 {
			t.Fatalf("rate %v missed %d, want 15 / 16", rate, missedTotal)
		}
		if ok, status := m.health(t0.Add(34*p30+10*time.Millisecond), 30); ok || status != "degraded" {
			t.Fatalf("health = %v %q, want unhealthy degraded", ok, status)
		}
	})

	t.Run("punctual 0.5 Hz stays healthy", func(t *testing.T) {
		// Spec scenario: ticks at 0, 2, 4 and 6 s after a 0.5 s startup.
		m := newTickMeter(0.5)
		m.begin(t0.Add(-500 * time.Millisecond))
		var rate float64
		for _, s := range []int{0, 2, 4, 6} {
			if _, closed, r := m.tick(t0.Add(time.Duration(s) * time.Second)); closed {
				rate = r
			}
		}
		if rate != 0.5 { // 3 intervals / 6 s, exact in float64
			t.Fatalf("rate = %v, want 0.5", rate)
		}
		if ok, _ := m.health(t0.Add(7*time.Second), 0.5); !ok {
			t.Fatal("punctual 0.5 Hz loop read unhealthy at 7 s")
		}
		// 5.9 s after the last tick is still inside W = 6 s.
		if ok, _ := m.health(t0.Add(11900*time.Millisecond), 0.5); !ok {
			t.Fatal("0.5 Hz loop read unhealthy 5.9 s after a tick")
		}
	})

	t.Run("stalled 0.5 Hz degrades", func(t *testing.T) {
		m := newTickMeter(0.5)
		m.begin(t0.Add(-500 * time.Millisecond))
		for _, s := range []int{0, 2, 4, 6} {
			m.tick(t0.Add(time.Duration(s) * time.Second))
		}
		if ok, status := m.health(t0.Add(12100*time.Millisecond), 0.5); ok || status != "degraded" {
			t.Fatalf("health at 12.1 s = %v %q, want unhealthy degraded", ok, status)
		}
	})

	t.Run("no window yet is healthy until W passes", func(t *testing.T) {
		m := newTickMeter(30)
		m.begin(t0)
		if ok, _ := m.health(t0.Add(500*time.Millisecond), 30); !ok {
			t.Fatal("read unhealthy 0.5 s after start with no tick yet")
		}
		if ok, _ := m.health(t0.Add(1100*time.Millisecond), 30); ok {
			t.Fatal("read healthy 1.1 s after start with no tick")
		}
	})
}

// Review round 1, finding 2: startup work before the ticker exists is not a
// dropped tick. At 30 Hz, a first delivery 100 ms + one period after begin
// would read as a 4-period gap (3 dropped) if gaps anchored at begin.
//
// spec: flock-physics / The tick loop measures its achieved rate and dropped ticks
func TestTickMeterIgnoresStartupDelay(t *testing.T) {
	const p30 = 33_333_333 * time.Nanosecond
	t0 := time.Unix(1000, 0)
	m := newTickMeter(30)
	m.begin(t0)
	first := t0.Add(100*time.Millisecond + p30)
	missedTotal := 0
	var rate float64
	for k := 0; k <= 31; k++ {
		missed, closed, r := m.tick(first.Add(time.Duration(k) * p30))
		missedTotal += missed
		if closed {
			rate = r
		}
	}
	if missedTotal != 0 {
		t.Fatalf("delayed start then punctual ticks: missed %d, want 0", missedTotal)
	}
	// The first window spans ticks 0..31 from the first delivery: 31 / 31p.
	if math.Abs(rate-30) > rateTolerance {
		t.Fatalf("first window rate = %v, want 30 (startup delay excluded)", rate)
	}
	// A later gap is still detected: 3 periods after tick 31 drops two.
	if missed, _, _ := m.tick(first.Add(34 * p30)); missed != 2 {
		t.Fatalf("later 3-period gap: missed %d, want 2", missed)
	}
}

// spec: flock-physics / The tick loop measures its achieved rate and dropped ticks
func TestComponentHealthAndDataFlowReportMeasuredRate(t *testing.T) {
	const p30 = 33_333_333 * time.Nanosecond
	comp, _ := newTestComponent(t, 10, 30)
	// Two half-speed windows ending just before now, anchored at tick 1: the
	// second spans ticks 17..33 (16 intervals of 2 periods, 16 frames) = 15 Hz.
	base := time.Now().Add(-66*p30 - 20*time.Millisecond)
	comp.mu.Lock()
	comp.started, comp.startTime = true, base
	comp.mu.Unlock()
	comp.meter.begin(base)
	for k := 1; k <= 33; k++ {
		comp.meter.tick(base.Add(time.Duration(2*k) * p30))
		comp.meter.frame()
	}

	h := comp.Health()
	if h.Healthy || h.Status != "degraded" {
		t.Fatalf("Health = %v %q, want unhealthy degraded", h.Healthy, h.Status)
	}
	if got := comp.DataFlow().MessagesPerSecond; math.Abs(got-15) > rateTolerance {
		t.Fatalf("DataFlow = %v msg/s, want 15 (measured, not the configured 30)", got)
	}
}

// spec: flock-physics / The tick loop measures its achieved rate and dropped ticks
func TestPhysicsMetricsExportTicks(t *testing.T) {
	m := newPhysicsMetrics(metric.NewMetricsRegistry())
	m.observeTick(0, false, 0)
	m.observeTick(2, true, 15)
	if got := metricValue(t, m.ticks); got != 2 {
		t.Errorf("ticks_total = %v, want 2", got)
	}
	if got := metricValue(t, m.missed); got != 2 {
		t.Errorf("missed_ticks_total = %v, want 2", got)
	}
	if got := metricValue(t, m.rate); got != 15 {
		t.Errorf("tick_rate_hz = %v, want 15", got)
	}
	var nilMetrics *physicsMetrics
	nilMetrics.observeTick(1, true, 1) // nil registry must no-op
}

// metricValue reads one counter or gauge by gathering it from a private
// registry (no extra test dependency).
func metricValue(t *testing.T, c prometheus.Collector) float64 {
	t.Helper()
	reg := prometheus.NewRegistry()
	reg.MustRegister(c)
	mfs, err := reg.Gather()
	if err != nil || len(mfs) != 1 || len(mfs[0].GetMetric()) != 1 {
		t.Fatalf("gather: %v (%d families)", err, len(mfs))
	}
	m := mfs[0].GetMetric()[0]
	if m.GetCounter() != nil {
		return m.GetCounter().GetValue()
	}
	return m.GetGauge().GetValue()
}
