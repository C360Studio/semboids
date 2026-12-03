// Command semboids hosts the flock simulation on the SemStreams substrate:
// the sim input component ticks the physics engine and publishes frames;
// the websocket output streams them to the browser. Mirrors the downstream
// host shape in the sibling semdragons repo.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	_ "net/http/pprof" // Register pprof handlers on DefaultServeMux (served by service.MaybeStartPProf)
	"os"
	"os/signal"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/config"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/payloadregistry"
	"github.com/c360studio/semengine/pkg/lifecycle"
	"github.com/c360studio/semengine/processor/rule"
	"github.com/c360studio/semengine/service"
	"github.com/c360studio/semengine/types"
	"github.com/joho/godotenv"

	"github.com/c360studio/semboids/componentregistry"
	"github.com/c360studio/semboids/internal/api"
	"github.com/c360studio/semboids/internal/boidgraph"
	"github.com/c360studio/semboids/internal/payloads"
	"github.com/c360studio/semboids/internal/zone"
)

const appName = "semboids"

// Version metadata injected at build time via -ldflags.
var (
	// Version is the release version.
	Version = "dev"
	// BuildTime is the build timestamp.
	BuildTime = "unknown"
)

// CLIConfig holds parsed command-line flags.
type CLIConfig struct {
	ConfigPath string
	LogLevel   string
	LogFormat  string
	Debug      bool
	// PProf starts the pprof server without forcing debug log level, so a
	// profile isn't polluted by DEBUG logging (load-dial campaign 6.1).
	PProf           bool
	DebugPort       int
	Validate        bool
	ShowVersion     bool
	ShutdownTimeout time.Duration

	// Sim overrides (0 = use config value).
	Boids  int
	TickHz float64
	Seed   uint64
	// Zones toggles zone steering (false strips zones for a plain run).
	Zones bool
	// GraphHz overrides the snapshot cadence (-1 = use config).
	GraphHz float64
}

func main() {
	defer func() {
		if r := recover(); r != nil {
			buf := make([]byte, 4096)
			n := runtime.Stack(buf, false)
			_, _ = fmt.Fprintf(os.Stderr, "PANIC: %v\nStack trace:\n%s\n", r, string(buf[:n]))
			os.Exit(2)
		}
	}()

	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	// .env is optional; production injects env via the OS environment.
	_ = godotenv.Load()

	cliCfg, shouldExit := parseCLI()
	if shouldExit {
		return nil
	}

	// Start pprof before NATS so a wedged boot stays profilable (ADR-058).
	// Either --debug or --pprof arms it; --pprof leaves log level alone so a
	// campaign profile isn't dominated by DEBUG-log write overhead.
	pprofServer := service.MaybeStartPProf(cliCfg.Debug || cliCfg.PProf, cliCfg.DebugPort, slog.Default())
	// Released on every exit from run. Once NATS is up, the broker's deferred
	// close calls it first, so a full boot stops services, then configuration,
	// then the profiler, then the broker connection (design D6).
	stopPProf := sync.OnceFunc(func() { shutdownBounded("pprof server", pprofServer.Shutdown) })
	defer stopPProf()

	cfg, err := loadConfig(cliCfg.ConfigPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	applySimOverrides(cfg, cliCfg)

	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("invalid configuration: %w", err)
	}
	if cliCfg.Validate {
		fmt.Println("Configuration is valid")
		return nil
	}

	// Signals abort bootstrap; after bootstrap they request controlled Stop.
	signalCtx, signalCancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer signalCancel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stopBootstrapSignal := context.AfterFunc(signalCtx, cancel)
	defer stopBootstrapSignal()

	// The metrics registry is created before the NATS client so the client
	// can be built WithMetrics — that turns on the substrate's JetStream
	// consumer/stream gauges (consumer_pending_messages is the ingest-lag
	// signal) with no app-side poller (load-dial D3). The same registry is
	// handed to services below and scraped on :9090.
	metricsRegistry := metric.NewMetricsRegistry()

	natsClient, err := connectToNATS(ctx, cfg, metricsRegistry)
	if err != nil {
		return err
	}
	defer func() {
		stopPProf()
		closeNATS(natsClient)
	}()

	// Ensure JetStream streams (system streams + the ENTITY stream that
	// carries zone entities to graph-ingest).
	streamsManager := config.NewStreamsManager(natsClient, slog.Default())
	if err := streamsManager.EnsureStreams(ctx, cfg); err != nil {
		return fmt.Errorf("ensure streams: %w", err)
	}

	logger := setupLogger(cliCfg.LogLevel, cliCfg.LogFormat)
	slog.SetDefault(logger)
	slog.Info("SemBoids ready", "version", Version, "build_time", BuildTime)

	configManager, err := config.NewConfigManager(cfg, natsClient, logger)
	if err != nil {
		return fmt.Errorf("create config manager: %w", err)
	}
	if err := configManager.Start(ctx); err != nil {
		return fmt.Errorf("start config manager: %w", err)
	}
	defer shutdownBounded("config manager", configManager.Stop)

	// Start resolves and persists the effective authority, including its minted
	// suffix. Every component and graph birth must use this same identity.
	cfg = configManager.GetConfig().Get()
	platform := extractPlatformMeta(cfg)

	// Boids are lifecycle participants (add-lifecycle-population): one Manager
	// owns the flock.boid workflow. SemEngine's Dependencies carry no manager,
	// so it is built before the components and handed to the sim's factory.
	// It starts no goroutine. Ownership stays no-op (as in semdragons).
	lifecycleMgr := lifecycle.NewManager(natsClient, logger)
	if err := lifecycleMgr.Register(boidgraph.BoidWorkflow()); err != nil {
		return fmt.Errorf("register boid lifecycle workflow: %w", err)
	}

	componentRegistry, manager, controls, err := setupRegistriesAndManager(cfg, lifecycleMgr)
	if err != nil {
		return err
	}

	payloadReg := payloadregistry.New()
	if err := payloads.Register(payloadReg); err != nil {
		return fmt.Errorf("register payloads: %w", err)
	}

	svcDeps := &service.Dependencies{
		NATSClient:        natsClient,
		MetricsRegistry:   metricsRegistry,
		Logger:            logger,
		Platform:          platform,
		Manager:           configManager,
		ComponentRegistry: componentRegistry,
		PayloadRegistry:   payloadReg,
	}

	if err := configureAndCreateServices(cfg, manager, svcDeps, controls); err != nil {
		return err
	}

	// Land the configured zones in the graph (ADR-001: zones are real
	// entities from day one). graph-ingest consumes them once it starts —
	// JetStream retains the publishes.
	if zones := simZones(cfg); len(zones) > 0 {
		if err := zone.Ingest(ctx, natsClient, zones, platform.Org, platform.Platform); err != nil {
			return fmt.Errorf("ingest zones: %w", err)
		}
		slog.Info("Zones published to graph", "count", len(zones))
	}

	stopBootstrapSignal()
	return runServices(ctx, signalCtx.Done(), manager, cliCfg.ShutdownTimeout)
}

