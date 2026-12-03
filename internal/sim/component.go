// Package sim wraps the flock physics engine in a SemStreams Input component:
// the "external system" is the simulation itself. Per ADR-001 the tick loop
// publishes exactly one aggregated frame per tick to the egress subject as a
// fire-and-forget core-NATS publish — no per-boid substrate traffic.
package sim

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/projection"
	"github.com/nats-io/nats.go"

	"github.com/c360studio/semboids/internal/boidgraph"
	"github.com/c360studio/semboids/internal/flock"
	"github.com/c360studio/semboids/internal/zone"
)

// Core-NATS subjects the sim publishes and consumes.
const (
	// DefaultSubject is the subject frames publish to.
	DefaultSubject = "boids.frames"
	// EventsSubject carries edge-triggered zone transition events.
	EventsSubject = "boids.zone.events"
	// SteeringSubject carries steering modifiers from the rule engine.
	SteeringSubject = "boids.steering"
)

// Config holds the sim component configuration.
type Config struct {
	// Boids is the population size (default 200).
	Boids int `json:"boids"`
	// MaxBoids is the population ceiling spawn waves and churn cannot exceed
	// (default 1000; fix-sim-self-measurement D4). Boids must not exceed it.
	MaxBoids int `json:"max_boids,omitempty"`
	// TickHz is the simulation tick rate (default 30).
	TickHz float64 `json:"tick_hz"`
	// Seed makes runs reproducible (default 1).
	Seed uint64 `json:"seed"`
	// Zones are the static steering zones (may be empty).
	Zones []zone.Zone `json:"zones,omitempty"`
	// GraphHz is the graph snapshot cadence (the load dial, ADR-001 §4).
	// 0 disables snapshots. Runtime-adjustable via the boids API.
	GraphHz float64 `json:"graph_hz,omitempty"`
	// CullGraceTicks is how many ticks a boid may dwell in a predator zone
	// before the sim emits a lingered fact for the cull rule. 0 disables
	// culling (add-lifecycle-population).
	CullGraceTicks int `json:"cull_grace_ticks,omitempty"`
	// LifecycleDrainConcurrency bounds concurrent off-loop lifecycle IO
	// (Manager.Create for spawns + the fenced read-then-delete for reclaims)
	// across graph-ingest's keyed-concurrent lanes. 0/unset = 8 (matches
	// ingest_lanes); 1 = the serial path (parallel-lifecycle-drain).
	LifecycleDrainConcurrency int `json:"lifecycle_drain_concurrency,omitempty"`
	// GraphProbeSampleN is the e2e-latency probe's 1-in-N sampling rate
	// (load-dial D4). 0/unset = 10; 1 samples every boid update.
	GraphProbeSampleN int `json:"graph_probe_sample_n,omitempty"`
	// SnapshotRadius is the neighbor radius for graph snapshots
	// (0 = the physics NeighborRadius).
	SnapshotRadius float64 `json:"snapshot_radius,omitempty"`
	// Ports optionally overrides the default frames output port.
	Ports *component.PortConfig `json:"ports,omitempty"`
}

// DefaultConfig returns the ADR-001 defaults: 200 boids at 30Hz.
func DefaultConfig() Config {
	return Config{
		Boids:    200,
		MaxBoids: 1000,
		TickHz:   30,
		Seed:     1,
		Ports: &component.PortConfig{
			Inputs: []component.PortDefinition{{Name: "steering", Config: component.NATSPort{Subject: SteeringSubject}}},
			Outputs: []component.PortDefinition{{
				Name:        "frames",
				Required:    true,
				Description: "Aggregated flock frame per tick (compact JSON)",
				Config:      component.NATSPort{Subject: DefaultSubject},
			},
				{Name: "zone_events", Config: component.NATSPort{Subject: EventsSubject}},
				{Name: "entity_stream", Config: component.JetStreamPort{StreamName: "ENTITY", Subjects: []string{boidgraph.IngestSubject, boidgraph.FenceSubject}}},
				{Name: "applied_sequence", Config: component.NATSRequestPort{Subject: appliedSequenceSubject}},
			},
		},
	}
}

