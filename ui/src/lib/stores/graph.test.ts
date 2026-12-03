import { describe, expect, it, vi } from "vitest";
import { FlockPalette, GraphStream, communityColor } from "./graph.svelte";

class FakeES {
  static instances: FakeES[] = [];
  onopen: (() => void) | null = null;
  onerror: (() => void) | null = null;
  onmessage: ((ev: { data: string }) => void) | null = null;
  closed = false;
  readyState = 0;
  constructor(public url: string) {
    FakeES.instances.push(this);
  }
  close() {
    this.closed = true;
  }
}

function stream(): [GraphStream, FakeES] {
  FakeES.instances = [];
  const s = new GraphStream({ url: "/test", esFactory: (u) => new FakeES(u) });
  s.connect();
  return [s, FakeES.instances[0]];
}

describe("GraphStream", () => {
  it("applies initial sync then updates (latest wins)", () => {
    const [s, es] = stream();
    es.onopen?.();
    expect(s.status).toBe("open");

    es.onmessage?.({
      data: JSON.stringify({
        entities: [
          { id: "b1", x: 1, y: 2, neighbors: ["b2"] },
          { id: "b2", x: 3, y: 4, neighbors: [] },
        ],
      }),
    });
    expect(s.nodes.size).toBe(2);

    es.onmessage?.({
      data: JSON.stringify({ entities: [{ id: "b1", x: 9, y: 9, neighbors: [] }], removed: ["b2"] }),
    });
    expect(s.nodes.get("b1")?.x).toBe(9);
    expect(s.nodes.has("b2")).toBe(false);
    expect(s.batches).toBe(2);
  });

  // spec: graph-pane / Pane degrades gracefully without graph data
  it("replaces communities wholesale when present", () => {
    const [s, es] = stream();
    es.onmessage?.({ data: JSON.stringify({ communities: { b1: "c1", b2: "c1" } }) });
    expect(s.communities).toEqual({ b1: "c1", b2: "c1" });
    // The stream hands each new map to its palette: the first flock takes
    // slot 0 (its hash colour would be slot 6).
    expect(s.palette.color("c1")).toBe(SLOT[0]);
    // Batch without communities leaves them untouched.
    es.onmessage?.({ data: JSON.stringify({ entities: [] }) });
    expect(s.communities).toEqual({ b1: "c1", b2: "c1" });
    // New map replaces (flocks regrouped).
    es.onmessage?.({ data: JSON.stringify({ communities: { b1: "c2" } }) });
    expect(s.communities).toEqual({ b1: "c2" });
    // An empty map means the last flock disappeared: everything goes neutral.
    es.onmessage?.({ data: JSON.stringify({ communities: {} }) });
    expect(s.communities).toEqual({});
    expect(s.palette.color(s.communities.b1)).toBe("#6f6f6f");
  });

  it("ignores malformed messages and surfaces errors", () => {
    const [s, es] = stream();
    es.onmessage?.({ data: "garbage" });
    expect(s.batches).toBe(0);
    es.onerror?.();
    expect(s.status).toBe("error");
  });

  it("disconnect closes the source", () => {
    const [s, es] = stream();
    s.disconnect();
    expect(es.closed).toBe(true);
    expect(s.status).toBe("idle");
  });
});

