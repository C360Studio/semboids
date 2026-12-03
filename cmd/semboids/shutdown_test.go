package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// spec: migration-qualification / The host owns substrate work it starts on SemEngine
func TestEarlyExitReleasesTheProfilerPort(t *testing.T) {
	// The only test that calls run: parseCLI defines its flags on the global set.
	l, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	args := os.Args
	t.Cleanup(func() { os.Args = args })
	missing := filepath.Join(t.TempDir(), "absent.json")
	os.Args = []string{"semboids", "--pprof", "--debug-port", strconv.Itoa(port), "--config", missing}

	// A config read failure returns before NATS is dialed.
	if err := run(); err == nil || !strings.Contains(err.Error(), "load config") {
		t.Fatalf("run = %v, want a load config error", err)
	}
	rebound, err := net.Listen("tcp", ":"+strconv.Itoa(port))
	if err != nil {
		t.Fatalf("profiler port %d still held after run returned: %v", port, err)
	}
	_ = rebound.Close()
}

type failingCloser struct{ err error }

func (c failingCloser) Close(context.Context) error { return c.err }

// spec: migration-qualification / The host owns substrate work it starts on SemEngine
func TestCloseNATSLogsNATSAndCause(t *testing.T) {
	var logs bytes.Buffer
	original := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(original)

	closeNATS(failingCloser{err: errors.New("drain timed out")})

	got := logs.String()
	for _, want := range []string{"level=WARN", `component="NATS client"`, `error="drain timed out"`} {
		if !strings.Contains(got, want) {
			t.Errorf("log %q lacks %s", got, want)
		}
	}
}