// publishFunc abstracts the NATS publish so unit tests run without a broker.
type publishFunc func(ctx context.Context, subject string, data []byte) error

// Component drives the flock engine on a ticker and publishes frames, zone
// transition events (edge-triggered), and applies steering modifiers
// arriving from the rule engine.
// snapshotSink is the slice of boidgraph.Publisher the tick loop needs;
// an interface so unit tests count offers without NATS.
type snapshotSink interface {
	Offer(s boidgraph.Snapshot) bool
}

// Component drives the flock engine on a ticker, publishing frames, zone
// transition events, graph snapshots (at the dial cadence), and applying
// steering modifiers from the rule engine.
type Component struct {
	config   Config
	engine   *flock.Engine
	logger   *slog.Logger
	subject  string
	publish  publishFunc
	steering *steeringState
	tracker  *zoneTracker
	org      string
	platform string

	// Graph snapshot pipeline (nil sink = disabled). graphHzBits holds the
	// runtime dial as math.Float64bits for lock-free reads on the tick loop.
	snapshots      snapshotSink
	publisher      *boidgraph.Publisher
	probe          *boidgraph.LatencyProbe
	graphHzBits    atomic.Uint64
	setDialMetric  func(hz float64) // updates boids_graph_dial_hz; never nil
	snapshotRadius float64

	// Lifecycle population (add-lifecycle-population). population stages
	// spawn/despawn deltas off the tick loop; churnHzBits is the runtime churn
	// dial. spawner/reclaimer/buckets are nil when NATS/lifecycle is absent
	// (unit tests) — the population still stages, but no Create/watch runs.
	population *populationState
	spawner    boidSpawner
	reclaimer  entityReclaimer
	buckets    bucketWaiter
	// Cull fence (add-cull-fence): the publisher's exclusion barrier, the
	// marker publish and graph-ingest's appliedSequence read gate each delete.
	fencer   boidFencer
	markers  markerPublisher
	applied  appliedRequester
	reclaims *reclaimQueue
	// lifetimes is each culled key's reclaim lifetime; seedCount is the number
	// of seed boids (IDs below it), whose Creates are never parked (D5).
	lifetimes      keyLifetimes
	seedCount      uint32
	churnHzBits    atomic.Uint64
	metrics        *lifecycleMetrics
	cullGraceTicks int
	// drainPool bounds concurrent off-loop Create/delete IO so distinct-boid
	// ops run across graph-ingest's lanes without unbounded goroutines
	// (parallel-lifecycle-drain). Never touches the tick loop.
	drainPool *drainPool

	steeringSub *natsclient.Subscription
	natsClient  interface {
		Subscribe(ctx context.Context, subject string,
			handler func(context.Context, *nats.Msg)) (*natsclient.Subscription, error)
	}

	inputPorts  []component.Port
	outputPorts []component.Port

	mu          sync.RWMutex
	started     bool
	startTime   time.Time
	cancel      context.CancelFunc
	done        chan struct{}
	everStarted bool
	workers     sync.WaitGroup

	// meter measures achieved tick and frame rates against the configured
	// period (fix-sim-self-measurement D1); physics exports it.
	meter   *tickMeter
	physics *physicsMetrics
}

// NewComponent creates the sim component from raw JSON config, with no lifecycle
// manager (spawn and cull off); NewFactory supplies one.
func NewComponent(rawConfig json.RawMessage, deps component.Dependencies) (component.Discoverable, error) {
	c, err := newComponent(rawConfig, deps)
	if err != nil {
		return nil, err // a nil *Component in the interface would read as a component
	}
	return c, nil
}

