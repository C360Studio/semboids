package sim

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/pkg/lifecycle"
	"github.com/c360studio/semengine/pkg/projection"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/c360studio/semboids/internal/boidgraph"
)

const (
	entityStatesBucket = "ENTITY_STATES"
	// spawnCreatePoll is how often the off-loop creator drains pending
	// Manager.Create work; adds ≤ this to spawn→graph latency, keeps the tick
	// loop free of NATS.
	spawnCreatePoll = 20 * time.Millisecond
	churnBase       = 100 * time.Millisecond
	// churnWaveSize is the boids per churn-driven spawn wave.
	churnWaveSize = 5
	// defaultDrainConcurrency is the default in-flight lifecycle IO cap when
	// lifecycle_drain_concurrency is unset — matches graph-ingest's ingest_lanes
	// default (beta.142 ADR-072) so the drain uses every lane the substrate has.
	defaultDrainConcurrency = 8
	// reclaimRetries bounds the fenced-delete loop. The delete runs only after
	// the cull fence released the boid (add-cull-fence D2): the publisher
	// stopped carrying it and graph-ingest applied its marker, so every
	// snapshot written ahead of the marker has landed and a conflict means
	// another writer (lifecycle, neighbor reconcile) raced the read, which a
	// re-read resolves.
	reclaimRetries = 5
	// createRetries bounds Manager.Create attempts. Create now round-trips
	// through the graph mutation responder, which can lag the sim at process
	// start (component-start races the responder subscription) — a bounded
	// backoff turns the seed-flock race into a short wait instead of a
	// silently lifecycle-less boid.
	createRetries = 5
	// createRetryBase is the first retry backoff (doubled per attempt).
	createRetryBase = 100 * time.Millisecond
)

// boidSpawner is the slice of lifecycle.Manager the sim uses to record a
// spawned boid as an active participant (*lifecycle.Manager satisfies it).
type boidSpawner interface {
	Create(ctx context.Context, p lifecycle.Participant) error
}

// bucketWaiter is the slice of the NATS client the cull watcher needs to
// attach its raw ENTITY_STATES watch.
type bucketWaiter interface {
	WaitForBucket(ctx context.Context, name string, timeout time.Duration) (jetstream.KeyValue, error)
}

// entityReclaimer is the slice of the projection mutation client the cull
// watcher needs: lifecycle exposes no despawn, so the sim reclaims a culled
// boid itself via the beta.160 revision-fenced pairing — read the
// authoritative revision, then delete at exactly that revision. The client
// never retries for the caller (design D3).
type entityReclaimer interface {
	ReadAuthoritative(ctx context.Context, entityID string) (*graph.ExactEntity, error)
	Delete(ctx context.Context, request projection.DeleteMutation) (projection.MutationReceipt, error)
}

// culledBoidID returns the boid's numeric ID and true when an ENTITY_STATES
// value carries phase=culled for a boid key. Non-boid keys, other phases, and
// malformed values return false — the pure core of the cull watcher.
func culledBoidID(key string, value []byte) (uint32, bool) {
	if !strings.Contains(key, ".flock.boid.") {
		return 0, false
	}
	var es struct {
		Triples []struct {
			Predicate string `json:"predicate"`
			Object    any    `json:"object"`
		} `json:"triples"`
	}
	if err := json.Unmarshal(value, &es); err != nil {
		return 0, false
	}
	culled := false
	for _, tr := range es.Triples {
		if tr.Predicate == boidgraph.BoidPhasePredicate {
			if s, ok := tr.Object.(string); ok && s == boidgraph.PhaseCulled {
				culled = true
			}
		}
	}
	if !culled {
		return 0, false
	}
	return boidIDFromKey(key)
}

// localBoidID returns the boid ID of key only when key is this sim's full
// canonical boid entity ID, org and platform included: ENTITY_STATES is
// shared, and another sim's boid with the same numeric ID must never touch
// local physics or a local key lifetime (design D5).
func (c *Component) localBoidID(key string) (uint32, bool) {
	id, ok := boidIDFromKey(key)
	if !ok || key != boidgraph.BoidEntityID(c.org, c.platform, id) {
		return 0, false
	}
	return id, true
}

