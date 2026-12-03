//go:build integration

package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/c360studio/semboids/internal/boidgraph"
	"github.com/c360studio/semboids/internal/natstest"
	"github.com/c360studio/semboids/internal/payloads"
	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/payloadregistry"
	"github.com/c360studio/semengine/pkg/projection"
	graphingest "github.com/c360studio/semengine/processor/graph-ingest"
	"github.com/c360studio/semengine/service"
	"github.com/c360studio/semengine/types"
	"github.com/c360studio/semengine/vocabulary"
)

// TestFlocksFromGraphIngestOutput replaces the LPA spike that #24 set aside:
// two fully connected 4-boid clusters with no cross links are written through
// real graph-ingest, and the graph stream must group them into two flocks
// named by their smallest members, read back from the SSE wire.
// spec: flock-communities / Flocks derive from applied neighbor relationships
func TestFlocksFromGraphIngestOutput(t *testing.T) {
	nc := natstest.New(t)
	natstest.CreateStream(t, nc, "ENTITY", "entity.>")
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	payloadReg := payloadregistry.New()
	if err := payloads.Register(payloadReg); err != nil {
		t.Fatalf("register payloads: %v", err)
	}
	registry := component.NewRegistry()
	if err := graphingest.Register(registry); err != nil {
		t.Fatalf("register graph-ingest: %v", err)
	}
	raw, _ := json.Marshal(map[string]any{"ports": map[string]any{
		"inputs": []map[string]any{
			{"name": "entity_stream", "config": map[string]any{"kind": "jetstream", "stream_name": "ENTITY", "subjects": []any{"entity.>"}}},
			{"name": "graph_mutations", "required": true, "config": map[string]any{"kind": "nats-request", "subject": "graph.mutation.>", "interface": map[string]any{"type": "semengine.graph.mutation", "version": "v1"}}},
		},
		"outputs": []map[string]any{
			{"name": "entity_states", "config": map[string]any{"kind": "kv-write", "bucket": "ENTITY_STATES"}},
		},
	}})
	inst, err := registry.CreateComponent("graph-ingest-t", types.ComponentConfig{
		Type: types.ComponentTypeProcessor, Name: "graph-ingest", Enabled: true, Config: raw,
	}, component.Dependencies{
		NATSClient: nc, Logger: slog.Default(),
		Platform:        types.PlatformMeta{Org: "c360", Platform: "semboids"},
		PayloadRegistry: payloadReg,
	}, nil)
	if err != nil {
		t.Fatalf("create graph-ingest: %v", err)
	}
	ingest, ok := component.AsLifecycleComponent(inst)
	if !ok {
		t.Fatal("graph-ingest is not a lifecycle component")
	}
	if err := ingest.Initialize(); err != nil {
		t.Fatalf("initialize graph-ingest: %v", err)
	}
	if err := ingest.Start(ctx); err != nil {
		t.Fatalf("start graph-ingest: %v", err)
	}
	t.Cleanup(func() { _ = ingest.Stop(testStopContext(t)) })

	// Strict-create boids carrying position and neighbor facts. The contract is
	// test-local: production writes neighbors only through the reconcile group.
	vocabulary.Register("flock.position.x",
		vocabulary.WithDescription("Boid x position at snapshot time (test fixture)"),
		vocabulary.WithDataType(vocabulary.DataTypeFloat))
	mutations, err := projection.NewMutationClient(projection.MutationClientConfig{
		NATS: nc,
		Contracts: []projection.Contract{{
			Name:            "flock-fixture",
			EntityPattern:   boidgraph.BoidEntityIDPattern,
			BirthPredicates: []string{"flock.position.x", boidgraph.NeighborPredicate},
		}},
	})
	if err != nil {
		t.Fatalf("build mutation client: %v", err)
	}
	boid := func(n int) string { return fmt.Sprintf("c360.semboids.sim.flock.boid.%d", n) }
	for _, cluster := range [][]int{{0, 1, 2, 3}, {4, 5, 6, 7}} {
		for _, m := range cluster {
			now := time.Now()
			mk := func(predicate string, object any) message.Triple {
				return message.Triple{Subject: boid(m), Predicate: predicate, Object: object,
					Source: "flock-fixture", Timestamp: now, Confidence: 1.0}
			}
			triples := []message.Triple{mk("flock.position.x", float64(100*m))}
			for _, other := range cluster {
				if other != m {
					triples = append(triples, mk(boidgraph.NeighborPredicate, boid(other)))
				}
			}
			if _, err := mutations.Create(ctx, projection.CreateMutation{
				Contract: "flock-fixture",
				Entity: &graph.EntityState{
					ID:          boid(m),
					MessageType: message.Type{Domain: "boids", Category: "boid", Version: "v1"},
				},
				Triples: triples,
				Metadata: projection.MutationMetadata{
					RequestID: fmt.Sprintf("flock-create-%d", m), Source: "flock-fixture", Timestamp: now,
				},
			}); err != nil {
				t.Fatalf("create boid %d: %v", m, err)
			}
		}
	}

	svc, err := New(nil, &service.Dependencies{NATSClient: nc, ComponentRegistry: component.NewRegistry()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	s := svc.(*Service)
	if err := s.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = s.Stop(testStopContext(t)) })
	if err := waitEntityView(t, s, 30*time.Second).WaitCaughtUp(ctx); err != nil {
		t.Fatalf("entity view not caught up: %v", err)
	}
	mux := http.NewServeMux()
	s.RegisterHTTPHandlers("/boids", mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	c := (&streamFixture{nc: nc, svc: s, srv: srv}).connect(ctx, t)

	want := map[string]string{}
	for m := range 8 {
		want[boid(m)] = boid(m / 4 * 4)
	}
	var last map[string]string
	deadline := time.After(60 * time.Second)
	for {
		select {
		case b := <-c.batches:
			if b.Communities != nil {
				last = b.Communities
			}
			if maps.Equal(last, want) {
				return
			}
		case <-deadline:
			t.Fatalf("flocks never matched the two clusters; last map %v, want %v", last, want)
		}
	}
}