func newComponent(rawConfig json.RawMessage, deps component.Dependencies) (*Component, error) {
	config := DefaultConfig()
	if len(rawConfig) > 0 {
		if err := json.Unmarshal(rawConfig, &config); err != nil {
			return nil, fmt.Errorf("parse sim config: %w", err)
		}
	}
	defaults := DefaultConfig()
	if config.Boids <= 0 {
		config.Boids = defaults.Boids
	}
	if config.TickHz <= 0 {
		config.TickHz = defaults.TickHz
	}
	if config.MaxBoids <= 0 {
		config.MaxBoids = defaults.MaxBoids
	}
	if config.Boids > config.MaxBoids {
		return nil, fmt.Errorf("boids %d exceeds max_boids %d", config.Boids, config.MaxBoids)
	}
	if config.GraphProbeSampleN <= 0 {
		config.GraphProbeSampleN = boidgraph.DefaultProbeSampleN
	}
	if config.Ports == nil || len(config.Ports.Outputs) == 0 {
		config.Ports = defaults.Ports
	}

	if err := zone.Validate(config.Zones); err != nil {
		return nil, fmt.Errorf("invalid zones: %w", err)
	}

	params := flock.DefaultParams()
	params.DT = 1 / config.TickHz

	inputs, outputs, err := resolveSimPorts(config.Ports)
	if err != nil {
		return nil, fmt.Errorf("resolve sim ports: %w", err)
	}
	var framesPort component.Port
	for _, p := range outputs {
		if p.Name == "frames" {
			framesPort = p
			break
		}
	}
	framesFacts, err := framesPort.Facts()
	if err != nil {
		return nil, fmt.Errorf("frames output port facts: %w", err)
	}
	subject := DefaultSubject
	if subjects := framesFacts.NATSSubjects(); len(subjects) > 0 && subjects[0] != "" {
		subject = subjects[0]
	}

	org, platform := deps.Platform.Org, deps.Platform.Platform
	if deps.NATSClient != nil && (org == "" || platform == "") {
		return nil, fmt.Errorf("sim requires effective platform authority")
	}

	logger := deps.GetLogger()
	c := &Component{
		config:      config,
		engine:      flock.NewEngine(config.Boids, config.Seed, params),
		logger:      logger,
		subject:     subject,
		steering:    newSteeringState(logger),
		tracker:     newZoneTracker(config.Zones, config.CullGraceTicks),
		org:         org,
		platform:    platform,
		inputPorts:  inputs,
		outputPorts: outputs,
	}
	c.snapshotRadius = config.SnapshotRadius
	if c.snapshotRadius <= 0 {
		c.snapshotRadius = params.NeighborRadius
	}
	c.setDialMetric = boidgraph.NewDialHzSetter(deps.MetricsRegistry)
	c.setGraphHz(config.GraphHz)
	c.population = newPopulationState(config.MaxBoids, config.Boids)
	c.metrics = newLifecycleMetrics(deps.MetricsRegistry)
	c.meter = newTickMeter(config.TickHz)
	c.physics = newPhysicsMetrics(deps.MetricsRegistry)
	c.cullGraceTicks = config.CullGraceTicks
	drainConcurrency := config.LifecycleDrainConcurrency
	if drainConcurrency == 0 {
		drainConcurrency = defaultDrainConcurrency // unset → match ingest_lanes
	}
	c.drainPool = newDrainPool(drainConcurrency) // clamps <1 → 1 (serial)
	c.reclaims = newReclaimQueue(c.metrics.reclaimsPending())

	if deps.NATSClient != nil {
		// One immutable mutation client serves both typed write paths: the
		// publisher's neighbor-group reconcile and the cull watcher's fenced
		// reclaim (design D4). Contracts validate intent client-side.
		mutations, err := projection.NewMutationClient(projection.MutationClientConfig{
			NATS:      deps.NATSClient,
			Contracts: []projection.Contract{boidgraph.NeighborContract()},
		})
		if err != nil {
			return nil, fmt.Errorf("build graph mutation client: %w", err)
		}
		c.publish = deps.NATSClient.Publish
		c.natsClient = deps.NATSClient
		c.buckets = deps.NATSClient
		c.reclaimer = mutations
		c.publisher = boidgraph.NewPublisher(
			deps.NATSClient, mutations, org, platform,
			deps.MetricsRegistry, logger)
		c.snapshots = c.publisher
		c.fencer = c.publisher
		c.markers = deps.NATSClient
		c.applied = deps.NATSClient
		c.probe = boidgraph.NewLatencyProbe(
			deps.NATSClient, deps.MetricsRegistry, config.GraphProbeSampleN, logger)
	}
	return c, nil
}

