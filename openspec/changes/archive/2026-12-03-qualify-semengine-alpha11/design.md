# Design: Qualify SemBoids on SemEngine alpha.11

Drafted by claude (opus, high) on 2026-12-03 for #30. SemBoids read at `84eb826` (`main`, SemEngine
`v0.1.0-alpha.11`); baseline `f0d9ce7` (SemStreams `v1.0.0-beta.162.0.20260930150212-8b99efe9c66a`). Track:
`design` — it modifies Requirements in two capabilities (`ingest-telemetry`, `migration-qualification`).

## Context

- **Silent names.** Every substrate family the tools read is `semstreams_*`: `cmd/sweep/main.go:507-508,513,536-547`;
  `scripts/qualification/load.py:22-37` (counter map), `:173-174` (admission gauges); `analyze.py:131-132`;
  `operations.py:133,143`; `test_review_guards.py:89,95`. At the tag the namespace is `semengine`
  (`graph/readiness/gauges.go:33`; `processor/graph-ingest/metrics.go:11-13,48-50,68-80`); the full map is in
  `docs/migration/semengine-port/README.md` § *Metric consumers that lose measurements silently*.
- **Zero for absent.** `sumSeries` (`cmd/sweep/main.go:331-343`) returns 0 for an absent family; only the tick
  counter is checked for presence (`:346`, `:568-569`). The Python side already returns `None` for an absent family
  (`load.py` `total`), so absence there turns into "missing", but the admission check compares names that no
  longer exist and would never admit a SemEngine run.
- **One harness, two substrates.** `campaign.py:16-21` runs A/B/A/B with identical arguments but the binary and
  source; `load.py:304` already records `go version -m` of the binary in the manifest. client_golang drops a
  labelled family with no children from the exposition, so the rejection counters were absent at both endpoints
  on the frozen pin (`semengine-port/README.md`, acceptance floor), not observed zero.
- **Broker.** `load.py:21` pins the 2.12 image the floor's workload ran on; the planned matched image is SemEngine's
  fixture pin, already SemBoids' fixture line (`internal/natstest/nats-image`). Each run starts and stops its own
  container (`load.py` `main`, `cleanup_resources`); the dev container `semboids-nats` is never named.
- **Holds.** Hold 1 (delayed-snapshot resurrection) now has ordinary integration tests at `84eb826`:
  `internal/sim/cull_fence_integration_test.go:1027` and the successor case `:1038`. Hold 2 (cold start at 30Hz)
  was observed on the frozen target only (shared-pin design D8). Residual risks to measure: SemEngine #836
  (RULE_STATE growth), #867 (missing applied-sequence record held silently), #765 (index plateau after warm
  restart), and the successor wait (`add-cull-fence` D5; gauge `internal/sim/lifecycle.go:461`).

## Goals / Non-Goals

Goals: the #28 method at the new pin with zone steering on; all eight D7 capabilities with evidence; restart, cold
start, UI, browser and `task demo` evidence; every measuring tool honest about absent families.
Non-goals: fixing defects found (filed and routed); touching `semboids-nats`; opening milestone 4.

## Decisions

**D1. Which names each run reads.** (a, recommended) Each harness entry point takes `--substrate
semstreams|semengine`; family names come from one suffix table; `load.py` refuses to start when the binary's module
list does not contain that substrate's module. `campaign.py` sets it per arm. The sweep measures only the current
binary and reads `semengine_` directly. Cost: one flag, one table. Forecloses nothing. (b) Infer the substrate from
`go version -m` alone: no flag, but a build-info change silently picks the wrong table. (c) Accept either prefix:
a mislabelled arm still "works", the failure mode #20 found. Adopter seam: a new substrate family is added to the
table once; a wrong `--substrate` fails before the broker starts.

**D2. Missing is not zero.** (a, recommended) The sweep gains `missing_families` (absent at either scrape) and an
invalid window (exit 3, as today) when a family it needs is absent: ingest updates, ENTITY pending, index events,
index KV operations. Rejection families stay non-fatal but are listed as missing, never reported as a clean zero.
Python consumers keep `None` and report it as `missing`. A Go test and a Python test feed literal scrapes holding
one positive sample per family, so a wrong name cannot pass as zero, and an empty scrape lists every family.
(b) Treat an absent rejection family as zero: indistinguishable from a renamed one, so rejected. Seam: a dashboard
reading `missing_families` sees exactly what the scrape lacked.