// boidIDFromKey parses the instance segment of a 6-part boid entity ID.
func boidIDFromKey(key string) (uint32, bool) {
	i := strings.LastIndexByte(key, '.')
	if i < 0 {
		return 0, false
	}
	n, err := strconv.ParseUint(key[i+1:], 10, 32)
	if err != nil {
		return 0, false
	}
	return uint32(n), true
}

// runCullWatcher watches ENTITY_STATES for boids reaching phase=culled, stages
// their physics removal, and fences the entity for reclaim (D3/D6;
// add-cull-fence: the delete waits in runReclaimWaiter). It uses a raw KV
// watch, not Manager.Watch, because the key's delete event ends the reclaim's
// lifetime (D5). It admits fresh spawns once its initial replay completes; if
// the watch cannot start they stay held (fail closed). Runs independently of
// any UI client.
func (c *Component) runCullWatcher(ctx context.Context) {
	kv, err := c.buckets.WaitForBucket(ctx, entityStatesBucket, 60*time.Second)
	if err != nil {
		c.logger.Warn("cull watcher: ENTITY_STATES unavailable; fresh spawns stay held", slog.String("error", err.Error()))
		return
	}
	watcher, err := kv.WatchAll(ctx)
	if err != nil {
		c.logger.Warn("cull watcher: watch failed; fresh spawns stay held", slog.String("error", err.Error()))
		return
	}
	defer func() { _ = watcher.Stop() }()

	for {
		select {
		case <-ctx.Done():
			return
		case entry, ok := <-watcher.Updates():
			if !ok {
				return
			}
			if entry == nil {
				// The initial replay has delivered every retained entry, so
				// every retained culled boid's lifetime is open: fresh spawns
				// may now be allocated IDs (add-cull-fence D5).
				c.population.admitSpawns()
				continue
			}
			if entry.Operation() == jetstream.KeyValueDelete ||
				entry.Operation() == jetstream.KeyValuePurge {
				// A reclaim delete is not a cull signal; it is half of the
				// end of the key's open lifetime.
				if id, ok := c.localBoidID(entry.Key()); ok {
					ended, parked := c.lifetimes.keyDeleted(id, c.keyGate())
					c.resumeSuccessor(id, ended, parked)
				}
				continue
			}
			id, culled := culledBoidID(entry.Key(), entry.Value())
			if !culled {
				continue
			}
			if local, ok := c.localBoidID(entry.Key()); !ok || local != id {
				continue // another org's or platform's boid
			}
			gen, opened := c.lifetimes.begin(id, c.keyGate())
			if !opened {
				continue // this lifetime's reclaim is already under way
			}
			// The boid leaves physics and the cull is counted the moment we
			// observe it — synchronous, so `active` tracks live population,
			// not reclaim completion. Only the delete IO is offloaded, so a
			// slow reclaim never stalls observing the next cull.
			removal := c.population.stageRemoval(id)
			c.metrics.observeCull()
			key := entry.Key()
			c.drainPool.submit(ctx, func() { c.fenceReclaim(ctx, id, gen, removal, key) })
		}
	}
}