// parseCLI parses flags; the bool result requests immediate clean exit.
func parseCLI() (*CLIConfig, bool) {
	cliCfg := &CLIConfig{}
	flag.StringVar(&cliCfg.ConfigPath, "config", "configs/flock.json", "Path to flow configuration")
	flag.StringVar(&cliCfg.LogLevel, "log-level", "info", "Log level (debug|info|warn|error)")
	flag.StringVar(&cliCfg.LogFormat, "log-format", "text", "Log format (text|json)")
	flag.BoolVar(&cliCfg.Debug, "debug", false, "Enable debug mode (debug logging + pprof server)")
	flag.BoolVar(&cliCfg.PProf, "pprof", false, "Enable the pprof server WITHOUT debug logging (for representative profiles)")
	flag.IntVar(&cliCfg.DebugPort, "debug-port", 6060, "pprof server port (with --debug or --pprof)")
	flag.BoolVar(&cliCfg.Validate, "validate", false, "Validate configuration and exit")
	flag.BoolVar(&cliCfg.ShowVersion, "version", false, "Show version and exit")
	flag.DurationVar(&cliCfg.ShutdownTimeout, "shutdown-timeout", 10*time.Second, "Graceful shutdown timeout")
	flag.IntVar(&cliCfg.Boids, "boids", 0, "Override boid population (0 = use config)")
	flag.Float64Var(&cliCfg.TickHz, "tick-hz", 0, "Override tick rate in Hz (0 = use config)")
	flag.Uint64Var(&cliCfg.Seed, "seed", 0, "Override sim seed (0 = use config)")
	flag.BoolVar(&cliCfg.Zones, "zones", true, "Enable zone steering (false strips configured zones)")
	flag.Float64Var(&cliCfg.GraphHz, "graph-hz", -1, "Override graph snapshot cadence in Hz (-1 = use config; 0 disables)")
	flag.Parse()

	if cliCfg.ShowVersion {
		fmt.Printf("%s version %s\n", appName, Version)
		return cliCfg, true
	}
	if cliCfg.Debug {
		cliCfg.LogLevel = "debug"
	}
	return cliCfg, false
}

// loadConfig reads and parses the flow configuration.
func loadConfig(path string) (*config.Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}
	loader := config.NewLoader()
	cfg, err := loader.LoadFromBytes(data)
	if err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	return cfg, nil
}

