package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/c360studio/semengine/pkg/graphview"
)

// graphEntity is one boid as streamed to the graph pane.
type graphEntity struct {
	ID        string   `json:"id"`
	X         float64  `json:"x"`
	Y         float64  `json:"y"`
	Neighbors []string `json:"neighbors"`
}

// graphBatch is one SSE message: coalesced entity updates plus (when
// changed) the full per-entity flock map — small at demo scale and simpler
// than flock deltas. omitzero, not omitempty: an empty non-nil map is sent as
// `"communities":{}` so the pane hears that the last flock disappeared.
type graphBatch struct {
	Entities    []graphEntity     `json:"entities,omitempty"`
	Removed     []string          `json:"removed,omitempty"`
	Communities map[string]string `json:"communities,omitzero"`
}

// bridgeState coalesces view deltas between SSE flushes (latest wins per
// entity) and groups the client's boids into flocks at flush.
//
// The view coalesces once across all subscribers at its tick; this second
// stage builds the per-client wire batch at the flush cadence. Both stages are
// needed: the first amortizes decode across N clients, the second bounds
// browser traffic by the flush interval rather than the dial rate.
type bridgeState struct {
	mu      sync.Mutex
	dirty   map[string]graphEntity // entity ID → latest state
	removed map[string]struct{}
	// neighbors is the full entity → neighbor-list state this client has been
	// sent, so flocks always match the edges the pane draws.
	neighbors map[string][]string
	// flocks is the assignment map last sent; nil until the initial sync.
	flocks map[string]string
}

func newBridgeState() *bridgeState {
	return &bridgeState{
		dirty:     map[string]graphEntity{},
		removed:   map[string]struct{}{},
		neighbors: map[string][]string{},
	}
}

// seedEntities loads a view snapshot as the client's initial full sync. The
// snapshot is consistent at one view sequence and the subscription delivers
// exactly the changes after it, so there is no gap and no duplicate between
// this seed and the deltas that follow.
func (b *bridgeState) seedEntities(snap graphview.Snapshot[graphEntity]) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for key, entry := range snap.Entries {
		b.dirty[key] = entry.Value
		b.neighbors[key] = entry.Value.Neighbors
	}
}

// applyEntityDeltas folds one coalesced delta batch into the pending state.
//
// Poison is deliberately NOT treated as removal: graphview heals a poisoned key
// on the next valid write, so holding last-known-good state beats dropping a
// boid out of the pane because one write failed to decode.
func (b *bridgeState) applyEntityDeltas(deltas []graphview.Delta[graphEntity]) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, d := range deltas {
		switch d.Op {
		case graphview.DeltaUpsert:
			delete(b.removed, d.Key)
			b.dirty[d.Key] = d.Value
			b.neighbors[d.Key] = d.Value.Neighbors
		case graphview.DeltaDelete:
			delete(b.dirty, d.Key)
			delete(b.neighbors, d.Key)
			b.removed[d.Key] = struct{}{}
		case graphview.DeltaPoison:
			// Keep the last known good value; heals on a newer valid write.
		}
	}
}

// flush drains coalesced state into a batch; nil when nothing changed. The
// first flush always carries the flock map (the initial sync); later ones
// carry it only when a changed entity changed the grouping.
//
// shortcut: flocks are regrouped per client at each changed flush (one pass
// over boids and edges), upgrade to one shared grouper on the entity view if
// profiles show this cost growing with connected clients.
func (b *bridgeState) flush() *graphBatch {
	b.mu.Lock()
	defer b.mu.Unlock()
	changed := len(b.dirty) > 0 || len(b.removed) > 0
	var flocks map[string]string
	if changed || b.flocks == nil {
		if next := groupFlocks(b.neighbors); b.flocks == nil || !maps.Equal(next, b.flocks) {
			flocks = next
			b.flocks = next
		}
	}
	if !changed && flocks == nil {
		return nil
	}
	batch := &graphBatch{Communities: flocks}
	for _, e := range b.dirty {
		batch.Entities = append(batch.Entities, e)
	}
	for id := range b.removed {
		batch.Removed = append(batch.Removed, id)
	}
	b.dirty = map[string]graphEntity{}
	b.removed = map[string]struct{}{}
	return batch
}

// minFlockSize is the smallest group that counts as a flock; singles and
// pairs stay neutral in the pane.
const minFlockSize = 3

// groupFlocks maps each boid in a flock to its flock's ID. A flock is a
// connected component of present boids, a neighbor link in either direction
// connecting its endpoints and a link to an absent boid connecting nothing.
// Each flock is named by its smallest member ID, so a flock whose membership
// is unchanged keeps its name. Never nil.
func groupFlocks(neighbors map[string][]string) map[string]string {
	parent := make(map[string]string, len(neighbors))
	for id := range neighbors {
		parent[id] = id
	}
	find := func(id string) string {
		for parent[id] != id {
			parent[id] = parent[parent[id]]
			id = parent[id]
		}
		return id
	}
	for id, ns := range neighbors {
		for _, n := range ns {
			if _, present := neighbors[n]; !present {
				continue
			}
			if a, b := find(id), find(n); a != b {
				parent[a] = b
			}
		}
	}
	members := map[string][]string{}
	for id := range neighbors {
		root := find(id)
		members[root] = append(members[root], id)
	}
	flocks := map[string]string{}
	for _, ms := range members {
		if len(ms) < minFlockSize {
			continue
		}
		name := slices.Min(ms)
		for _, m := range ms {
			flocks[m] = name
		}
	}
	return flocks
}

// isBoidKey filters ENTITY_STATES keys to boid entities.
func isBoidKey(key string) bool {
	return strings.Contains(key, ".flock.boid.")
}

// handleGraphStream serves GET <prefix>/graph/stream: an SSE stream of graph
// batches fed by the process-shared graph views. Each client attaches as a
// view subscriber rather than opening its own bucket watchers, so the
// JetStream consumer count does not grow with connected clients.
//
// The client receives a snapshot-derived initial sync, then the ~500ms flush
// loop coalesces per entity so browser traffic is bounded by flush rate, not
// dial rate.
func (s *Service) handleGraphStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	entityView := s.views.entityView()
	if entityView == nil {
		http.Error(w, "graph view unavailable", http.StatusServiceUnavailable)
		return
	}

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	state := newBridgeState()

	snap, sub, err := entityView.SnapshotAndSubscribe(ctx)
	if err != nil {
		http.Error(w, fmt.Sprintf("subscribe %s: %v", entityStatesBucket, err), http.StatusServiceUnavailable)
		return
	}
	defer sub.Unsubscribe()
	state.seedEntities(snap)

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	flusher.Flush()

	s.logger.Info("Graph stream client connected")
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			s.logger.Info("Graph stream client disconnected")
			return

		case deltas, open := <-sub.Deltas():
			if !open {
				// Fail closed: the view can no longer guarantee the projection
				// is current, so end the response rather than keep emitting the
				// last known state as though it were live. EventSource
				// reconnects and the next attach restarts the view.
				if err := sub.Err(); err != nil && !errors.Is(err, context.Canceled) {
					s.logger.Info("Graph stream ended; view no longer current",
						"error", err.Error())
				}
				return
			}
			state.applyEntityDeltas(deltas)

		case <-ticker.C:
			batch := state.flush()
			if batch == nil {
				continue
			}
			data, err := json.Marshal(batch)
			if err != nil {
				s.logger.Error("marshal graph batch", "error", err.Error())
				continue
			}
			if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
				return // client gone
			}
			flusher.Flush()
		}
	}
}