// deleteEntity reclaims a culled boid's ENTITY_STATES entry through the
// revision-fenced pairing (graph-ingest is the mutation provider; lifecycle
// has no despawn). Retry policy per design D3: a revision conflict or missing
// responder is a definite non-commit and retries with a fresh read; a
// missing entity means someone already reclaimed it; an ambiguous
// (commit-unknown) outcome is never blind-retried — it is logged and counted,
// and the culled zombie stays observable in ENTITY_STATES. It reports true
// only when the entity is gone: the delete succeeded or found it absent. Any
// other outcome keeps the key's lifetime open (design D5).
func (c *Component) deleteEntity(ctx context.Context, entityID string) bool {
	for attempt := 1; attempt <= reclaimRetries; attempt++ {
		exact, err := c.reclaimer.ReadAuthoritative(ctx, entityID)
		if err != nil {
			if kind, ok := mutationKind(err); ok {
				switch kind {
				case projection.MutationNotFound:
					return true // already reclaimed
				case projection.MutationRevisionConflict, projection.MutationUnavailable:
					if attempt < reclaimRetries {
						continue
					}
				}
			}
			c.reclaimFailed(entityID, attempt, err)
			return false
		}
		_, err = c.reclaimer.Delete(ctx, projection.DeleteMutation{
			EntityID:         entityID,
			ExpectedRevision: exact.KVRevision,
		})
		if err == nil {
			return true
		}
		if kind, ok := mutationKind(err); ok {
			switch kind {
			case projection.MutationNotFound:
				return true // already reclaimed
			case projection.MutationRevisionConflict, projection.MutationUnavailable:
				if attempt < reclaimRetries {
					continue // definite non-commit — re-read and retry
				}
			case projection.MutationCommitUnknown:
				c.logger.Warn("reclaim culled entity: ambiguous outcome, not retried",
					slog.String("entity", entityID), slog.String("error", err.Error()))
				c.metrics.observeReclaimFailure()
				return false
			}
		}
		c.reclaimFailed(entityID, attempt, err)
		return false
	}
	c.reclaimFailed(entityID, reclaimRetries, errors.New("retries exhausted"))
	return false
}

// keyGate returns the publisher's key gate, nil when the graph pipeline is off.
func (c *Component) keyGate() keyGate {
	if c.fencer == nil {
		return nil
	}
	return c.fencer
}

// resumeSuccessor re-stages the Create of a successor parked on key id once
// the key's lifetime has ended; the creator then runs it as a successor.
func (c *Component) resumeSuccessor(id uint32, ended, parked bool) {
	if ended && parked {
		c.population.stageCreate([]uint32{id})
	}
}

// reclaimFailed records a reclaim that gave up — the boid already left
// physics, so the cost is a lingering culled entity, visible in
// ENTITY_STATES and on the failure counter.
func (c *Component) reclaimFailed(entityID string, attempts int, err error) {
	c.logger.Warn("reclaim culled entity",
		slog.String("entity", entityID), slog.Int("attempts", attempts), slog.String("error", err.Error()))
	c.metrics.observeReclaimFailure()
}

// mutationKind extracts the projection client's stable failure category.
func mutationKind(err error) (projection.MutationErrorKind, bool) {
	var me *projection.MutationError
	if errors.As(err, &me) {
		return me.Kind, true
	}
	return "", false
}

// runSpawnCreator drains engine-allocated spawn IDs and records each as an
// active lifecycle participant via Manager.Create — off the tick loop, so a
// create-melt backs up in the queue, not the physics loop.
func (c *Component) runSpawnCreator(ctx context.Context) {
	ticker := time.NewTicker(spawnCreatePoll)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.createPending(ctx)
		}
	}
}

// createPending drains the pending-create queue and records each boid as an
// active participant through the drain pool — distinct boids run concurrently
// across graph-ingest's lanes, bounded by lifecycle_drain_concurrency. submit
// backpressures this goroutine when the pool is full, so a burst never fans out
// into unbounded goroutines. Separated from the poll loop so it is unit-testable.
//
// A fresh spawn handed a key whose earlier boid's reclaim is still open is
// parked here, holding no worker, and re-staged when that lifetime ends; its
// Create then runs as a successor (add-cull-fence D5). Seeds keep their
// reattachment semantics and are never parked.
func (c *Component) createPending(ctx context.Context) {
	for _, id := range c.population.drainCreates() {
		var successor bool
		if id >= c.seedCount {
			var parked bool
			if successor, parked = c.lifetimes.claimCreate(id); parked {
				continue
			}
		}
		c.drainPool.submit(ctx, func() {
			start := time.Now()
			entityID := boidgraph.BoidEntityID(c.org, c.platform, id)
			if err := c.createWithRetry(ctx, entityID, successor); err != nil {
				c.logger.Warn("create boid lifecycle",
					slog.Uint64("boid", uint64(id)), slog.Int("attempts", createRetries), slog.String("error", err.Error()))
				return
			}
			c.metrics.observeSpawn(time.Since(start))
		})
	}
}

