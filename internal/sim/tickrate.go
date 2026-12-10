package sim

import (
	"math"
	"sync"
	"time"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/metric"
	"github.com/prometheus/client_golang/prometheus"
)

// healthyRateFraction is the share of the configured tick rate a window must
// reach to count as healthy (fix-sim-self-measurement D1; the sweep uses the
// same 95%).
const healthyRateFraction = 0.95

// tickMeter measures the tick loop against its configured period (design D1).
// time.Ticker drops ticks for a slow receiver and the engine's tick count only
// counts processed ticks, so dropped ticks are visible only as wall-clock gaps.
// The loop calls tick and frame; Health/DataFlow read under the same mutex.
type tickMeter struct {
	period time.Duration
	// window is W = max(1s, 3 periods): both the minimum rate-window span and
	// the stall threshold, so a slow-ticking loop is judged over its own ticks.
	window time.Duration

	mu        sync.Mutex
	started   time.Time // loop start: the stall deadline before the first tick
	last      time.Time // last tick delivered; zero until the first one
	winStart  time.Time
	winTicks  int
	winFrames int
	hasRate   bool
	tickRate  float64 // last closed window
	frameRate float64 // last closed window
}

func newTickMeter(tickHz float64) *tickMeter {
	period := time.Duration(float64(time.Second) / tickHz)
	return &tickMeter{period: period, window: max(time.Second, 3*period)}
}

// begin starts the pre-first-tick stall clock. It deliberately anchors no gap
// or rate window: startup work before the ticker exists is not a dropped
// tick, so both anchor at the first delivery.
func (m *tickMeter) begin(now time.Time) {
	m.mu.Lock()
	m.started = now
	m.mu.Unlock()
}

// tick records one processed tick at now and returns how many ticks the
// ticker dropped since the previous one: a gap of g periods with g >= 1.5
// counts round(g) - 1. closed reports a rate window closing at this tick.
func (m *tickMeter) tick(now time.Time) (missed int, closed bool, rate float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.last.IsZero() {
		m.last, m.winStart = now, now
		return 0, false, 0
	}
	if g := float64(now.Sub(m.last)) / float64(m.period); g >= 1.5 {
		missed = int(math.Round(g)) - 1
	}
	m.last = now
	m.winTicks++
	if elapsed := now.Sub(m.winStart); elapsed >= m.window {
		secs := elapsed.Seconds()
		m.tickRate = float64(m.winTicks) / secs
		m.frameRate = float64(m.winFrames) / secs
		m.hasRate = true
		m.winStart, m.winTicks, m.winFrames = now, 0, 0
		return missed, true, m.tickRate
	}
	return missed, false, 0
}

// frame records one frame delivered to egress.
func (m *tickMeter) frame() {
	m.mu.Lock()
	m.winFrames++
	m.mu.Unlock()
}

// health judges the loop at now against tickHz: degraded when the last closed
// window ran under 95% of target or no tick has landed for longer than W.
func (m *tickMeter) health(now time.Time, tickHz float64) (healthy bool, status component.HealthState) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ref := m.last
	if ref.IsZero() {
		ref = m.started
	}
	if !ref.IsZero() && now.Sub(ref) > m.window {
		return false, component.HealthDegraded
	}
	if m.hasRate && m.tickRate < healthyRateFraction*tickHz {
		return false, component.HealthDegraded
	}
	return true, component.HealthRunning
}

// rates returns the last closed window's frame rate and the last tick time.
func (m *tickMeter) rates() (frameRate float64, last time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.frameRate, m.last
}

// physicsMetrics exports the tick meter. A nil receiver no-ops, so unit tests
// build a Component without a registry.
type physicsMetrics struct {
	ticks  prometheus.Counter
	missed prometheus.Counter
	rate   prometheus.Gauge
}

func newPhysicsMetrics(reg *metric.MetricsRegistry) *physicsMetrics {
	if reg == nil {
		return nil
	}
	ns, sub, svc := "boids", "physics", "boids"
	ticks := prometheus.NewCounter(prometheus.CounterOpts{Namespace: ns, Subsystem: sub, Name: "ticks_total", Help: "Physics ticks processed."})
	ticks = registered(reg, svc, "physics_ticks_total", ticks)
	missed := prometheus.NewCounter(prometheus.CounterOpts{Namespace: ns, Subsystem: sub, Name: "missed_ticks_total", Help: "Physics ticks the ticker dropped, from wall-clock gaps of 1.5 periods or more."})
	missed = registered(reg, svc, "physics_missed_ticks_total", missed)
	rate := prometheus.NewGauge(prometheus.GaugeOpts{Namespace: ns, Subsystem: sub, Name: "tick_rate_hz", Help: "Achieved tick rate over the last window of max(1s, 3 periods)."})
	rate = registered(reg, svc, "physics_tick_rate_hz", rate)
	return &physicsMetrics{ticks: ticks, missed: missed, rate: rate}
}

func (p *physicsMetrics) observeTick(missed int, closed bool, rate float64) {
	if p == nil {
		return
	}
	p.ticks.Inc()
	if missed > 0 {
		p.missed.Add(float64(missed))
	}
	if closed {
		p.rate.Set(rate)
	}
}