// setGraphHz stores the dial; clamps to [0, physics tick rate].
func (c *Component) setGraphHz(hz float64) {
	if hz < 0 {
		hz = 0
	}
	if hz > c.config.TickHz {
		hz = c.config.TickHz
	}
	c.graphHzBits.Store(math.Float64bits(hz))
	if c.setDialMetric != nil {
		c.setDialMetric(hz)
	}
}

// GraphHz reports the current snapshot cadence (the load dial).
func (c *Component) GraphHz() float64 {
	return math.Float64frombits(c.graphHzBits.Load())
}

// SetGraphHz adjusts the snapshot cadence at runtime — the boids API's dial
// surface. Values clamp to [0, tick rate]; 0 disables snapshots.
func (c *Component) SetGraphHz(hz float64) error {
	if hz < 0 {
		return fmt.Errorf("graph hz must be >= 0, got %v", hz)
	}
	c.setGraphHz(hz)
	c.logger.Info("Graph snapshot cadence set", slog.Float64("graph_hz", c.GraphHz()))
	return nil
}

// SpawnBoids stages a spawn wave of up to n boids (add-lifecycle-population)
// and returns how many the population ceiling admitted; the rest are counted
// as refused. The tick loop adds admitted boids to physics next tick and the
// spawn-create goroutine records each as an active lifecycle participant.
// Non-blocking; n <= 0 no-ops.
func (c *Component) SpawnBoids(n int) int {
	if c.population == nil || n <= 0 {
		return 0
	}
	admitted := c.population.stageSpawn(n)
	c.metrics.observeRefused(n - admitted)
	return admitted
}

// ChurnHz reports the current spawn-churn dial (spawn waves/sec).
func (c *Component) ChurnHz() float64 {
	return math.Float64frombits(c.churnHzBits.Load())
}

// SetChurnHz sets the runtime spawn-churn rate — the second load axis
// (create/delete churn, distinct from the snapshot update dial). 0 disables.
func (c *Component) SetChurnHz(hz float64) error {
	if hz < 0 {
		return fmt.Errorf("churn hz must be >= 0, got %v", hz)
	}
	c.churnHzBits.Store(math.Float64bits(hz))
	c.logger.Info("Churn dial set", slog.Float64("churn_hz", hz))
	return nil
}

// GraphCounts reports (snapshots published, boid entities published,
// snapshots dropped) — zeros when the pipeline is disabled.
func (c *Component) GraphCounts() (snapshots, entities, dropped uint64) {
	if c.publisher == nil {
		return 0, 0, 0
	}
	return c.publisher.Counts()
}

// maybeSnapshot derives and offers a graph snapshot when the dial says this
// tick is due. Runs on the tick goroutine: derivation is bounded O(N×k) and
// the offer never blocks (drop-oldest).
func (c *Component) maybeSnapshot(now time.Time) {
	if c.snapshots == nil {
		return
	}
	hz := c.GraphHz()
	if hz <= 0 {
		return
	}
	every := uint64(c.config.TickHz / hz)
	if every < 1 {
		every = 1
	}
	tick := c.engine.TickCount()
	if tick%every != 0 {
		return
	}
	neighbors := c.engine.SnapshotNeighbors(c.snapshotRadius)
	s := boidgraph.BuildSnapshot(tick, now, c.engine.Boids(), neighbors)
	if c.population != nil {
		s.RemovalsApplied = c.population.removalsApplied()
	}
	c.snapshots.Offer(s)
}

// ClearModifierKind drops all active and staged modifiers of a kind. The
// boids API calls this alongside real rule toggling (semstreams#455 fixed
// in beta.135) so a toggled-off behavior stops instantly instead of
// draining through TTLs.
func (c *Component) ClearModifierKind(kind string) error {
	return c.steering.clearKind(kind)
}

// InputPorts describes the steering subscription.
func (c *Component) InputPorts() []component.Port { return c.inputPorts }

