package api

import (
	"encoding/json"
	"maps"
	"testing"

	"github.com/c360studio/semengine/pkg/graphview"
)

// Triple decoding is covered by graphstream_decode_test.go. These tests cover
// what bridgeState still owns after the graphview cutover: coalescing typed
// deltas into the per-client wire batch.

func entityUpsert(key string, x, y float64, neighbors ...string) graphview.Delta[graphEntity] {
	return graphview.Delta[graphEntity]{
		Op:    graphview.DeltaUpsert,
		Key:   key,
		Value: graphEntity{ID: key, X: x, Y: y, Neighbors: neighbors},
	}
}

// spec: flock-communities / Communities stream to the browser
func TestBridgeCoalescesLatestWins(t *testing.T) {
	b := newBridgeState()
	b.applyEntityDeltas([]graphview.Delta[graphEntity]{
		entityUpsert("boid.1", 1, 1),
		entityUpsert("boid.1", 2, 2, "boid.2"),
		entityUpsert("boid.2", 9, 9),
	})

	batch := b.flush()
	if batch == nil {
		t.Fatal("flush returned nil with dirty state")
	}
	if len(batch.Entities) != 2 {
		t.Fatalf("entities = %d, want 2 (coalesced)", len(batch.Entities))
	}
	byID := map[string]graphEntity{}
	for _, e := range batch.Entities {
		byID[e.ID] = e
	}
	if byID["boid.1"].X != 2 || len(byID["boid.1"].Neighbors) != 1 {
		t.Fatalf("boid.1 = %+v, want latest state", byID["boid.1"])
	}

	// Nothing new: flush is nil.
	if b.flush() != nil {
		t.Fatal("second flush not nil")
	}
}

func TestBridgeSeedFromSnapshotIsTheInitialSync(t *testing.T) {
	b := newBridgeState()
	b.seedEntities(graphview.Snapshot[graphEntity]{
		Entries: map[string]graphview.Entry[graphEntity]{
			"boid.1": {Value: graphEntity{ID: "boid.1", X: 1, Y: 2}},
			"boid.2": {Value: graphEntity{ID: "boid.2", X: 3, Y: 4}},
		},
	})

	batch := b.flush()
	if batch == nil || len(batch.Entities) != 2 {
		t.Fatalf("initial sync = %+v, want both snapshot entities", batch)
	}

	// A delta after the seed coalesces on top of it rather than duplicating.
	b.applyEntityDeltas([]graphview.Delta[graphEntity]{entityUpsert("boid.1", 9, 9)})
	batch = b.flush()
	if len(batch.Entities) != 1 || batch.Entities[0].X != 9 {
		t.Fatalf("post-seed delta = %+v, want only the changed entity", batch.Entities)
	}
}

// wireCommunities marshals a batch and reports whether it carries the
// communities key and what it decodes to, so the omitzero contract is checked
// on the bytes the browser receives.
func wireCommunities(t *testing.T, batch *graphBatch) (map[string]string, bool) {
	t.Helper()
	data, err := json.Marshal(batch)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	field, ok := raw["communities"]
	if !ok {
		return nil, false
	}
	var got map[string]string
	if err := json.Unmarshal(field, &got); err != nil {
		t.Fatalf("communities field %s: %v", field, err)
	}
	return got, true
}

