package boidgraph

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/payloadregistry"
	"github.com/c360studio/semengine/vocabulary"
)

const (
	// FenceSubject is where a reclaim fence marker is published: under
	// graph-ingest's `entity.>` input, so it rides the boid's ENTITY stream and,
	// keyed by entity ID, the boid's lane behind every snapshot published
	// before it (add-cull-fence D2).
	FenceSubject = "entity.boid.fence"
	// FencePredicate carries the marker's one fact: a token unique to the cull.
	FencePredicate = "flock.reclaim.fence"
)

// FenceMarker is the identity-only Graphable a reclaim publishes after the
// publisher has stopped carrying the boid. It holds the entity ID and a
// per-cull token and nothing else — no position, velocity, neighbor or
// lifecycle fact — so it needs no earlier snapshot and adds none.
type FenceMarker struct {
	Entity     string    `json:"entity_id"`
	Token      string    `json:"token"`
	ObservedAt time.Time `json:"observed_at"`
}

// EntityID returns the fenced boid's entity ID.
func (f *FenceMarker) EntityID() string { return f.Entity }

// Triples returns the one reclaim-fence fact. Its source is the snapshot
// source: the neighbor reconcile replaces only the neighbor group, so the
// fence fact is never touched by it.
func (f *FenceMarker) Triples() []message.Triple {
	return []message.Triple{{
		Subject:    f.Entity,
		Predicate:  FencePredicate,
		Object:     f.Token,
		Source:     SnapshotSource,
		Timestamp:  f.ObservedAt,
		Confidence: 1.0,
	}}
}

// Schema returns the payload type identifier (boids.fence.v1).
func (f *FenceMarker) Schema() message.Type {
	return message.Type{Domain: "boids", Category: "fence", Version: "v1"}
}

// Validate checks the marker names a boid and carries a token.
func (f *FenceMarker) Validate() error {
	if f.Entity == "" {
		return fmt.Errorf("entity_id is required")
	}
	if f.Token == "" {
		return fmt.Errorf("token is required")
	}
	return nil
}

// MarshalJSON serializes the marker (alias avoids marshal recursion).
func (f *FenceMarker) MarshalJSON() ([]byte, error) {
	type alias FenceMarker
	return json.Marshal((*alias)(f))
}

// UnmarshalJSON deserializes the marker (alias avoids unmarshal recursion).
func (f *FenceMarker) UnmarshalJSON(data []byte) error {
	type alias FenceMarker
	return json.Unmarshal(data, (*alias)(f))
}

// MarshalFenceMarker renders the BaseMessage-wrapped marker bytes for one cull.
func MarshalFenceMarker(entityID, token string, at time.Time) ([]byte, error) {
	m := &FenceMarker{Entity: entityID, Token: token, ObservedAt: at}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return json.Marshal(message.NewBaseMessage(m.Schema(), m, SnapshotSource))
}

func buildFenceMarker(fields map[string]any) (any, error) {
	raw, err := json.Marshal(fields)
	if err != nil {
		return nil, fmt.Errorf("re-marshal fence marker fields: %w", err)
	}
	m := &FenceMarker{}
	if err := json.Unmarshal(raw, m); err != nil {
		return nil, fmt.Errorf("unmarshal fence marker: %w", err)
	}
	if err := m.Validate(); err != nil {
		return nil, fmt.Errorf("validate fence marker: %w", err)
	}
	return m, nil
}

func registerFenceMarker(reg *payloadregistry.Registry) error {
	return reg.Register(&payloadregistry.Registration{
		Domain:          "boids",
		Category:        "fence",
		Version:         "v1",
		IndexingProfile: vocabulary.IndexingProfileControl,
		Description:     "Reclaim fence marker: one per-cull token on a culled boid, no physics facts",
		Factory:         func() any { return &FenceMarker{} },
		Builder:         buildFenceMarker,
		Example: map[string]any{
			"entity_id": "c360.semboids.sim.flock.boid.7",
			"token":     "1733240000000000000",
		},
	})
}