**D3. Broker and arms.** (a, recommended) A = binary built at `f0d9ce7`, B = binary built at `84eb826`; every run
on a fresh container from `nats:2.15.0-alpine@sha256:ac8f88a6…d8d4`, owned and removed by the harness. The floor's
absolute numbers (2.12 image) are reference only; the verdict is the A/B ratio. (b) Run on the 2.12 image to
reproduce the floor directly: compares brokers SemEngine no longer tests on.

**D4. Campaign shape.** Ruled (Q2, judge on PR #55, comment 7391230588): (a) two interleaved pairs per profile:

> Run A1, B1, A2, B2 for stable, then A1, B1, A2, B2 for churn (eight valid measured windows). A is the frozen
> SemStreams build at `f0d9ce7`; B is SemEngine alpha.11 at `84eb826`. Within each profile match the offered-load
> settings, seed, warmup, duration and immutable broker image, with a fresh store per run. Report actual offered
> load and both paired B/A ratios. Retain excluded trials and their reasons. The three interleaved 30 Hz cold
> starts per arm are separate startup evidence.

Settings as #28: seed 1, 200 boids, 20s warmup, 45s window, post-readiness activation; stable at graph 30Hz with no
zones, churn at graph 1Hz with three zones and steering rules on, cull on, churn 1Hz × 5; cold starts begin directly
at graph 30Hz with a 30s window. Not taken: (b) three pairs per profile, not like for like with the floor's two.

**D5. What counts as a regression.** (a, recommended) Hard floors on B: physics egress ≥ 29.5 FPS, zero missed
NATS ticks; stable boid-state hashes at ticks 300…1800 equal across all four stable runs; churn committed within 5%
of offered, end backlog under one second of offered load; WebSocket deficit no worse than 15 ticks per window. (b) A
fixed ratio threshold (B/A ≥ 0.9) rules on noise (floor pairs 0.713–1.085). Ruling adds (PR #55, 7391230588):

> Record disconnect frequency, close code and connection age, reconnect delay, maximum frame gap and whole-window
> tick deficit against the frozen behavior (1006 at about 60 s, reconnect about 0.50 s, gap 0.53–0.54 s, deficit
> 15). Investigate any worsening even if the deficit gate passes. Report each pair's throughput and latency
> direction, including when both pairs worsen but the four values overlap. Reserve 'both B worse than both A' for
> a separated-range finding. A missing required observation leaves the result unproved.

**D6. Hold dispositions.** Hold 1 closes when the cull-fence tests pass in the uncached race integration suite and
no churn run shows a reclaim failure or fence error. Hold 2 closes when all three B cold starts reach full readiness
and commit writes with no no-responder or circuit-breaker log; otherwise it is filed in SemEngine with the
reproduction. Ruled (Q1, judge on PR #55, comment 7391230588): (a), #836 and #867 are holds:

> Record separate hold rows for SemEngine #836 and #867 even if the campaign measures no effect. For #836 record
> RULE_STATE counts at the start and end of each churn run. For #867 record the maximum and final pending-reclaim
> gauge and relevant applied-sequence logs. Those observations cannot distinguish a missing record from ordinary
> waiting. Each row requires evidence of closure on the qualified build or a link to an explicit owner waiver naming
> the issue. Until then the hold remains open and #30 cannot close.
>
> Check index revision progress through warm restart with retained state. SemEngine #765 is open upstream. If the
> index stalls with work outstanding, retain the revision, backlog and recovery timeline and treat a reproduced
> plateau as a qualification hold under the same closure or owner-waiver rule. If progress is demonstrated, record
> "not observed" with the workload size and observation window. If evidence of progress is missing, leave the
> restart check unproved.

Not taken: (b) residual risks only, which would waive them by omission.

**D7. Report.** `docs/migration/semengine-port/qualification/README.md` with exact commits, configuration, one row
per D7 capability with its evidence, ordinary gate counts reconciled by test name against 203 unit / 221
integration, UI gates, browser observations and screenshot, `task demo`, hold table; raw evidence as `tar.gz` plus
`SHA256SUMS.json`, as `shared-pin/performance/` did.

## Risks / Trade-offs

- A contended host skews ratios: runs are sequential, no builds or tests overlap, load average is in every manifest.
- Two pairs may again show no repeatable direction; the report says so rather than claiming parity.
- A defect found mid-campaign stops that arm; the issue is filed and the PR handed off as a question.

## Migration Plan

No production change. Tools change first (D1, D2), then the campaign, then the report and review.

## Open Questions

- Q1 (resolved, D6): #836 and #867 are holds needing closure or the owner's waiver by number.
- Q2 (resolved, D4): two interleaved pairs per profile.
