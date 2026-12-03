// Package natstest starts a disposable NATS broker for SemBoids integration
// tests. SemEngine ships no test broker, so the fixture is consumer-owned
// (#21); it depends only on the production natsclient and testcontainers.
package natstest

import (
	"context"
	_ "embed" // nats-image is the one spelling of the broker image; CI pre-pulls it too.
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semstreams/natsclient"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

//go:embed nats-image
var imageLine string

const (
	clientPort    = "4222/tcp"
	clientTimeout = 10 * time.Second
	startBudget   = 60 * time.Second
	cleanupBudget = 15 * time.Second

	// Bounds every fixture stream declares, so a runaway test fails loudly
	// instead of filling the broker.
	streamMaxAge   = time.Hour
	streamMaxBytes = 64 << 20
)

func image() string { return strings.TrimSpace(imageLine) }

// New starts a JetStream-enabled NATS container from the pinned image and
// returns a connected production client. Cleanup closes the client before it
// terminates the container.
//
// shortcut: one container per test with Docker-picked host ports and no retry
// on the macOS Docker Desktop port loss SemEngine documents; upgrade to a
// shared per-package broker or a free-port retry when a port-loss flake is filed.
func New(t testing.TB) *natsclient.Client {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), startBudget)
	defer cancel()

	c, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        image(),
			ExposedPorts: []string{clientPort},
			Cmd:          []string{"--port", "4222", "--js"},
			WaitingFor:   wait.ForLog("Server is ready").WithStartupTimeout(startBudget),
		},
		Started: true,
	})
	if c != nil {
		t.Cleanup(func() {
			stopCtx, stopCancel := context.WithTimeout(context.Background(), cleanupBudget)
			defer stopCancel()
			if err := c.Terminate(stopCtx); err != nil {
				t.Errorf("natstest: terminate container: %v", err)
			}
		})
	}
	if err != nil {
		t.Fatalf("natstest: start %s: %v", image(), err)
	}

	host, err := c.Host(ctx)
	if err != nil {
		t.Fatalf("natstest: container host: %v", err)
	}
	port, err := c.MappedPort(ctx, clientPort)
	if err != nil {
		t.Fatalf("natstest: mapped port %s: %v", clientPort, err)
	}

	client, err := natsclient.NewClient("nats://"+host+":"+port.Port(),
		natsclient.WithTimeout(clientTimeout),
		natsclient.WithMaxReconnects(0),
		natsclient.WithHealthInterval(0),
	)
	if err != nil {
		t.Fatalf("natstest: create client: %v", err)
	}
	// Registered after the container's cleanup, so it runs first.
	t.Cleanup(func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), cleanupBudget)
		defer closeCancel()
		if err := client.Close(closeCtx); err != nil {
			t.Errorf("natstest: close client: %v", err)
		}
	})
	if err := client.Connect(ctx); err != nil {
		t.Fatalf("natstest: connect: %v", err)
	}
	if err := client.WaitForConnection(ctx); err != nil {
		t.Fatalf("natstest: connection not ready: %v", err)
	}
	return client
}

// CreateStream creates (or returns) a bounded JetStream stream on the broker.
func CreateStream(t testing.TB, c *natsclient.Client, name string, subjects ...string) jetstream.Stream {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), clientTimeout)
	defer cancel()
	s, err := c.EnsureStream(ctx, jetstream.StreamConfig{
		Name:     name,
		Subjects: subjects,
		MaxAge:   streamMaxAge,
		MaxBytes: streamMaxBytes,
		Discard:  jetstream.DiscardOld,
	})
	if err != nil {
		t.Fatalf("natstest: create stream %s: %v", name, err)
	}
	return s
}