// applySimOverrides patches the sim component config with CLI overrides so
// quick experiments don't require editing the flow file.
func applySimOverrides(cfg *config.Config, cliCfg *CLIConfig) {
	if cliCfg.Boids <= 0 && cliCfg.TickHz <= 0 && cliCfg.Seed == 0 && cliCfg.Zones && cliCfg.GraphHz < 0 {
		return
	}
	simCfg, ok := cfg.Components["sim"]
	if !ok {
		return
	}

	var raw map[string]any
	if err := json.Unmarshal(simCfg.Config, &raw); err != nil {
		slog.Warn("cannot parse sim config for overrides", "error", err)
		return
	}
	if cliCfg.Boids > 0 {
		raw["boids"] = cliCfg.Boids
	}
	if cliCfg.TickHz > 0 {
		raw["tick_hz"] = cliCfg.TickHz
	}
	if cliCfg.Seed != 0 {
		raw["seed"] = cliCfg.Seed
	}
	if !cliCfg.Zones {
		delete(raw, "zones")
	}
	if cliCfg.GraphHz >= 0 {
		raw["graph_hz"] = cliCfg.GraphHz
	}
	patched, err := json.Marshal(raw)
	if err != nil {
		slog.Warn("cannot marshal sim config overrides", "error", err)
		return
	}
	simCfg.Config = patched
	cfg.Components["sim"] = simCfg
}

// simZones extracts the zone set from the sim component config — the single
// source of truth shared by the sim and boot-time graph ingestion.
func simZones(cfg *config.Config) []zone.Zone {
	simCfg, ok := cfg.Components["sim"]
	if !ok {
		return nil
	}
	var parsed struct {
		Zones []zone.Zone `json:"zones"`
	}
	if err := json.Unmarshal(simCfg.Config, &parsed); err != nil {
		slog.Warn("cannot parse sim config for zones", "error", err)
		return nil
	}
	return parsed.Zones
}

// connectToNATS connects to NATS. NATS is a hard requirement. The metrics
// registry is passed so the client exports JetStream stream/consumer gauges
// on the host's :9090 (load-dial D3); it may be nil.
func connectToNATS(ctx context.Context, cfg *config.Config, registry *metric.MetricsRegistry) (*natsclient.Client, error) {
	fmt.Print("Connecting to NATS... ")

	natsURLs := "nats://localhost:4222"
	if envURL := os.Getenv("SEMBOIDS_NATS_URLS"); envURL != "" {
		natsURLs = envURL
	} else if len(cfg.NATS.URLs) > 0 {
		natsURLs = strings.Join(cfg.NATS.URLs, ",")
	}

	var opts []natsclient.ClientOption
	if registry != nil {
		opts = append(opts, natsclient.WithMetrics(registry))
	}
	natsClient, err := natsclient.NewClient(natsURLs, opts...)
	if err != nil {
		fmt.Println("FAILED")
		return nil, fmt.Errorf("create NATS client: %w", err)
	}
	connected := false
	defer func() {
		if !connected {
			closeNATS(natsClient)
		}
	}()
	if err := natsClient.Connect(ctx); err != nil {
		fmt.Println("FAILED")
		return nil, fmt.Errorf("connect to NATS: %w", err)
	}

	connCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := natsClient.WaitForConnection(connCtx); err != nil {
		fmt.Println("FAILED")
		return nil, fmt.Errorf("NATS connection timeout: %w", err)
	}

	connected = true
	fmt.Println("OK")
	return natsClient, nil
}

// setupLogger creates a structured logger.
func setupLogger(level, format string) *slog.Logger {
	logLevel := parseLogLevel(level)
	opts := &slog.HandlerOptions{
		Level:     logLevel,
		AddSource: logLevel == slog.LevelDebug,
	}
	var handler slog.Handler
	switch strings.ToLower(format) {
	case "json":
		handler = slog.NewJSONHandler(os.Stdout, opts)
	default:
		handler = slog.NewTextHandler(os.Stdout, opts)
	}
	return slog.New(handler)
}

