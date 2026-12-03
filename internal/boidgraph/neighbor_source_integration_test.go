//go:build integration

package boidgraph_test

import (
	"context"
	"encoding/json"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/projection"

	"github.com/c360studio/semboids/internal/boidgraph"
)

// TestNeighborReconcileIsScopedToTheSnapshotSource writes boid 0's neighbors
// through the snapshot lane, then reconciles the neighbor group against real
// graph-ingest. Under the snapshot source the reconcile shrinks the set and
// then empties it; under any other source it succeeds and removes nothing.
// The mismatched case is the silent failure #26 guards against, and it proves
// the read-back below would catch a clear that names the wrong source.
// spec: graph-snapshots / Neighbor sets replace on each snapshot
func TestNeighborReconcileIsScopedToTheSnapshotSource(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	g := newMigrationGraph(t, ctx)

	id := func(n uint32) string { return boidgraph.BoidEntityID("c360", "semboids", n) }
	boid0 := id(0)

	// neighbors returns boid 0's stored flock.neighbor.of objects, sorted. A
	// failed read is an error, never an empty set: an empty set is what the
	// clear must produce, so a read error read as empty would pass it.
	neighbors := func() ([]string, error) {
		exact, err := g.mutations.ReadAuthoritative(ctx, boid0)
		if err != nil {
			return nil, err
		}
		var out []string
		for _, tr := range exact.Entity.Triples {
			if tr.Predicate == boidgraph.NeighborPredicate {
				out = append(out, tr.Object.(string))
			}
		}
		sort.Strings(out)
		return out, nil
	}
	// waitNeighbors polls for a stream arrival, retrying failed reads within
	// eventuallyGraph's deadline.
	waitNeighbors := func(reason string, want []string) {
		t.Helper()
		eventuallyGraph(t, ctx, reason, func() bool {
			got, err := neighbors()
			return err == nil && reflect.DeepEqual(got, want)
		})
	}
	// readNeighbors is the immediate read after a reconcile, which commits
	// before it returns: the read must succeed before its set is compared.
	readNeighbors := func(after string) []string {
		t.Helper()
		got, err := neighbors()
		if err != nil {
			t.Fatalf("read after %s: %v", after, err)
		}
		return got
	}
	// publish writes boid 0 through the stream lane, as the publisher does.
	publish := func(ns []uint32) {
		t.Helper()
		e := &boidgraph.Entity{
			Boid:  boidgraph.BoidState{ID: 0, Neighbors: ns},
			OrgID: "c360", Platform: "semboids", Tick: 1, ObservedAt: time.Now(),
		}
		data, err := json.Marshal(message.NewBaseMessage(e.Schema(), e, boidgraph.SnapshotSource))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := g.client.PublishToStreamWithAck(ctx, boidgraph.IngestSubject, data); err != nil {
			t.Fatal(err)
		}
	}
	reconcile := func(source string, desired ...string) {
		t.Helper()
		at := time.Now()
		triples := make([]message.Triple, 0, len(desired))
		for _, object := range desired {
			triples = append(triples, message.Triple{
				Subject: boid0, Predicate: boidgraph.NeighborPredicate, Object: object, Confidence: 1.0,
			})
		}
		if _, err := g.mutations.Reconcile(ctx, projection.ReconcileMutation{
			Contract: boidgraph.NeighborContractName,
			Group:    boidgraph.NeighborGroup,
			EntityID: boid0,
			Desired:  triples,
			Metadata: projection.MutationMetadata{Source: source, Timestamp: at},
		}); err != nil {
			t.Fatalf("reconcile under %q to %v: %v", source, desired, err)
		}
	}

	publish([]uint32{1, 2, 3})
	waitNeighbors("snapshot lands", []string{id(1), id(2), id(3)})

	// The reconcile commits before it returns, so each read-back is immediate.
	reconcile("semboids-sim", id(1))
	if got, want := readNeighbors("reconcile to {1}"), []string{id(1)}; !reflect.DeepEqual(got, want) {
		t.Fatalf("after reconcile to {1}: %v, want %v", got, want)
	}
	reconcile("semboids-sim")
	if got := readNeighbors("reconcile to empty"); len(got) != 0 {
		t.Fatalf("after reconcile to empty: %v, want none", got)
	}

	// The silent case: a clear under another source returns no error and
	// leaves every edge the snapshot wrote.
	publish([]uint32{1, 2, 3})
	waitNeighbors("snapshot lands again", []string{id(1), id(2), id(3)})
	reconcile("semboids-other")
	if got, want := readNeighbors("a clear under another source"), []string{id(1), id(2), id(3)}; !reflect.DeepEqual(got, want) {
		t.Fatalf("after a clear under another source: %v, want %v untouched", got, want)
	}
}
