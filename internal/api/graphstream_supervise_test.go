package api

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semengine/pkg/graphview"
)

// closingWatcher delivers the caught-up marker, then closes its updates either
// on Stop (a clean stop) or at once (lose: the watch is lost while live).
type closingWatcher struct {
	updates chan jetstream.KeyValueEntry
	once    sync.Once
}

func newClosingWatcher(lose bool) *closingWatcher {
	w := &closingWatcher{updates: make(chan jetstream.KeyValueEntry, 1)}
	w.updates <- nil // caught up: the bucket is empty
	if lose {
		w.close()
	}
	return w
}

func (w *closingWatcher) close()                                  { w.once.Do(func() { close(w.updates) }) }
func (w *closingWatcher) Updates() <-chan jetstream.KeyValueEntry { return w.updates }
func (w *closingWatcher) Stop() error                             { w.close(); return nil }

// scriptedSource answers WatchAll with the next scripted result.
type scriptedSource struct {
	watchAll func() (jetstream.KeyWatcher, error)
}

func (s scriptedSource) WatchAll(context.Context, ...jetstream.WatchOpt) (jetstream.KeyWatcher, error) {
	return s.watchAll()
}

// entityOnly opens the entity bucket through open and answers any other
// bucket as absent, counting entity opens.
func entityOnly(opens *atomic.Int32, open func(n int32) graphview.WatcherSource) openFunc {
	return func(_ context.Context, bucket string) (graphview.WatcherSource, error) {
		if bucket != entityStatesBucket {
			return nil, errors.New("absent")
		}
		return open(opens.Add(1)), nil
	}
}

// testRetry is the retry interval the supervisor tests use.
const testRetry = 10 * time.Millisecond

func quiet() logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// waitCaughtUp polls for a published entity view and waits for it to catch up.
func waitCaughtUp(t *testing.T, views *graphViews) *graphview.View[graphEntity] {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if v := views.entityView(); v != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			err := v.WaitCaughtUp(ctx)
			cancel()
			if err == nil {
				return v
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("entity view never caught up")
	return nil
}

// spec: migration-qualification / The host owns substrate work it starts on SemEngine
func TestGraphViewsRetryAWatchThatFailsToOpen(t *testing.T) {
	var opens atomic.Int32
	views := startGraphViewsEvery(context.Background(), entityOnly(&opens, func(n int32) graphview.WatcherSource {
		return scriptedSource{watchAll: func() (jetstream.KeyWatcher, error) {
			if n == 1 {
				return nil, errors.New("bucket not ready")
			}
			return newClosingWatcher(false), nil
		}}
	}), quiet(), newViewMetrics(nil), testRetry)
	defer func() { _ = views.stop(testStopContext(t)) }()

	waitCaughtUp(t, views)
	if got := opens.Load(); got != 2 {
		t.Fatalf("entity bucket opened %d times, want 2 (one failed WatchAll, one retry)", got)
	}
}

// spec: migration-qualification / The host owns substrate work it starts on SemEngine
func TestGraphViewsKeepALostViewWithoutReplacingIt(t *testing.T) {
	var opens atomic.Int32
	views := startGraphViewsEvery(context.Background(), entityOnly(&opens, func(int32) graphview.WatcherSource {
		return scriptedSource{watchAll: func() (jetstream.KeyWatcher, error) { return newClosingWatcher(true), nil }}
	}), quiet(), newViewMetrics(nil), testRetry)
	defer func() { _ = views.stop(testStopContext(t)) }()

	deadline := time.Now().Add(5 * time.Second)
	var lost *graphview.View[graphEntity]
	for lost == nil && time.Now().Before(deadline) {
		if v := views.entityView(); v != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			if errors.Is(v.WaitCaughtUp(ctx), graphview.ErrWatcherLost) {
				lost = v
			}
			cancel()
		}
		time.Sleep(5 * time.Millisecond)
	}
	if lost == nil {
		t.Fatal("entity view never reported its lost watch")
	}
	time.Sleep(20 * testRetry) // twenty retry windows for a wrong re-attach to show
	if got := opens.Load(); got != 1 {
		t.Fatalf("entity bucket opened %d times after the loss, want 1", got)
	}
	if views.entityView() != lost {
		t.Fatal("the lost view was unpublished or replaced")
	}
}

// spec: migration-qualification / The host owns substrate work it starts on SemEngine
func TestGraphViewsStopJoinsARunningView(t *testing.T) {
	var opens atomic.Int32
	views := startGraphViewsEvery(context.Background(), entityOnly(&opens, func(int32) graphview.WatcherSource {
		return scriptedSource{watchAll: func() (jetstream.KeyWatcher, error) { return newClosingWatcher(false), nil }}
	}), quiet(), newViewMetrics(nil), testRetry)
	view := waitCaughtUp(t, views)

	if err := views.stop(testStopContext(t)); err != nil {
		t.Fatalf("stop=%v, want nil", err)
	}
	// Run has returned: the view is stopped, not live and not lost.
	if err := view.WaitCaughtUp(testStopContext(t)); !errors.Is(err, graphview.ErrViewStopped) {
		t.Fatalf("WaitCaughtUp after stop=%v, want ErrViewStopped", err)
	}
}

// spec: migration-qualification / The host owns substrate work it starts on SemEngine
func TestGraphViewsUnpublishAViewWhoseWatchFailedToOpen(t *testing.T) {
	var opens atomic.Int32
	watchAllCalled := make(chan struct{})
	views := startGraphViewsEvery(context.Background(), entityOnly(&opens, func(int32) graphview.WatcherSource {
		return scriptedSource{watchAll: func() (jetstream.KeyWatcher, error) {
			close(watchAllCalled)
			return nil, errors.New("bucket not ready")
		}}
	}), quiet(), newViewMetrics(nil), time.Hour) // no retry inside the test
	defer func() { _ = views.stop(testStopContext(t)) }()

	deadline := time.Now().Add(5 * time.Second)
	select {
	case <-watchAllCalled: // the view was published before Run opened the watch
	case <-time.After(time.Until(deadline)):
		t.Fatal("the supervisor never opened the watch")
	}
	for views.entityView() != nil {
		if time.Now().After(deadline) {
			t.Fatal("a view whose watch never opened stayed published until the retry")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
