package api

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/c360studio/semengine/pkg/graphview"
)

const (
	// entityStatesBucket and communityIndexBucket are the two buckets the graph
	// pane reads.
	entityStatesBucket   = "ENTITY_STATES"
	communityIndexBucket = "COMMUNITY_INDEX"

	// viewTickInterval is the view's fan-out coalescing window. It is kept
	// deliberately BELOW the SSE flush interval (500ms) so the flush stays the
	// binding constraint on browser traffic — the flock-communities requirement
	// is that SSE messages are bounded by the flush interval, and a view tick
	// at or above it would make the view the bottleneck instead.
	viewTickInterval = 250 * time.Millisecond

	// viewRetryInterval is how often a supervisor re-attempts its view while
	// the bucket does not exist or its watch does not open.
	viewRetryInterval = 5 * time.Second
)

// graphViews owns the shared read-side subscriptions behind GET
// /boids/graph/stream. One View per bucket for the whole process replaces the
// pre-change shape of two WatchAll consumers per connected SSE client
// (semstreams#579 / ADR-081).
//
// Ownership is explicit and injected — ADR-081 specifies no process-global
// registry — and the views must outlive any single connection, which is what
// actually delivers the decode-once-across-N amortization.
// Both views are supervised rather than constructed eagerly, because neither
// bucket is guaranteed to exist when this service starts:
//
//   - ENTITY_STATES is created by graph-ingest shortly AFTER start (the same
//     reason internal/boidgraph/probe.go has to WaitForBucket). Treating its
//     absence as a start error would make boot race-dependent.
//   - COMMUNITY_INDEX may be absent indefinitely, because clustering can be
//     starved (semstreams#590).
//
// While the entity view is absent the stream endpoint answers 503, which is
// exactly the pre-change behavior. While the community view is absent the pane
// renders neutral-colored nodes, which is the graph-pane "degrades gracefully"
// requirement.
type graphViews struct {
	mu          sync.RWMutex
	entities    *graphview.View[graphEntity]
	communities *graphview.View[[]string]

	cancel  context.CancelFunc
	wg      sync.WaitGroup
	stopped chan struct{}
}

// entityView returns the ENTITY_STATES view, or nil if it has not come up yet.
// Callers MUST tolerate nil and answer 503.
func (g *graphViews) entityView() *graphview.View[graphEntity] {
	if g == nil {
		return nil
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.entities
}

// communityView returns the COMMUNITY_INDEX view, or nil if it has not come up
// yet. Callers MUST tolerate nil.
func (g *graphViews) communityView() *graphview.View[[]string] {
	if g == nil {
		return nil
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.communities
}

// openFunc opens a KV bucket as a view source.
type openFunc func(ctx context.Context, bucket string) (graphview.WatcherSource, error)

// startGraphViews launches a supervisor per bucket and returns immediately.
//
// The Start context owns the lifetime. Each supervisor runs its view's blocking
// Run on its own goroutine, so joining the supervisors joins every view; stop
// cancels and bounds the caller's wait for that join.
func startGraphViews(parent context.Context, open openFunc, log logger, metrics *viewMetrics) *graphViews {
	return startGraphViewsEvery(parent, open, log, metrics, viewRetryInterval)
}

// startGraphViewsEvery is startGraphViews with the retry interval as a
// parameter, so tests need not wait out the production interval.
func startGraphViewsEvery(parent context.Context, open openFunc, log logger, metrics *viewMetrics, retry time.Duration) *graphViews {
	ctx, cancel := context.WithCancel(parent)
	g := &graphViews{cancel: cancel, stopped: make(chan struct{})}

	g.wg.Add(2)
	go func() {
		defer g.wg.Done()
		supervise(ctx, open, entityStatesBucket, decodeBoidEntity, log, metrics, retry, func(v *graphview.View[graphEntity]) {
			g.mu.Lock()
			g.entities = v
			g.mu.Unlock()
		})
	}()
	go func() {
		defer g.wg.Done()
		supervise(ctx, open, communityIndexBucket, decodeCommunity, log, metrics, retry, func(v *graphview.View[[]string]) {
			g.mu.Lock()
			g.communities = v
			g.mu.Unlock()
		})
	}()
	go func() {
		g.wg.Wait()
		close(g.stopped)
	}()
	return g
}

// supervise owns one bucket's view until ctx ends. A bucket that is absent, or
// whose watch fails to open, is a normal state and is retried. A view that was live and then lost its watch stays
// published, failed, and is not replaced: readers see the loss rather than a
// silent reconnect, as before the SemEngine port. Retries wait retry.
func supervise[T any](ctx context.Context, open openFunc, bucket string, decode graphview.DecodeFunc[T],
	log logger, metrics *viewMetrics, retry time.Duration, publish func(*graphview.View[T])) {
	for {
		src, err := open(ctx, bucket)
		if err != nil {
			log.Debug("graph view bucket not available yet; will retry", "bucket", bucket, "error", err.Error())
		} else if view, err := graphview.New[T](src, decode,
			graphview.WithTickInterval(viewTickInterval),
			graphview.WithHooks(metrics.hooks(bucket))); err != nil {
			log.Debug("graph view construction failed; will retry", "bucket", bucket, "error", err.Error())
		} else {
			// Reads answer ErrNotReady until the view catches up, so it can be
			// published before Run.
			publish(view)
			log.Info("graph view attached", "bucket", bucket)
			err := view.Run(ctx)
			if ctx.Err() != nil {
				return
			}
			if errors.Is(err, graphview.ErrWatcherLost) {
				log.Info("graph view lost its watch; not replaced", "bucket", bucket, "error", err.Error())
				return
			}
			publish(nil)
			log.Debug("graph view watch did not open; will retry", "bucket", bucket, "error", fmt.Sprint(err))
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(retry):
		}
	}
}

// stop tears the views down. Safe to call more than once.
func (g *graphViews) stop(ctx context.Context) error {
	if ctx == nil {
		return fmt.Errorf("stop graph views: nil context")
	}
	if g == nil {
		return nil
	}
	g.cancel()
	select {
	case <-g.stopped:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// logger is the slice of *slog.Logger these helpers need, kept narrow so tests
// can supply a quiet implementation.
type logger interface {
	Info(msg string, args ...any)
	Debug(msg string, args ...any)
}
