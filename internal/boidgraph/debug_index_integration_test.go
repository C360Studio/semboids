//go:build integration

package boidgraph_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/c360studio/semboids/internal/natstest"
	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/payloadregistry"
	graphclustering "github.com/c360studio/semengine/processor/graph-clustering"
	graphindex "github.com/c360studio/semengine/processor/graph-index"
	graphingest "github.com/c360studio/semengine/processor/graph-ingest"
	"github.com/c360studio/semengine/types"

	"github.com/c360studio/semboids/internal/payloads"
)

// TestDebugDumpOutgoingIndex is a diagnostic (not a spec assertion): publish
// the two disjoint clusters and dump what graph-index actually writes.
// spec: graph-snapshots / Neighbor sets replace on each snapshot
func TestDebugDumpOutgoingIndex(t *testing.T) {
	t.Skip("port: SemEngine alpha.10 refuses this graph-clustering config; graph-clustering leaves the flow in #27")
	nc := natstest.New(t)
	natstest.CreateStream(t, nc, "ENTITY", "entity.>")
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	payloadReg := payloadregistry.New()
	if err := payloads.Register(payloadReg); err != nil {
		t.Fatalf("register payloads: %v", err)
	}
	registry := component.NewRegistry()
	_ = graphingest.Register(registry)
	_ = graphindex.Register(registry)
	_ = graphclustering.Register(registry)
	deps := component.Dependencies{
		NATSClient: nc, Logger: slog.Default(),
		Platform:        types.PlatformMeta{Org: "c360", Platform: "semboids"},
		PayloadRegistry: payloadReg,
	}

	startComponent(t, ctx, registry, deps, "gi", "graph-ingest", map[string]any{
		"ports": map[string]any{
			"inputs": []map[string]any{
				{"name": "entity_stream", "config": map[string]any{"kind": "jetstream", "stream_name": "ENTITY", "subjects": []any{"entity.>"}}},
				{"name": "graph_mutations", "required": true, "config": map[string]any{"kind": "nats-request", "subject": "graph.mutation.>", "interface": map[string]any{"type": "semengine.graph.mutation", "version": "v1"}}},
			},
			"outputs": []map[string]any{{"name": "entity_states", "config": map[string]any{"kind": "kv-write", "bucket": "ENTITY_STATES"}}},
		},
	})
	startComponent(t, ctx, registry, deps, "gx", "graph-index", map[string]any{
		"ports": map[string]any{
			"inputs": []map[string]any{{"name": "entity_watch", "config": map[string]any{"kind": "kv-watch", "bucket": "ENTITY_STATES"}}},
			"outputs": []map[string]any{
				{"name": "outgoing_index", "config": map[string]any{"kind": "kv-write", "bucket": "OUTGOING_INDEX"}},
				{"name": "incoming_index", "config": map[string]any{"kind": "kv-write", "bucket": "INCOMING_INDEX"}},
				{"name": "alias_index", "config": map[string]any{"kind": "kv-write", "bucket": "ALIAS_INDEX"}},
				{"name": "predicate_index", "config": map[string]any{"kind": "kv-write", "bucket": "PREDICATE_INDEX"}},
			},
		},
	})

	startComponent(t, ctx, registry, deps, "gc", "graph-clustering", map[string]any{
		"detection_interval": "2s",
		"batch_size":         1,
		"min_community_size": 3,
		"enable_llm":         false,
		"ports": map[string]any{
			"inputs": []map[string]any{
				{"name": "entity_watch", "config": map[string]any{"kind": "kv-watch", "bucket": "ENTITY_STATES"}},
				{"name": "entity_states", "config": map[string]any{"kind": "kv-read", "bucket": "ENTITY_STATES"}},
				{"name": "outgoing_index", "config": map[string]any{"kind": "kv-read", "bucket": "OUTGOING_INDEX"}},
				{"name": "incoming_index", "config": map[string]any{"kind": "kv-read", "bucket": "INCOMING_INDEX"}},
			},
			"outputs": []map[string]any{
				{"name": "graph_mutations", "required": true, "config": map[string]any{"kind": "nats-request", "subject": "graph.mutation.>", "interface": map[string]any{"type": "semengine.graph.mutation", "version": "v1"}}},
				{"name": "communities", "config": map[string]any{"kind": "kv-write", "bucket": "COMMUNITY_INDEX"}},
			},
		},
	})

	publishTwoClusters(t, ctx, nc)

	bucket, err := nc.WaitForBucket(ctx, "OUTGOING_INDEX", 30*time.Second)
	if err != nil {
		t.Fatalf("OUTGOING_INDEX: %v", err)
	}
	time.Sleep(8 * time.Second) // let indexing + two detection runs settle
	keys, _ := bucket.Keys(ctx)
	t.Logf("OUTGOING_INDEX keys (%d):", len(keys))
	for _, k := range keys {
		entry, err := bucket.Get(ctx, k)
		if err != nil {
			continue
		}
		t.Logf("  %s = %s", k, truncate(string(entry.Value()), 400))
	}

	// Is ENTITY_STATES polluted with community entities after detection?
	es, err := nc.WaitForBucket(ctx, "ENTITY_STATES", 10*time.Second)
	if err == nil {
		esKeys, _ := es.Keys(ctx)
		t.Logf("ENTITY_STATES keys (%d): %v", len(esKeys), esKeys)
		for _, k := range []string{boidID(0), boidID(4)} {
			if entry, err := es.Get(ctx, k); err == nil {
				t.Logf("ENTITY %s = %s", k, truncate(string(entry.Value()), 900))
			}
		}
	}

	// Incoming index — the other half of LPA adjacency.
	if inc, err := nc.WaitForBucket(ctx, "INCOMING_INDEX", 10*time.Second); err == nil {
		incKeys, _ := inc.Keys(ctx)
		t.Logf("INCOMING_INDEX keys (%d):", len(incKeys))
		for _, k := range incKeys {
			if entry, err := inc.Get(ctx, k); err == nil {
				t.Logf("  %s = %s", k, truncate(string(entry.Value()), 400))
			}
		}
	}

	// Raw COMMUNITY_INDEX entries: keys + full values. Poll until populated.
	ci, err := nc.WaitForBucket(ctx, "COMMUNITY_INDEX", 20*time.Second)
	if err != nil {
		t.Fatalf("COMMUNITY_INDEX: %v", err)
	}
	deadline := time.After(45 * time.Second)
	for {
		ciKeys, _ := ci.Keys(ctx)
		if len(ciKeys) > 0 {
			t.Logf("COMMUNITY_INDEX keys (%d):", len(ciKeys))
			for _, k := range ciKeys {
				entry, err := ci.Get(ctx, k)
				if err != nil {
					continue
				}
				t.Logf("  %s = %s", k, truncate(string(entry.Value()), 600))
			}
			return
		}
		select {
		case <-deadline:
			t.Log("COMMUNITY_INDEX never populated")
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