// OutputPorts describes frames, zone events, snapshots, and graph requests.
func (c *Component) OutputPorts() []component.Port { return c.outputPorts }

// ConfigSchema returns the configuration schema.
func (c *Component) ConfigSchema() component.ConfigSchema {
	return component.ConfigSchema{
		Properties: map[string]component.PropertySchema{
			"max_boids": {
				Type:        "integer",
				Description: "Population ceiling for spawn waves and churn; 0 = 1000",
				Default:     1000,
			},
			"boids": {
				Type:        "integer",
				Description: "Population size",
				Default:     200,
			},
			"tick_hz": {
				Type:        "number",
				Description: "Simulation tick rate in Hz",
				Default:     30,
			},
			"seed": {
				Type:        "integer",
				Description: "Deterministic seed for initial placement",
				Default:     1,
			},
			"graph_hz": {
				Type:        "number",
				Description: "Graph snapshot cadence in Hz (the load dial); 0 disables",
				Default:     0,
			},
			"graph_probe_sample_n": {
				Type:        "integer",
				Description: "E2E-latency probe 1-in-N sampling; 0 = 10, 1 = every update",
				Default:     boidgraph.DefaultProbeSampleN,
			},
			"snapshot_radius": {
				Type:        "number",
				Description: "Neighbor radius for graph snapshots (0 = physics neighbor radius)",
				Default:     0,
			},
			"lifecycle_drain_concurrency": {
				Type:        "integer",
				Description: "Concurrent off-loop lifecycle IO cap (Create + delete); 0 = 8 (match ingest_lanes), 1 = serial",
				Default:     defaultDrainConcurrency,
			},
		},
		Required: []string{},
	}
}

// Health reports whether the tick loop is running at its configured rate:
// degraded when the last measured window ran under 95% of tick_hz or no tick
// has landed within max(1s, 3 periods) (fix-sim-self-measurement D1).
func (c *Component) Health() component.HealthStatus {
	c.mu.RLock()
	defer c.mu.RUnlock()

	now := time.Now()
	healthy, status := false, "stopped"
	uptime := time.Duration(0)
	if c.started {
		healthy, status = c.meter.health(now, c.config.TickHz)
		uptime = now.Sub(c.startTime)
	}
	return component.HealthStatus{
		Healthy:   healthy,
		LastCheck: now,
		Uptime:    uptime,
		Status:    status,
	}
}

// DataFlow returns the measured frame rate over the last closed window, never
// the configured tick rate.
func (c *Component) DataFlow() component.FlowMetrics {
	c.mu.RLock()
	defer c.mu.RUnlock()
	frameRate, last := c.meter.rates()
	if !c.started {
		frameRate = 0
	}
	return component.FlowMetrics{
		MessagesPerSecond: frameRate,
		LastActivity:      last,
	}
}

// Initialize prepares the component (Pattern A: setup only, no context).
func (c *Component) Initialize() error {
	if c.publish == nil {
		return fmt.Errorf("sim: no publisher available (NATS client missing)")
	}
	return nil
}

