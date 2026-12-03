// Package payloads is the binary's one list of payload types. SemEngine has no
// payload aggregator ("each consumer registers per package"), so SemBoids names
// each package it reads here; main and the integration fixtures share it.
package payloads

import (
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/payloadregistry"
	"github.com/c360studio/semengine/pkg/lifecycle"

	"github.com/c360studio/semboids/internal/boidgraph"
	"github.com/c360studio/semboids/internal/zone"
)

// Register adds every payload type SemBoids reads to reg.
func Register(reg *payloadregistry.Registry) error {
	for _, register := range []func(*payloadregistry.Registry) error{
		message.RegisterPayloads,   // core.json.v1: rule inputs and generic payloads
		lifecycle.RegisterPayloads, // lifecycle.harness.v1: boids are lifecycle participants
		zone.RegisterPayloads,      // boids.zone.v1
		boidgraph.RegisterPayloads, // boids.boid.v1, boids.fence.v1
	} {
		if err := register(reg); err != nil {
			return err
		}
	}
	return nil
}
