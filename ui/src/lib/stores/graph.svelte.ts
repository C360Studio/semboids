/**
 * Graph pane store: consumes the boids API's SSE stream
 * (/boids/graph/stream) of coalesced graph batches — the substrate's view
 * of the flock (deliberately not the frame stream, so dial-induced lag is
 * visible). EventSource pattern after semdragons' sse service.
 */

export interface GraphBatch {
  entities?: { id: string; x: number; y: number; neighbors: string[] }[];
  removed?: string[];
  communities?: Record<string, string>;
}

export interface GraphNode {
  id: string;
  x: number;
  y: number;
  neighbors: string[];
}

export type GraphStreamStatus = "idle" | "connecting" | "open" | "error";

import { SvelteMap } from "svelte/reactivity";

type EventSourceLike = {
  onopen: (() => void) | null;
  onerror: (() => void) | null;
  onmessage: ((ev: { data: string }) => void) | null;
  readyState?: number;
  close(): void;
};

// EventSource.CLOSED. A connection in this state will never retry on its own.
const ES_CLOSED = 2;

// Backoff before re-arming a permanently-closed stream. Long enough not to
// hammer a backend that is still starting, short enough that the pane comes
// back on its own while someone is watching it.
const RECONNECT_DELAY_MS = 2000;

export interface GraphStreamOptions {
  url?: string;
  esFactory?: (url: string) => EventSourceLike;
}

export class GraphStream {
  status = $state<GraphStreamStatus>("idle");
  nodes = new SvelteMap<string, GraphNode>();
  communities = $state<Record<string, string>>({});
  palette = new FlockPalette();
  batches = $state(0);

  private url: string;
  private esFactory: (url: string) => EventSourceLike;
  private es: EventSourceLike | null = null;
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null;
  private replaceOnNextBatch = false;

  constructor(opts: GraphStreamOptions = {}) {
    this.url = opts.url ?? "/boids/graph/stream";
    this.esFactory = opts.esFactory ?? ((url) => new EventSource(url) as EventSourceLike);
  }

  connect(): void {
    if (this.es !== null) return;
    this.status = "connecting";
    const es = this.esFactory(this.url);
    this.es = es;
    es.onopen = () => {
      this.status = "open";
      // The server's first batch on every connection is a full sync; boids
      // removed while disconnected are absent from it and never sent as
      // removals, so it replaces the node map rather than merging into it.
      this.replaceOnNextBatch = true;
    };
    es.onerror = () => {
      this.status = "error";
      // EventSource only auto-reconnects on NETWORK-level failures. When the
      // server answers with a non-200 — a proxy 502 while the backend
      // restarts, or our own 503 while the shared graph view is still
      // attaching — the browser closes the connection permanently
      // (readyState CLOSED, no retry) and the pane would stay blank until a
      // manual reload. Re-arm ourselves so recovery needs no user action,
      // which the graph-pane spec requires.
      if (es.readyState === ES_CLOSED) {
        this.scheduleReconnect();
      }
    };
    es.onmessage = (ev) => {
      let batch: GraphBatch;
      try {
        batch = JSON.parse(ev.data) as GraphBatch;
      } catch {
        return;
      }
      this.apply(batch);
    };
  }

  // scheduleReconnect tears the dead stream down and re-arms after a backoff.
  // Guarded so overlapping error events cannot stack timers.
  private scheduleReconnect(): void {
    if (this.reconnectTimer !== null) return;
    this.es?.close();
    this.es = null;
    this.reconnectTimer = setTimeout(() => {
      this.reconnectTimer = null;
      this.connect();
    }, RECONNECT_DELAY_MS);
  }

  disconnect(): void {
    if (this.reconnectTimer !== null) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
    this.es?.close();
    this.es = null;
    this.status = "idle";
  }

  /** apply merges one batch into the reactive maps (exported for tests). */
  apply(batch: GraphBatch): void {
    if (this.replaceOnNextBatch) {
      this.nodes.clear();
      this.replaceOnNextBatch = false;
    }
    for (const e of batch.entities ?? []) {
      this.nodes.set(e.id, { id: e.id, x: e.x, y: e.y, neighbors: e.neighbors ?? [] });
    }
    for (const id of batch.removed ?? []) {
      this.nodes.delete(id);
    }
    if (batch.communities !== undefined) {
      // Slots first, so the effect that reads `communities` sees them.
      this.palette.update(batch.communities);
      this.communities = batch.communities;
    }
    this.batches += 1;
  }
}

