package sim

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
)

// fenceLog records the reclaim's external calls in order.
type fenceLog struct {
	mu     sync.Mutex
	events []string
}

func (l *fenceLog) add(e string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, e)
}

type fakeFencer struct{ log *fenceLog }

func (f *fakeFencer) Fence(_ context.Context, id uint32) error {
	f.log.add("fence " + strconv.FormatUint(uint64(id), 10))
	return nil
}

type fakeMarkers struct {
	log     *fenceLog
	ack     *jetstream.PubAck
	err     error
	subject string
	data    []byte
}

func (f *fakeMarkers) PublishToStreamWithAck(_ context.Context, subject string, data []byte) (*jetstream.PubAck, error) {
	f.log.add("publish " + subject)
	f.subject, f.data = subject, data
	return f.ack, f.err
}

// fakeApplied answers every appliedSequence request with reply/err and keeps
// the requests it saw.
type fakeApplied struct {
	mu       sync.Mutex
	reply    []byte
	err      error
	subjects []string
	bodies   []string
}

func (f *fakeApplied) RequestClassified(_ context.Context, subject string, data []byte, _ time.Duration) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.subjects = append(f.subjects, subject)
	f.bodies = append(f.bodies, string(data))
	return f.reply, f.err
}

const boid7 = "c360.semboids.sim.flock.boid.7"

// Correct: the publisher is fenced before the marker is published, the marker
// is identity-only and goes to the boid's ENTITY stream subject, and the
// reclaim is held at the stream sequence the ack reported. Wrong: publishing
// the marker before the fence, or recording any other sequence.
//
// spec: boid-lifecycle / Reclamation waits until no queued snapshot can recreate the boid
func TestFenceReclaimFencesThenPublishesMarker(t *testing.T) {
	log := &fenceLog{}
	markers := &fakeMarkers{log: log, ack: &jetstream.PubAck{Stream: "ENTITY", Sequence: 10}}
	c := &Component{logger: slog.Default(), fencer: &fakeFencer{log: log}, markers: markers, reclaims: newReclaimQueue()}

	c.fenceReclaim(context.Background(), 7, boid7)

	if len(log.events) != 2 || log.events[0] != "fence 7" || log.events[1] != "publish entity.boid.fence" {
		t.Fatalf("calls = %v, want [fence 7, publish entity.boid.fence]", log.events)
	}
	var wire struct {
		Payload map[string]any `json:"payload"`
	}
	if err := json.Unmarshal(markers.data, &wire); err != nil {
		t.Fatalf("decode marker: %v", err)
	}
	if wire.Payload["entity_id"] != boid7 || wire.Payload["token"] == "" {
		t.Fatalf("marker payload = %v, want entity_id %s and a token", wire.Payload, boid7)
	}
	for _, physics := range []string{"boid", "x", "y", "vx", "vy", "neighbors"} {
		if _, ok := wire.Payload[physics]; ok {
			t.Fatalf("marker payload carries %q: %v", physics, wire.Payload)
		}
	}
	got := c.reclaims.list()
	if len(got) != 1 || got[0] != (pendingReclaim{entityID: boid7, stream: "ENTITY", seq: 10}) {
		t.Fatalf("pending = %+v, want one (boid 7, ENTITY, 10)", got)
	}
}

// Correct: each reply decides one boid — only reached:true releases it to the
// fenced delete, with the request naming the boid, the marker's stream and F
// = 10 exactly; not reached, a read error, an undecodable reply and a failed
// marker publish (seq 0, never asked about) all hold it. Wrong: releasing on
// error or on absence, or asking about F-1 or F+1. The generation comparison
// and "applied 9 holds, 10 and 11 release" are graph-ingest's answer
// (semengine processor/graph-ingest/applied_sequence.go); the integration
// qualifier exercises them.
//
// spec: boid-lifecycle / Reclamation waits until no queued snapshot can recreate the boid
func TestPollReclaimsReleasesOnlyWhenReached(t *testing.T) {
	const wantBody = `{"entity_id":"c360.semboids.sim.flock.boid.7","stream":"ENTITY","sequence":10}`
	cases := []struct {
		name        string
		pending     pendingReclaim
		reply       string
		err         error
		wantAsked   bool
		wantDeleted bool
	}{
		{"reached releases", pendingReclaim{boid7, "ENTITY", 10}, `{"reached":true}`, nil, true, true},
		{"not reached holds", pendingReclaim{boid7, "ENTITY", 10}, `{"reached":false}`, nil, true, false},
		{"read error holds", pendingReclaim{boid7, "ENTITY", 10}, "", errors.New("no responders"), true, false},
		{"bad reply holds", pendingReclaim{boid7, "ENTITY", 10}, `not json`, nil, true, false},
		{"unpublished marker holds unasked", pendingReclaim{boid7, "", 0}, `{"reached":true}`, nil, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			applied := &fakeApplied{reply: []byte(tc.reply), err: tc.err}
			reclaimer := &fakeReclaimer{revision: 42}
			c := &Component{
				logger: slog.Default(), applied: applied, reclaimer: reclaimer,
				reclaims: newReclaimQueue(), drainPool: newDrainPool(1),
			}
			c.reclaims.add(tc.pending)

			c.pollReclaims(context.Background())
			c.drainPool.wait()

			if asked := len(applied.bodies) > 0; asked != tc.wantAsked {
				t.Fatalf("asked = %v, want %v", asked, tc.wantAsked)
			}
			if tc.wantAsked {
				if applied.subjects[0] != "graph.ingest.query.appliedSequence" || applied.bodies[0] != wantBody {
					t.Fatalf("request = %s %s, want graph.ingest.query.appliedSequence %s",
						applied.subjects[0], applied.bodies[0], wantBody)
				}
			}
			deleted := len(reclaimer.deleted) == 1 && reclaimer.deleted[0].EntityID == boid7
			if deleted != tc.wantDeleted || len(reclaimer.deleted) > 1 {
				t.Fatalf("deletes = %+v, want deleted=%v", reclaimer.deleted, tc.wantDeleted)
			}
			if held := len(c.reclaims.list()) == 1; held == tc.wantDeleted {
				t.Fatalf("pending = %+v after poll, want held=%v", c.reclaims.list(), !tc.wantDeleted)
			}
		})
	}
}

// Correct: a failed marker publish still records the boid as pending (gauged,
// never released). Wrong: dropping it, or releasing it to the delete.
//
// spec: boid-lifecycle / Reclamation waits until no queued snapshot can recreate the boid
func TestFenceReclaimHoldsOnMarkerPublishError(t *testing.T) {
	log := &fenceLog{}
	markers := &fakeMarkers{log: log, err: errors.New("stream unavailable")}
	c := &Component{logger: slog.Default(), fencer: &fakeFencer{log: log}, markers: markers, reclaims: newReclaimQueue()}

	c.fenceReclaim(context.Background(), 7, boid7)

	got := c.reclaims.list()
	if len(got) != 1 || got[0] != (pendingReclaim{entityID: boid7}) {
		t.Fatalf("pending = %+v, want boid 7 held with no fence sequence", got)
	}
}
