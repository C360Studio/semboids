package api

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"testing"
)

// The expected maps below are hand-drawn: each case's graph is small enough
// to read its components off by eye, so the literals are the oracle.
//
// spec: flock-communities / Flocks derive from applied neighbor relationships
func TestGroupFlocks(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		neighbors map[string][]string
		want      map[string]string
	}{
		{
			name:      "no boids is an empty, non-nil map",
			neighbors: map[string][]string{},
			want:      map[string]string{},
		},
		{
			name: "two disjoint triangles are two flocks named by their smallest member",
			neighbors: map[string][]string{
				"a1": {"a2", "a3"}, "a2": {"a1", "a3"}, "a3": {"a1", "a2"},
				"b7": {"b8", "b9"}, "b8": {"b7", "b9"}, "b9": {"b7", "b8"},
			},
			want: map[string]string{
				"a1": "a1", "a2": "a1", "a3": "a1",
				"b7": "b7", "b8": "b7", "b9": "b7",
			},
		},
		{
			name: "one link from either side merges two flocks under the smaller name",
			neighbors: map[string][]string{
				"a1": {"a2", "a3"}, "a2": {"a1"}, "a3": {"a1"},
				"b7": {"b8", "b9"}, "b8": {"b7"}, "b9": {"b7", "a3"},
			},
			want: map[string]string{
				"a1": "a1", "a2": "a1", "a3": "a1",
				"b7": "a1", "b8": "a1", "b9": "a1",
			},
		},
		{
			name: "one-way links connect: a chain listed only forwards is one flock",
			neighbors: map[string][]string{
				"c3": {"c2"}, "c2": {"c1"}, "c1": {},
			},
			want: map[string]string{"c1": "c1", "c2": "c1", "c3": "c1"},
		},
		{
			name: "a single and a pair stay neutral",
			neighbors: map[string][]string{
				"s1": {},
				"p1": {"p2"}, "p2": {"p1"},
			},
			want: map[string]string{},
		},
		{
			name: "a link to an absent boid joins nothing",
			neighbors: map[string][]string{
				"a1": {"a2", "gone"}, "a2": {"a3"}, "a3": {"a1"},
				"b1": {"b2", "gone"}, "b2": {"b3"}, "b3": {},
			},
			want: map[string]string{
				"a1": "a1", "a2": "a1", "a3": "a1",
				"b1": "b1", "b2": "b1", "b3": "b1",
			},
		},
		{
			name: "two boids that both list an absent third stay a neutral pair",
			neighbors: map[string][]string{
				"p1": {"gone"}, "p2": {"gone", "p1"},
			},
			want: map[string]string{},
		},
		{
			name: "names compare as strings, not as boid numbers",
			neighbors: map[string][]string{
				"boid.2": {"boid.10"}, "boid.10": {"boid.9"}, "boid.9": {},
			},
			want: map[string]string{"boid.2": "boid.10", "boid.10": "boid.10", "boid.9": "boid.10"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := groupFlocks(tt.neighbors)
			if got == nil {
				t.Fatal("groupFlocks returned nil")
			}
			if !maps.Equal(got, tt.want) {
				t.Fatalf("groupFlocks = %v, want %v", got, tt.want)
			}
		})
	}
}

// referenceFlocks restates the requirement directly: make every link
// two-way, drop links to absent boids, walk each component breadth-first,
// keep components of three or more, name each by its smallest member. It
// shares no code or structure with groupFlocks' union-find.
func referenceFlocks(neighbors map[string][]string) map[string]string {
	adj := map[string][]string{}
	for id, ns := range neighbors {
		for _, n := range ns {
			if _, ok := neighbors[n]; ok {
				adj[id] = append(adj[id], n)
				adj[n] = append(adj[n], id)
			}
		}
	}
	seen := map[string]bool{}
	out := map[string]string{}
	for _, start := range slices.Sorted(maps.Keys(neighbors)) {
		if seen[start] {
			continue
		}
		component := []string{start}
		seen[start] = true
		for i := 0; i < len(component); i++ {
			for _, n := range adj[component[i]] {
				if !seen[n] {
					seen[n] = true
					component = append(component, n)
				}
			}
		}
		if len(component) < 3 {
			continue
		}
		// The walk starts at the smallest unseen ID, which is the component's
		// smallest member because components are disjoint.
		for _, m := range component {
			out[m] = start
		}
	}
	return out
}

// TestGroupFlocksMatchesReferenceModel is the generated check: random sparse
// graphs with absent-neighbor links, compared against the reference model.
// Examples alone would not cover the interaction of direction, dangling links
// and the size threshold, so the run also proves it reached each boundary.
//
// spec: flock-communities / Flocks derive from applied neighbor relationships
func TestGroupFlocksMatchesReferenceModel(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewPCG(27, 2026))
	var sawSizeThree, sawPair, sawDangling, sawMultiFlock bool
	for round := range 2000 {
		n := 1 + rng.IntN(14)
		neighbors := map[string][]string{}
		for i := range n {
			id := fmt.Sprintf("b%d", i)
			neighbors[id] = nil
			for range rng.IntN(3) {
				if rng.IntN(5) == 0 {
					neighbors[id] = append(neighbors[id], fmt.Sprintf("gone%d", rng.IntN(3)))
					sawDangling = true
					continue
				}
				neighbors[id] = append(neighbors[id], fmt.Sprintf("b%d", rng.IntN(n)))
			}
		}
		got, want := groupFlocks(neighbors), referenceFlocks(neighbors)
		if !maps.Equal(got, want) {
			t.Fatalf("round %d: graph %v\ngroupFlocks = %v\nreference  = %v", round, neighbors, got, want)
		}

		sizes := map[string]int{}
		for _, name := range want {
			sizes[name]++
		}
		for _, size := range sizes {
			sawSizeThree = sawSizeThree || size == 3
		}
		sawMultiFlock = sawMultiFlock || len(sizes) >= 2
		// A pair: two present boids linked, neither assigned.
		for id, ns := range neighbors {
			for _, m := range ns {
				_, present := neighbors[m]
				_, idIn := want[id]
				if present && m != id && !idIn {
					sawPair = true
				}
			}
		}
	}
	if !sawSizeThree || !sawPair || !sawDangling || !sawMultiFlock {
		t.Fatalf("boundaries not reached: size-3 flock %v, linked unassigned boids %v, dangling link %v, two flocks at once %v",
			sawSizeThree, sawPair, sawDangling, sawMultiFlock)
	}
}