// createWithRetry records one boid as an active participant, retrying with
// doubling backoff. Manager.Create exact-reads through the graph mutation
// responder since beta.160, so process start can race the responder's
// subscription coming up — observed live as "no responders available" on the
// seed flock. The backoff (100ms doubling, ~3s worst case inside one bounded
// pool slot) turns that race into a short wait; a persistent failure still
// surfaces exactly once, at exhaustion.
//
// ErrAlreadyExists is success, not failure: a restart against retained
// ENTITY_STATES re-seeds the same deterministic boid IDs, and beta.160's
// Create is strict (observed live: 160 already-managed rejections on
// restart). The boid IS a managed participant — counting it keeps the active
// gauge honest; a retained culled-phase boid is swept by the cull watcher's
// initial sync. For a successor (a fresh spawn on a key an earlier boid
// held) an already-managed key is a failure. An answer with no phase on the
// entity is a race with the boid's first snapshot and is retried
// (alreadyManaged).
func (c *Component) createWithRetry(ctx context.Context, entityID string, successor bool) error {
	backoff := createRetryBase
	var err error
	for attempt := 1; attempt <= createRetries; attempt++ {
		err = c.spawner.Create(ctx, boidgraph.NewBoidLifecycle(entityID))
		if err == nil {
			return nil
		}
		if errors.Is(err, lifecycle.ErrAlreadyExists) {
			managed, retry := c.alreadyManaged(ctx, entityID, successor)
			if !retry {
				if managed {
					return nil
				}
				return err
			}
		}
		if attempt == createRetries {
			break
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(backoff):
		}
		backoff *= 2
	}
	return err
}

// alreadyManaged decides a Create that answered ErrAlreadyExists by the
// entity's phase. Create also answers it when the boid's first snapshot
// created the entity between Create's read and its create, with no phase yet:
// that is retried, and the next attempt attaches the phase. A phase present
// means managed: a seed or spawn reattaches, while a successor fails, since
// a phase establishes neither who wrote it nor which lifetime owns the key
// (design D5). Without a reader (unit tests) the answer is managed unless a
// successor.
func (c *Component) alreadyManaged(ctx context.Context, entityID string, successor bool) (managed, retry bool) {
	if c.reclaimer == nil {
		return !successor, false
	}
	exact, err := c.reclaimer.ReadAuthoritative(ctx, entityID)
	if err != nil || exact.Entity == nil {
		return false, true
	}
	for _, tr := range exact.Entity.Triples {
		if tr.Predicate == boidgraph.BoidPhasePredicate {
			return !successor, false
		}
	}
	return false, true
}

// runChurn fires spawn waves at the runtime churn dial (spawns/sec). The
// population ceiling (max_boids) trims waves so a load run cannot grow the
// flock without limit; the delete side of churn comes from predator culls.
func (c *Component) runChurn(ctx context.Context) {
	ticker := time.NewTicker(churnBase)
	defer ticker.Stop()
	acc := 0.0
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			hz := c.ChurnHz()
			if hz <= 0 {
				acc = 0
				continue
			}
			acc += hz * churnBase.Seconds()
			for acc >= 1 {
				c.SpawnBoids(churnWaveSize)
				acc--
			}
		}
	}
}

// lifecycleMetrics holds the churn Prometheus handles. A nil receiver no-ops,
// so unit tests build a Component without a registry.
type lifecycleMetrics struct {
	spawns        prometheus.Counter
	culls         prometheus.Counter
	active        prometheus.Gauge
	spawnDur      prometheus.Observer
	reclaimFailed prometheus.Counter
	refused       prometheus.Counter
	pending       prometheus.Gauge
	fenceErrors   prometheus.Counter
}