func parseLogLevel(level string) slog.Level {
	switch strings.ToLower(level) {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// extractPlatformMeta extracts platform identity from config.
func extractPlatformMeta(cfg *config.Config) types.PlatformMeta {
	return types.PlatformMeta{Org: cfg.Platform.Org, Platform: cfg.Platform.ID}
}

// setupRegistriesAndManager creates registries, the service manager and the
// application controls the boids API reads.
func setupRegistriesAndManager(cfg *config.Config, lifecycleMgr *lifecycle.Manager) (*component.Registry, *service.Manager, *api.Controls, error) {
	componentRegistry := component.NewRegistry()
	controls := &api.Controls{}
	if err := componentregistry.RegisterWithControls(componentRegistry, controls, lifecycleMgr); err != nil {
		return nil, nil, nil, fmt.Errorf("register components: %w", err)
	}
	factories := componentRegistry.ListFactories()
	slog.Info("Component factories registered", "count", len(factories), "factories", factories)

	serviceRegistry := service.NewServiceRegistry()
	if err := service.RegisterAll(serviceRegistry); err != nil {
		return nil, nil, nil, fmt.Errorf("register semengine services: %w", err)
	}
	if err := serviceRegistry.Register(api.ServiceName, func(raw json.RawMessage, deps *service.Dependencies) (service.Service, error) {
		return api.NewWithControls(raw, deps, controls)
	}); err != nil {
		return nil, nil, nil, fmt.Errorf("register boids service: %w", err)
	}

	manager := service.NewServiceManager(serviceRegistry)
	ensureServiceManagerConfig(cfg)
	return componentRegistry, manager, controls, nil
}

// ensureServiceManagerConfig ensures service-manager config exists with defaults.
func ensureServiceManagerConfig(cfg *config.Config) {
	if cfg.Services == nil {
		cfg.Services = make(types.ServiceConfigs)
	}
	if _, exists := cfg.Services["service-manager"]; !exists {
		defaultConfig := map[string]any{
			"http_port":  8080,
			"swagger_ui": true,
			"server_info": map[string]string{
				"title":       "SemBoids API",
				"description": "Reynolds boids simulator on the SemEngine substrate",
				"version":     Version,
			},
		}
		defaultConfigJSON, _ := json.Marshal(defaultConfig)
		cfg.Services["service-manager"] = types.ServiceConfig{
			Enabled: true,
			Config:  defaultConfigJSON,
		}
	}
}

// configureAndCreateServices configures the manager, which constructs every
// enabled configured service itself (beta.160: construction is part of
// ConfigureFromServices; a second CreateService pass double-registers), then
// binds the composed rule processor to the boids API (port-zone-steering-rules
// D1): the component set is fixed once ConfigureFromServices returns.
func configureAndCreateServices(
	cfg *config.Config,
	manager *service.Manager,
	svcDeps *service.Dependencies,
	controls *api.Controls,
) error {
	if err := manager.ConfigureFromServices(cfg.Services, svcDeps); err != nil {
		return fmt.Errorf("configure service manager: %w", err)
	}
	return bindRuleControl(controls, service.ComponentsImplementing[*rule.Processor](manager))
}

// bindRuleControl binds the sole composed rule processor to the boids API.
// None (a flow that disables it) leaves rule requests answering 503; two or
// more fail boot, as the API has no way to choose one.
func bindRuleControl[T api.RuleControl](controls *api.Controls, processors []T) error {
	switch len(processors) {
	case 0:
		slog.Info("No rule processor composed; zone rule toggles answer 503")
		return nil
	case 1:
		controls.BindRules(processors[0])
		return nil
	default:
		return fmt.Errorf("bind rule control: %d rule processors composed, the boids API drives exactly one", len(processors))
	}
}

// shutdownBounded runs one host-owned shutdown with a fresh 5s budget and logs
// its failure; it never masks the run's own error.
func shutdownBounded(name string, shutdown func(context.Context) error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := shutdown(ctx); err != nil {
		slog.Warn("shutdown failed", "component", name, "error", err)
	}
}

// closeNATS closes the broker connection with a bounded budget and logs a
// failure naming NATS and its cause.
func closeNATS(client interface{ Close(context.Context) error }) {
	shutdownBounded("NATS client", client.Close)
}

// serviceLifecycle is the host-owned start/stop boundary, kept narrow so tests
// can prove context ownership and failed-start cleanup without a broker.
type serviceLifecycle interface {
	StartAll(context.Context) error
	StopAll(context.Context) error
}

// runServices distinguishes a signal requesting controlled Stop from a parent
// cancellation abort. The Start context remains live until Stop joins, except
// when a signal interrupts startup itself.
func runServices(parent context.Context, shutdown <-chan struct{}, manager serviceLifecycle, shutdownTimeout time.Duration) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	started := make(chan error, 1)
	go func() { started <- manager.StartAll(ctx) }()
	var startErr error
	select {
	case startErr = <-started:
	case <-shutdown:
		// A process cannot finish boot after its shutdown request. Join the failed
		// Start before asking the manager to release partially acquired resources.
		cancel()
		startErr = <-started
	case <-parent.Done():
		startErr = <-started
	}
	stop := func() error {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer stopCancel()
		return manager.StopAll(stopCtx)
	}
	if startErr != nil {
		return errors.Join(fmt.Errorf("start services: %w", startErr), stop())
	}
	slog.Info("All services started")
	select {
	case <-shutdown:
	case <-parent.Done():
	}
	if err := stop(); err != nil {
		return fmt.Errorf("graceful shutdown failed: %w", err)
	}
	slog.Info("SemBoids shutdown complete")
	return nil
}