// Start launches the tick loop goroutine.
func (c *Component) Start(ctx context.Context) error {
	if ctx == nil {
		return fmt.Errorf("sim: context cannot be nil")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.everStarted {
		return fmt.Errorf("sim: component is one-shot")
	}
	c.everStarted = true
	ctx, c.cancel = context.WithCancel(ctx)
	c.done = make(chan struct{})
	if c.natsClient != nil {
		sub, err := c.natsClient.Subscribe(ctx, SteeringSubject,
			func(_ context.Context, msg *nats.Msg) { c.handleSteering(msg.Data) })
		if err != nil {
			c.cancel()
			close(c.done)
			return fmt.Errorf("subscribe %s: %w", SteeringSubject, err)
		}
		c.steeringSub = sub
	}
	c.started = true
	c.startTime = time.Now()
	c.meter.begin(c.startTime)
	if c.publisher != nil {
		c.workers.Go(func() { c.publisher.Run(ctx) })
	}
	if c.probe != nil {
		c.workers.Go(func() {
			if err := c.probe.Run(ctx); err != nil && ctx.Err() == nil {
				c.logger.Warn("e2e latency probe stopped", slog.String("error", err.Error()))
			}
		})
	}
	if c.spawner != nil && c.reclaimer != nil {
		initial := make([]uint32, 0, len(c.engine.Boids()))
		for _, b := range c.engine.Boids() {
			initial = append(initial, b.ID)
		}
		c.seedCount = uint32(len(initial))
		c.population.stageCreate(initial)
		// Fresh spawns wait for the cull watcher's initial replay (D5).
		c.population.holdSpawns()
		c.workers.Go(func() { c.runSpawnCreator(ctx) })
		c.workers.Go(func() { c.runCullWatcher(ctx) })
		c.workers.Go(func() { c.runReclaimWaiter(ctx) })
		c.workers.Go(func() { c.runChurn(ctx) })
	}
	c.workers.Go(func() { c.run(ctx) })
	// Submitters must finish before waiting on the pool: concurrent Add/Wait
	// raced on the beta.160 cull path. This join belongs to Start's lifetime.
	go func(done chan struct{}) {
		c.workers.Wait()
		if c.drainPool != nil {
			c.drainPool.wait()
		}
		close(done)
	}(c.done)
	return nil
}

// handleSteering stages a steering modifier; malformed or unknown-kind
// messages are dropped with a warning, never crashing the loop.
func (c *Component) handleSteering(data []byte) {
	m, err := parseModifier(data)
	if err != nil {
		c.logger.Warn("dropping steering modifier", slog.String("error", err.Error()))
		return
	}
	c.steering.stage(m)
}

// Stop cancels the tick loop and waits for it to exit (bounded by timeout).
func (c *Component) Stop(ctx context.Context) error {
	if ctx == nil {
		return fmt.Errorf("sim: stop context cannot be nil")
	}
	c.mu.Lock()
	cancel, done, subscription := c.cancel, c.done, c.steeringSub
	c.started = false
	c.mu.Unlock()
	if done == nil {
		return nil
	}
	// Stop new steering deliveries and join borrowed callbacks before releasing
	// state. Start context cancellation alone does not own NATS subscriptions.
	drainErr := subscription.Drain(ctx)
	if cancel != nil {
		cancel()
	}
	select {
	case <-done:
		return drainErr
	default:
	}
	select {
	case <-done:
		return drainErr
	case <-ctx.Done():
		return fmt.Errorf("sim: shutdown incomplete: %w", ctx.Err())
	}
}

// run is the tick loop: advance physics, publish one frame, repeat.
func (c *Component) run(ctx context.Context) {

	interval := time.Duration(float64(time.Second) / c.config.TickHz)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	params := c.engine.Params()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			c.physics.observeTick(c.meter.tick(now))
			// Modifiers staged since last tick take effect now; TTLs
			// advance; external vectors derive from current positions.
			c.steering.advance()
			// Staged spawns/despawns apply between ticks (add-lifecycle-
			// population) — same discipline as modifiers, no NATS on the loop.
			c.applyPopulation()
			c.engine.SetExternalSteering(
				c.steering.external(c.engine.Boids(), c.config.Zones, params))
			c.engine.Tick()
			boids := c.engine.Boids()

			// Re-check cancellation before publishing so Stop guarantees
			// no messages after the loop observes ctx.Done().
			select {
			case <-ctx.Done():
				return
			default:
			}

			// Edge-triggered zone transition events (event rate).
			for _, tr := range c.tracker.transitions(boids) {
				c.publishTransition(ctx, tr)
			}
			// Predator-zone overstays → lingered facts for the cull rule.
			for _, lg := range c.tracker.lingered() {
				c.publishLingered(ctx, lg)
			}

			// Graph snapshot at the dial cadence (drop-oldest, non-blocking).
			c.maybeSnapshot(now)

			frame := NewFrame(c.engine.TickCount(), now, params, boids,
				c.config.Zones, c.steering.modFlags(boids))
			data, err := json.Marshal(frame)
			if err != nil {
				c.logger.Error("marshal frame", slog.String("error", err.Error()))
				continue
			}
			if err := c.publish(ctx, c.subject, data); err != nil {
				c.logger.Warn("publish frame",
					slog.Uint64("tick", frame.Tick),
					slog.String("error", err.Error()))
				continue
			}
			c.meter.frame()
		}
	}
}