func newLifecycleMetrics(reg *metric.MetricsRegistry) *lifecycleMetrics {
	if reg == nil {
		return nil
	}
	ns, sub, svc := "boids", "lifecycle", "boids"
	spawns := prometheus.NewCounter(prometheus.CounterOpts{Namespace: ns, Subsystem: sub, Name: "spawns_total", Help: "Boids spawned (Manager.Create) total."})
	spawns = registered(reg, svc, "lifecycle_spawns_total", spawns)
	culls := prometheus.NewCounter(prometheus.CounterOpts{Namespace: ns, Subsystem: sub, Name: "culls_total", Help: "Boids culled and reclaimed total."})
	culls = registered(reg, svc, "lifecycle_culls_total", culls)
	active := prometheus.NewGauge(prometheus.GaugeOpts{Namespace: ns, Subsystem: sub, Name: "active", Help: "Live boid population (spawned − culled)."})
	active = registered(reg, svc, "lifecycle_active", active)
	dur := prometheus.NewHistogram(prometheus.HistogramOpts{Namespace: ns, Subsystem: sub, Name: "spawn_create_duration_seconds", Help: "Manager.Create round-trip per spawned boid.", Buckets: prometheus.ExponentialBuckets(0.001, 2, 14)})
	dur = registered(reg, svc, "lifecycle_spawn_create_duration_seconds", dur)
	reclaimFailed := prometheus.NewCounter(prometheus.CounterOpts{Namespace: ns, Subsystem: sub, Name: "reclaim_failures_total", Help: "Culled-boid reclaims that gave up (retry exhaustion or ambiguous outcome); the entity lingers in ENTITY_STATES."})
	reclaimFailed = registered(reg, svc, "lifecycle_reclaim_failures_total", reclaimFailed)
	refused := prometheus.NewCounter(prometheus.CounterOpts{Namespace: ns, Subsystem: sub, Name: "spawns_refused_total", Help: "Boids a spawn wave asked for that the max_boids ceiling refused."})
	refused = registered(reg, svc, "lifecycle_spawns_refused_total", refused)
	pending := prometheus.NewGauge(prometheus.GaugeOpts{Namespace: ns, Subsystem: sub, Name: "reclaims_pending", Help: "Culled boids fenced and waiting for graph-ingest to apply their fence marker before the delete (held on read or publish errors)."})
	pending = registered(reg, svc, "lifecycle_reclaims_pending", pending)
	fenceErrors := prometheus.NewCounter(prometheus.CounterOpts{Namespace: ns, Subsystem: sub, Name: "reclaim_fence_errors_total", Help: "Cull fence failures that hold a reclaim: a fence marker publish or an applied-sequence read that failed."})
	fenceErrors = registered(reg, svc, "lifecycle_reclaim_fence_errors_total", fenceErrors)
	return &lifecycleMetrics{spawns: spawns, culls: culls, active: active, spawnDur: dur, reclaimFailed: reclaimFailed, refused: refused, pending: pending, fenceErrors: fenceErrors}
}

func (m *lifecycleMetrics) observeSpawn(d time.Duration) {
	if m == nil {
		return
	}
	m.spawns.Inc()
	m.active.Inc()
	m.spawnDur.Observe(d.Seconds())
}

func (m *lifecycleMetrics) observeCull() {
	if m == nil {
		return
	}
	m.culls.Inc()
	m.active.Dec()
}

func (m *lifecycleMetrics) observeRefused(n int) {
	if m == nil || n <= 0 {
		return
	}
	m.refused.Add(float64(n))
}

// reclaimsPending returns the pending-reclaim gauge, nil without metrics.
func (m *lifecycleMetrics) reclaimsPending() gaugeSetter {
	if m == nil {
		return nil
	}
	return m.pending
}

func (m *lifecycleMetrics) observeFenceError() {
	if m == nil {
		return
	}
	m.fenceErrors.Inc()
}

func (m *lifecycleMetrics) observeReclaimFailure() {
	if m == nil {
		return
	}
	m.reclaimFailed.Inc()
}

// registered returns the collector reg gathers under svc.name: the one already
// there when another component registered the key first, else c. A refusal (a
// type or descriptor clash, which is a programming error) leaves c working but
// ungathered, as the ignored registration error did before the SemEngine port.
func registered[C prometheus.Collector](reg *metric.MetricsRegistry, svc, name string, c C) C {
	got, err := metric.RegisterOrGet(reg, svc, name, c)
	if err != nil {
		return c
	}
	return got
}