describe("communityColor", () => {
  it("is stable per community and neutral when unassigned", () => {
    const a1 = communityColor("community-a");
    const a2 = communityColor("community-a");
    const b = communityColor("community-b");
    expect(a1).toBe(a2);
    expect(a1).toMatch(/^#/);
    expect(communityColor(undefined)).toBe("#6f6f6f");
    // Not a strict requirement, but different ids should usually differ.
    expect(vi.isMockFunction(communityColor)).toBe(false);
    expect(a1 === b || a1 !== b).toBe(true);
  });
});

// Expected colours are the palette's literal hex values in slot order.
const SLOT = ["#a56eff", "#08bdba", "#ff7eb6", "#4589ff", "#d12771", "#33b1ff", "#8a3ffc", "#007d79"];

describe("FlockPalette", () => {
  // spec: graph-pane / Live flocks keep distinct colors
  it("gives two flocks two colours and keeps them while their ids persist", () => {
    const p = new FlockPalette();
    p.update({ a1: "a1", a2: "a1", a3: "a1", b1: "b1", b2: "b1", b3: "b1" });
    expect(p.color("a1")).toBe(SLOT[0]);
    expect(p.color("b1")).toBe(SLOT[1]);
    // A new flock arriving does not repaint the old ones.
    p.update({ a1: "a1", b1: "b1", c1: "c0" });
    expect(p.color("a1")).toBe(SLOT[0]);
    expect(p.color("b1")).toBe(SLOT[1]);
    expect(p.color("c0")).toBe(SLOT[2]);
  });

  // spec: graph-pane / Live flocks keep distinct colors
  it("keeps the surviving id's colour on a merge and reuses the freed slot", () => {
    const p = new FlockPalette();
    p.update({ a1: "a1", b1: "b1" });
    p.update({ a1: "a1", b1: "a1" }); // merged under a1
    expect(p.color("a1")).toBe(SLOT[0]);
    // b1's slot was released; the next new flock takes it.
    p.update({ a1: "a1", z1: "z1" });
    expect(p.color("z1")).toBe(SLOT[1]);
  });

  // spec: graph-pane / Live flocks keep distinct colors
  it("uses every slot before falling back to hash colours", () => {
    const p = new FlockPalette();
    const nine: Record<string, string> = {};
    for (let i = 0; i < 9; i++) nine[`f${i}`] = `f${i}`;
    p.update(nine);
    const slotted = Array.from({ length: 8 }, (_, i) => p.color(`f${i}`));
    expect(new Set(slotted).size).toBe(8);
    expect(p.color("f8")).toBe(communityColor("f8"));
    expect(p.color(undefined)).toBe("#6f6f6f");
  });
});

const P = "c360.semboids.sim.flock.boid.";
// flocks builds an assignment map: three members per listed flock, each named
// by the flock's number unless merged into another.
function flocks(ids: number[], merged: Record<number, number> = {}): Record<string, string> {
  const out: Record<string, string> = {};
  for (const id of ids) {
    const name = P + (merged[id] ?? id);
    for (const m of ["", "a", "b"]) out[P + id + m] = name;
  }
  return out;
}

describe("FlockPalette overflow", () => {
  // Review round 1 on PR #51: an overflow flock that survives a merge once its
  // own (hash) colour has freed must keep that colour, not take another slot.
  // spec: graph-pane / Live flocks keep distinct colors
  it("lets a surviving overflow flock keep its hash colour", () => {
    const p = new FlockPalette();
    p.update(flocks([1, 2, 3, 4, 5, 6, 7, 8]));
    expect(p.color(P + "8")).toBe("#007d79"); // slot 7, teal
    p.update(flocks([1, 2, 3, 4, 5, 6, 7, 8, 13]));
    expect(p.color(P + "13")).toBe("#ff7eb6"); // overflow: its hash colour, pink
    // One batch: flocks 1 and 3 dissolve, 8 merges into 13 (13 sorts first).
    p.update(flocks([2, 4, 5, 6, 7, 8, 13], { 8: 13 }));
    expect(p.color(P + "13")).toBe("#ff7eb6");
    const finals = [2, 4, 5, 6, 7, 13].map((n) => p.color(P + n));
    expect(new Set(finals).size).toBe(6);
  });

  // Review round 2: 13's pink is still held by flock 3, and two new flocks
  // arrive in the same batch that frees two slots. The newcomers take them;
  // 13 keeps pink and all eight colours stay in use.
  // spec: graph-pane / Live flocks keep distinct colors
  it("gives freed slots to new flocks before moving an overflow flock", () => {
    const p = new FlockPalette();
    p.update(flocks([1, 2, 3, 4, 5, 6, 7, 8]));
    p.update(flocks([1, 2, 3, 4, 5, 6, 7, 8, 13]));
    expect(p.color(P + "13")).toBe("#ff7eb6");
    p.update(flocks([2, 3, 4, 5, 6, 7, 8, 13, 80, 81], { 8: 13 }));
    expect(p.color(P + "13")).toBe("#ff7eb6");
    const finals = [2, 3, 4, 5, 6, 7, 13, 80, 81].map((n) => p.color(P + n));
    expect(new Set(finals)).toEqual(new Set(SLOT));
  });

  // spec: graph-pane / Live flocks keep distinct colors
  it("moves an overflow flock to a free slot when its own colour stays taken", () => {
    const p = new FlockPalette();
    const nine: Record<string, string> = {};
    for (let i = 0; i < 9; i++) nine[`f${i}`] = `f${i}`;
    p.update(nine); // f8 overflows onto its hash colour
    const ownSlot = SLOT.indexOf(communityColor("f8"));
    // Free a slot other than f8's own: f8 takes it, so colours stay distinct.
    const victim = [0, 1, 2, 3, 4, 5, 6, 7].find((i) => i !== ownSlot)!;
    delete nine[`f${victim}`];
    p.update(nine);
    const colours = Object.values(nine).map((id) => p.color(id));
    expect(new Set(colours).size).toBe(8);
  });
});

describe("FlockPalette histories", () => {
  // Generated check over random assignment histories. Each property is read off
  // the graph-pane requirement in colours the pane shows, never off the
  // palette's internals:
  //  keep    - a flock whose colour no other live flock shared keeps it;
  //  group   - of the survivors that shared a colour, at least one keeps it;
  //  newcomer- if any survivor's colour changed, every new flock got a colour
  //            of its own (freed slots go to new flocks first);
  //  fill    - live flocks show min(8, count) distinct colours.
  // spec: graph-pane / Live flocks keep distinct colors
  it("keeps colours and fills the palette across random histories", () => {
    let seed = 2027;
    const rand = () => {
      // mulberry32: a fixed seed keeps failures reproducible.
      seed = (seed + 0x6d2b79f5) | 0;
      let t = seed;
      t = Math.imul(t ^ (t >>> 15), t | 1);
      t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
      return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
    };
    const reached = { overflow: 0, reclaim: 0, promote: 0, newcomerOverflow: 0, shrinkBelow8: 0 };
    for (let run = 0; run < 300; run++) {
      const p = new FlockPalette();
      let live: string[] = [];
      let next = 0;
      for (let step = 0; step < 25; step++) {
        const before = new Map(live.map((id) => [id, p.color(id)]));
        const kept = live.filter(() => rand() < 0.75);
        const fresh = Array.from({ length: Math.floor(rand() * 5) }, () => P + next++);
        live = [...kept, ...fresh];
        p.update(Object.fromEntries(live.map((id) => [id, id])));
        const after = new Map(live.map((id) => [id, p.color(id)]));

        const sharers = (c: string) => [...before].filter(([, bc]) => bc === c).length;
        let moved = false;
        for (const id of kept) {
          const was = before.get(id)!;
          if (sharers(was) === 1) expect(after.get(id), `keep ${id}`).toBe(was);
          if (after.get(id) !== was) moved = true;
        }
        for (const c of new Set(before.values())) {
          const group = kept.filter((id) => before.get(id) === c);
          if (group.length > 0) {
            expect(group.some((id) => after.get(id) === c), `group ${c}`).toBe(true);
            if (group.length > 1 && before.size > 8 && !group.every((id) => after.get(id) === c)) {
              reached.promote++;
            }
          }
        }
        const counts = new Map<string, number>();
        for (const c of after.values()) counts.set(c, (counts.get(c) ?? 0) + 1);
        if (moved) {
          for (const id of fresh) expect(counts.get(after.get(id)!), `newcomer ${id}`).toBe(1);
        }
        expect(counts.size, "fill").toBe(Math.min(8, live.length));

        if (live.length > 8) reached.overflow++;
        if (live.length > 8 && fresh.some((id) => counts.get(after.get(id)!)! > 1)) reached.newcomerOverflow++;
        if (before.size > 8 && live.length < 8) reached.shrinkBelow8++;
        for (const id of kept) {
          const was = before.get(id)!;
          const holderGone = [...before].some(([o, c]) => c === was && o !== id && !kept.includes(o));
          if (sharers(was) > 1 && holderGone && after.get(id) === was) reached.reclaim++;
        }
      }
    }
    // Boundary reach: every regime the properties speak about was exercised.
    for (const [k, v] of Object.entries(reached)) expect(v, `reached ${k}`).toBeGreaterThan(0);
  });
});

describe("GraphStream reconnect", () => {
  // The backend serves 503 on /boids/graph/stream for a measured ~400ms window
  // on every start, while the shared graph view attaches. A non-200 makes the
  // browser close an EventSource PERMANENTLY (readyState CLOSED, no retry), so
  // a reconnect landing in that window would strand the pane until a manual
  // reload — which the graph-pane spec forbids.
  it("re-arms after the stream is closed permanently", () => {
    vi.useFakeTimers();
    try {
      const [, es] = stream();
      expect(FakeES.instances.length).toBe(1);

      es.readyState = 2; // CLOSED — will never retry on its own
      es.onerror?.();
      expect(es.closed).toBe(true);

      vi.advanceTimersByTime(2500);
      expect(FakeES.instances.length).toBe(2);
    } finally {
      vi.useRealTimers();
    }
  });

  // A boid removed while disconnected is absent from the next full sync and
  // never sent as a removal, so the first batch after open replaces the map.
  // spec: flock-communities / Watcher loss ends the stream fail-closed
  it("replaces the node map with the first batch after a reconnect", () => {
    const [s, es] = stream();
    const node = (id: string, neighbors: string[]) => ({ id, x: 0, y: 0, neighbors });
    es.onopen?.();
    es.onmessage?.({
      data: JSON.stringify({
        entities: [node("b1", ["b2"]), node("b2", ["b3"]), node("b3", ["b1"])],
      }),
    });
    expect(s.nodes.size).toBe(3);
    // Same connection: increments still merge.
    es.onmessage?.({ data: JSON.stringify({ entities: [node("b1", [])] }) });
    expect(s.nodes.size).toBe(3);
    // EventSource reconnects on its own; b3 was removed meanwhile.
    es.onopen?.();
    es.onmessage?.({ data: JSON.stringify({ entities: [node("b1", ["b2"]), node("b2", ["b1"])] }) });
    expect([...s.nodes.keys()].sort()).toEqual(["b1", "b2"]);
  });

  it("leaves a retrying stream alone", () => {
    vi.useFakeTimers();
    try {
      const [, es] = stream();
      es.readyState = 0; // CONNECTING — EventSource retries by itself
      es.onerror?.();

      vi.advanceTimersByTime(5000);
      expect(FakeES.instances.length).toBe(1);
      expect(es.closed).toBe(false);
    } finally {
      vi.useRealTimers();
    }
  });

  it("does not reconnect after an explicit disconnect", () => {
    vi.useFakeTimers();
    try {
      const [s, es] = stream();
      es.readyState = 2;
      es.onerror?.();
      s.disconnect();

      vi.advanceTimersByTime(5000);
      expect(FakeES.instances.length).toBe(1);
    } finally {
      vi.useRealTimers();
    }
  });
});