let singleton: GraphStream | null = null;

/** Browser singleton. */
export function getGraphStream(): GraphStream {
  if (singleton === null) {
    singleton = new GraphStream();
  }
  return singleton;
}

// Flock colours are categorical — they identify a flock, they do not carry
// meaning. They therefore deliberately EXCLUDE the three zone-kind colours the
// canvas pane uses semantically (predator #fa4d56, food #42be65, wind #f1c21b):
// a flock rendered in predator-red invites the reader to think the substrate
// is saying something about predators, when the hue is just a slot.
// Keeping this palette in cool hues makes "left pane colour = what rule is
// acting on this boid" and "right pane colour = which flock it belongs to"
// visually separable at a glance.
const PALETTE = ["#a56eff", "#08bdba", "#ff7eb6", "#4589ff", "#d12771", "#33b1ff", "#8a3ffc", "#007d79"];
const NEUTRAL = "#6f6f6f";

/**
 * communityColor hashes a flock id onto the palette: the overflow colour once
 * every palette slot is taken. Unassigned entities get the neutral colour.
 */
export function communityColor(communityID: string | undefined): string {
  if (!communityID) return NEUTRAL; // neutral until assigned
  return PALETTE[hashSlot(communityID)];
}

function hashSlot(communityID: string): number {
  let hash = 0;
  for (let i = 0; i < communityID.length; i++) {
    hash = (hash * 31 + communityID.charCodeAt(i)) | 0;
  }
  return Math.abs(hash) % PALETTE.length;
}

/**
 * FlockPalette gives each live flock its own palette slot and keeps it for as
 * long as the flock's id persists, so two flocks never share a colour while
 * there are no more of them than slots, and a merged flock keeps the colour of
 * the id that survives. Past the last slot, a flock takes its hash colour; when
 * that colour's slot frees, the flock claims it before any other flock picks,
 * so it keeps the colour it was drawn in. It trades that colour for a free slot
 * only once every new flock in the same update has one.
 */
export class FlockPalette {
  // Plain Map: slot bookkeeping, read only through color(); the reactive
  // trigger is GraphStream.communities, assigned after update().
  // eslint-disable-next-line svelte/prefer-svelte-reactivity
  private slots = new Map<string, number>();
  // Live ids drawn in their hash colour because every slot was taken.
  // eslint-disable-next-line svelte/prefer-svelte-reactivity
  private overflow = new Set<string>();

  update(assignments: Record<string, string>): void {
    // eslint-disable-next-line svelte/prefer-svelte-reactivity
    const live = new Set(Object.values(assignments));
    for (const id of this.slots.keys()) {
      if (!live.has(id)) this.slots.delete(id);
    }
    for (const id of this.overflow) {
      if (!live.has(id)) this.overflow.delete(id);
    }
    // eslint-disable-next-line svelte/prefer-svelte-reactivity
    const used = new Set(this.slots.values());
    // 1. An overflow flock already shows its hash colour: it reclaims that
    //    slot as soon as the slot is free, ahead of every other claimant.
    for (const id of [...this.overflow].sort()) {
      const own = hashSlot(id);
      if (used.has(own)) continue;
      this.slots.set(id, own);
      used.add(own);
      this.overflow.delete(id);
    }
    // 2. Flocks new in this update take the lowest free slot, or overflow onto
    //    their hash colour; they have no colour to keep yet.
    for (const id of [...live].sort()) {
      if (this.slots.has(id) || this.overflow.has(id)) continue;
      const free = PALETTE.findIndex((_, slot) => !used.has(slot));
      if (free === -1) {
        this.overflow.add(id);
        continue;
      }
      this.slots.set(id, free);
      used.add(free);
    }
    // 3. Only then does an overflow flock whose colour is still taken give it
    //    up for a slot left free: distinct colours win while there is room.
    for (const id of [...this.overflow].sort()) {
      const free = PALETTE.findIndex((_, slot) => !used.has(slot));
      if (free === -1) break;
      this.slots.set(id, free);
      used.add(free);
      this.overflow.delete(id);
    }
  }

  color(communityID: string | undefined): string {
    if (!communityID) return NEUTRAL;
    const slot = this.slots.get(communityID);
    return slot === undefined ? communityColor(communityID) : PALETTE[slot];
  }
}