// TestBridgeSendsFlocksOnSyncAndOnChange walks one client's history: the
// initial sync carries the map, a move that keeps every flock omits it, a
// bridging edge merges two flocks under the smaller ID, and losing every
// flock sends an empty map rather than nothing.
// spec: flock-communities / Communities stream to the browser
// spec: flock-communities / Flocks derive from applied neighbor relationships
func TestBridgeSendsFlocksOnSyncAndOnChange(t *testing.T) {
	b := newBridgeState()
	entry := func(id string, neighbors ...string) graphview.Entry[graphEntity] {
		return graphview.Entry[graphEntity]{Value: graphEntity{ID: id, Neighbors: neighbors}}
	}
	b.seedEntities(graphview.Snapshot[graphEntity]{Entries: map[string]graphview.Entry[graphEntity]{
		"a1": entry("a1", "a2"), "a2": entry("a2", "a3"), "a3": entry("a3", "a1"),
		"b1": entry("b1", "b2", "b3"), "b2": entry("b2"), "b3": entry("b3"),
		"z9": entry("z9"),
	}})

	got, ok := wireCommunities(t, b.flush())
	want := map[string]string{"a1": "a1", "a2": "a1", "a3": "a1", "b1": "b1", "b2": "b1", "b3": "b1"}
	if !ok || !maps.Equal(got, want) {
		t.Fatalf("initial sync communities = %v (present %v), want %v", got, ok, want)
	}

	// A move that leaves every neighbor list as it was: entities, no map.
	b.applyEntityDeltas([]graphview.Delta[graphEntity]{entityUpsert("a2", 5, 5, "a3")})
	batch := b.flush()
	if batch == nil || len(batch.Entities) != 1 {
		t.Fatalf("move batch = %+v, want the moved entity", batch)
	}
	if got, ok := wireCommunities(t, batch); ok {
		t.Fatalf("unchanged flocks resent: %v", got)
	}

	// One applied link joins the flocks under the smaller ID.
	b.applyEntityDeltas([]graphview.Delta[graphEntity]{entityUpsert("b3", 0, 0, "a3")})
	got, ok = wireCommunities(t, b.flush())
	want = map[string]string{"a1": "a1", "a2": "a1", "a3": "a1", "b1": "a1", "b2": "a1", "b3": "a1"}
	if !ok || !maps.Equal(got, want) {
		t.Fatalf("merged communities = %v (present %v), want %v", got, ok, want)
	}

	// Drop the bridge and break both triangles down to pairs: no flock left.
	b.applyEntityDeltas([]graphview.Delta[graphEntity]{
		entityUpsert("b3", 0, 0),
		{Op: graphview.DeltaDelete, Key: "a3"},
		{Op: graphview.DeltaDelete, Key: "b2"},
	})
	got, ok = wireCommunities(t, b.flush())
	if !ok || len(got) != 0 {
		t.Fatalf("after the last flock = %v (present %v), want an empty map on the wire", got, ok)
	}
}

// TestBridgeInitialSyncOfAnEmptyGraphCarriesAnEmptyMap pins the first flush:
// a client attached to a graph with no boids still hears "no flocks".
// spec: flock-communities / Communities stream to the browser
func TestBridgeInitialSyncOfAnEmptyGraphCarriesAnEmptyMap(t *testing.T) {
	b := newBridgeState()
	batch := b.flush()
	if batch == nil {
		t.Fatal("initial flush is nil")
	}
	if got, ok := wireCommunities(t, batch); !ok || len(got) != 0 {
		t.Fatalf("initial communities = %v (present %v), want {}", got, ok)
	}
	if b.flush() != nil {
		t.Fatal("second flush of an unchanged empty graph is not nil")
	}
}

func TestBridgeEntityRemoval(t *testing.T) {
	b := newBridgeState()
	b.applyEntityDeltas([]graphview.Delta[graphEntity]{entityUpsert("boid.3", 1, 2)})
	_ = b.flush()
	b.applyEntityDeltas([]graphview.Delta[graphEntity]{
		{Op: graphview.DeltaDelete, Key: "boid.3"},
	})
	batch := b.flush()
	if len(batch.Removed) != 1 || batch.Removed[0] != "boid.3" {
		t.Fatalf("removed = %v, want [boid.3]", batch.Removed)
	}
}

func TestBridgePoisonKeepsLastKnownGood(t *testing.T) {
	// graphview heals a poisoned key on the next valid write, so dropping the
	// boid out of the pane because one write failed to decode would be worse
	// than briefly showing its previous position.
	b := newBridgeState()
	b.applyEntityDeltas([]graphview.Delta[graphEntity]{entityUpsert("boid.4", 7, 8)})
	_ = b.flush()

	b.applyEntityDeltas([]graphview.Delta[graphEntity]{
		{Op: graphview.DeltaPoison, Key: "boid.4"},
	})
	if batch := b.flush(); batch != nil {
		t.Fatalf("poison produced a batch %+v, want no wire change", batch)
	}

	b.applyEntityDeltas([]graphview.Delta[graphEntity]{entityUpsert("boid.4", 1, 1)})
	batch := b.flush()
	if len(batch.Entities) != 1 || batch.Entities[0].X != 1 {
		t.Fatalf("healed entity = %+v, want the newer valid write", batch.Entities)
	}
}
