package natstest

import (
	"regexp"
	"testing"
)

// spec: migration-qualification / Integration tests own their NATS broker fixture
func TestImageIsDigestPinned(t *testing.T) {
	// A tag alone can be re-pointed upstream; only a sha256 digest fixes the broker under test.
	pinned := regexp.MustCompile(`^nats:[^@\s]+@sha256:[0-9a-f]{64}$`)
	if got := image(); !pinned.MatchString(got) {
		t.Fatalf("nats-image = %q, want nats:<tag>@sha256:<64 hex>", got)
	}
}
