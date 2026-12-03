//go:build integration

package natstest

import (
	"context"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
)

// spec: migration-qualification / Integration tests own their NATS broker fixture
func TestNewServesJetStreamAndBoundedStreams(t *testing.T) {
	c := New(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	js, err := c.JetStream()
	if err != nil {
		t.Fatalf("jetstream: %v", err)
	}
	if _, err := js.AccountInfo(ctx); err != nil {
		t.Fatalf("jetstream not reachable: %v", err)
	}

	info, err := CreateStream(t, c, "BOUNDS", "bounds.>").Info(ctx)
	if err != nil {
		t.Fatalf("stream info: %v", err)
	}
	cfg := info.Config
	// Expected values are the design's literals: 1 h, 64 MiB (67108864 bytes), discard-old.
	if cfg.MaxAge != time.Hour {
		t.Errorf("MaxAge = %v, want 1h", cfg.MaxAge)
	}
	if cfg.MaxBytes != 67108864 {
		t.Errorf("MaxBytes = %d, want 67108864", cfg.MaxBytes)
	}
	if cfg.Discard != jetstream.DiscardOld {
		t.Errorf("Discard = %v, want DiscardOld", cfg.Discard)
	}
	if len(cfg.Subjects) != 1 || cfg.Subjects[0] != "bounds.>" {
		t.Errorf("Subjects = %v, want [bounds.>]", cfg.Subjects)
	}
}
