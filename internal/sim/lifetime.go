package sim

import "sync"

// keyGate is the slice of boidgraph.Publisher that holds a boid ID's graph
// key closed to every boid on that ID while an earlier boid's reclaim is open.
type keyGate interface {
	CloseKey(id uint32)
	OpenKey(id uint32)
}

// keyLifetime is one observed cull's claim on a boid key: one physics
// removal, one fence marker and one delete (add-cull-fence D5).
type keyLifetime struct {
	gen          uint64
	deleteDone   bool // the reclaim's delete returned success or not-found
	watchDeleted bool // the ordered ENTITY_STATES watch delivered the key's delete
}

// keyLifetimes is the per-key reclaim lifetime registry. It replaces the cull
// watcher's process-long seen set: repeated culled updates in one lifetime
// are one reclaim, and the key opens for a later boid on the same ID only
// when the delete worker has finished and the watch has delivered the delete,
// in either order. Its zero value is ready to use.
type keyLifetimes struct {
	mu   sync.Mutex
	next uint64
	open map[uint32]*keyLifetime
	// parked holds fresh spawns handed a key whose lifetime is open; released
	// holds those whose Create was re-staged when it ended, so the creator
	// treats them as successors.
	parked   map[uint32]bool
	released map[uint32]bool
}

// begin opens a lifetime for id and closes its key on gate (nil-safe), or
// reports false when one is already open (a repeated culled update).
func (l *keyLifetimes) begin(id uint32, gate keyGate) (gen uint64, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, open := l.open[id]; open {
		return 0, false
	}
	if l.open == nil {
		l.open = make(map[uint32]*keyLifetime)
	}
	l.next++
	l.open[id] = &keyLifetime{gen: l.next}
	if gate != nil {
		gate.CloseKey(id)
	}
	return l.next, true
}

// deleteCompleted records that lifetime gen's delete returned success or
// not-found. A callback from an ended lifetime is ignored. It reports whether
// the lifetime ended and, if so, whether a successor's Create was parked.
func (l *keyLifetimes) deleteCompleted(id uint32, gen uint64, gate keyGate) (ended, parked bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	lt, ok := l.open[id]
	if !ok || lt.gen != gen {
		return false, false
	}
	lt.deleteDone = true
	return l.endIfDoneLocked(id, lt, gate)
}

// keyDeleted records an ordered watch delete or purge of id's key. The watch
// delivers it after the culled update that opened the current lifetime and
// before any later boid on the ID can be culled, so it belongs to the open
// lifetime; with none open it is ignored.
func (l *keyLifetimes) keyDeleted(id uint32, gate keyGate) (ended, parked bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	lt, ok := l.open[id]
	if !ok {
		return false, false
	}
	lt.watchDeleted = true
	return l.endIfDoneLocked(id, lt, gate)
}

// endIfDoneLocked ends lt once both completions have arrived: the deduplication
// retires, the key opens on gate, and a parked successor is marked released.
func (l *keyLifetimes) endIfDoneLocked(id uint32, lt *keyLifetime, gate keyGate) (ended, parked bool) {
	if !lt.deleteDone || !lt.watchDeleted {
		return false, false
	}
	delete(l.open, id)
	if gate != nil {
		gate.OpenKey(id)
	}
	if l.parked[id] {
		delete(l.parked, id)
		if l.released == nil {
			l.released = make(map[uint32]bool)
		}
		l.released[id] = true
		return true, true
	}
	return true, false
}

// claimCreate decides a fresh spawn's Create: parked while id's lifetime is
// open (it runs when the lifetime ends), and marked a successor when it was
// re-staged from parking.
func (l *keyLifetimes) claimCreate(id uint32) (successor, parked bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, open := l.open[id]; open {
		if l.parked == nil {
			l.parked = make(map[uint32]bool)
		}
		l.parked[id] = true
		return false, true
	}
	if l.released[id] {
		delete(l.released, id)
		return true, false
	}
	return false, false
}