// publishTransition emits one zone transition event as a BaseMessage-wrapped
// core.json.v1 payload — the shape the rule engine's message-path conditions
// and $message.* substitution can address (spike 1.1).
func (c *Component) publishTransition(ctx context.Context, tr transition) {
	event := "exited"
	if tr.entered {
		event = "entered"
	}
	// shortcut: generic core.json.v1 because the rule processor keys only generic JSON by its string entity_id (typed payloads lose the per-boid rule record, #13), convert both zone-event publishers to one registered type once SemBoids pins a SemEngine release containing semengine#837
	payload := message.NewGenericJSON(map[string]any{
		"entity_id": fmt.Sprintf("%s.%s.sim.flock.boid.%d", c.org, c.platform, tr.boidID),
		"boid_id":   tr.boidID,
		"zone_id":   tr.zone.ID,
		"zone_type": tr.zone.Type,
		"event":     event,
		"tick":      c.engine.TickCount(),
	})
	baseMsg := message.NewBaseMessage(payload.Schema(), payload, "semboids-sim")
	data, err := json.Marshal(baseMsg)
	if err != nil {
		c.logger.Error("marshal transition event", slog.String("error", err.Error()))
		return
	}
	if err := c.publish(ctx, EventsSubject, data); err != nil {
		c.logger.Warn("publish transition event",
			slog.String("zone", tr.zone.ID),
			slog.String("error", err.Error()))
	}
}

// applyPopulation drains staged spawn/despawn deltas and applies them to the
// engine between ticks (add-lifecycle-population). Spawned IDs are queued for
// the off-loop Manager.Create; despawned IDs are pruned from the tracker. A
// no-op when nothing is staged, so fixed-population ticks are untouched.
func (c *Component) applyPopulation() {
	if c.population == nil {
		return
	}
	spawns, removals := c.population.drain()
	// Removals first: a removal names the boid live when it was staged, so a
	// boid spawned in the same drain that is handed a reused ID (a fresh
	// allocator after restart) is not removed with it.
	if len(removals) > 0 {
		c.engine.RemoveBoids(removals)
		c.tracker.forget(removals)
	}
	if spawns > 0 {
		c.population.stageCreate(c.engine.AddBoids(spawns))
	}
	if spawns > 0 || len(removals) > 0 {
		c.population.applied(len(c.engine.Boids()))
	}
}

// publishLingered emits a boid's predator-zone overstay as a zone event with
// event="lingered" on the same stream the transition events ride — the
// predator-cull rule keys off event==lingered (add-lifecycle-population D3).
func (c *Component) publishLingered(ctx context.Context, lg linger) {
	// shortcut: generic core.json.v1 because predator-cull's lifecycle_transition needs the message keyed to the boid and the rule processor keys only generic JSON by its string entity_id (#13), convert together with publishTransition once SemBoids pins a SemEngine release containing semengine#837
	payload := message.NewGenericJSON(map[string]any{
		"entity_id": boidgraph.BoidEntityID(c.org, c.platform, lg.boidID),
		"boid_id":   lg.boidID,
		"zone_id":   lg.zone.ID,
		"zone_type": lg.zone.Type,
		"event":     "lingered",
		"tick":      c.engine.TickCount(),
	})
	baseMsg := message.NewBaseMessage(payload.Schema(), payload, "semboids-sim")
	data, err := json.Marshal(baseMsg)
	if err != nil {
		c.logger.Error("marshal lingered event", slog.String("error", err.Error()))
		return
	}
	if err := c.publish(ctx, EventsSubject, data); err != nil {
		c.logger.Warn("publish lingered event",
			slog.String("zone", lg.zone.ID),
			slog.String("error", err.Error()))
	}
}
