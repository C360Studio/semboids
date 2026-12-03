# SemBoids on SemEngine alpha.11: full workload qualification (#30)

Plan: `openspec/changes/qualify-semengine-alpha11/` (design D1–D7, approved by the judge at `sha256:4d8069186ba5`,
PR #55 comment 7391387097). Run on 2026-12-03 by claude (opus, high).

**Status: the workload qualifies with no regression. Every hold is closed or waived by the owner by number, and #30 awaits an approving review of PR #55.** No measure is worse on SemEngine (B) than
on the frozen SemStreams build (A) in both pairs. Stable throughput is better on B in both pairs with separated
ranges (committed writes B/A 1.457, 1.443). Churn throughput has no repeatable direction; both arms keep up with the
offered load. Latency, read from uncensored histogram estimates, is better on B in both pairs with the medians and
p99s in separate histogram buckets, except churn p50: all four churn medians fall in the same (64, 128] ms bucket,
so only the interpolated estimates order them (see *Workload comparison*). Every hard floor passes, and the carried WebSocket disconnect is gone. Every SemEngine hold is
waived by the owner by number: #836 and #867 ([#30 comment](https://github.com/C360Studio/semboids/issues/30#issuecomment-7392580342)) and #871, which is hold 2 ([#30 comment](https://github.com/C360Studio/semboids/issues/30#issuecomment-7392597411)).
The upstream issues stay open; see *Holds*.

## Exact inputs

| | A (baseline) | B (target) |
| --- | --- | --- |
| SemBoids | `f0d9ce7` | `84eb826` (`main`) |
| Substrate | SemStreams `v1.0.0-beta.162.0.20260930150212-8b99efe9c66a` | SemEngine `v0.1.0-alpha.11` |
| Go toolchain (from each `go.mod`) | go1.26.4 | go1.26.11 |
| Binary SHA-256 (`-trimpath`) | `3895adbb…a435f9d` | `67f68281…afa37258` |

Both binaries were built from a `git archive` of their commit. The full SHAs and `go version -m` output are in every
run's `manifest.json`. Each run started a **fresh broker container** from
`nats:2.15.0-alpine@sha256:ac8f88a6494bffc2c2a5289a0ca61cb28a9145c11ba5677cf24265d07f46d8d4`
(`internal/natstest/nats-image`) and removed it afterwards. The dev broker `semboids-nats` was never used or
touched. The host was macOS arm64 with 12 logical CPUs. Load average was 3.9–9.5 across the campaign (recorded per
run). No gates or builds of mine overlapped the campaign, but other sessions on the host were not ruled out, so the
results are ratios, not absolute rates.

## Measuring tools (D1, D2)

- `cmd/sweep` now reads the `semengine_` families. It lists every family absent from either scrape and invalidates a
  window when it lacks a family it needs (`TestSummarizeReadsSemEngineFamilies`, `TestSummarizeListsMissingFamilies`).
- The `scripts/qualification` tools take `--substrate` and build every family name from one table. They refuse a
  binary that links a different substrate and report absent families as missing.
- Mutation checks gave `detection` in all twelve cases ([tools-mutation.txt](tools-mutation.txt)).
- Review round 1 fixes (PR #55 comment 7392444950):
  - The sweep requires and reads only graph-ingest's own backlog series,
    `stream="ENTITY",consumer="graph-ingest-entity-wildcard"`, at both scrapes (`TestSummarizeReadsOnlyGraphIngestBacklog`).
  - `aggregate.py` returns an unproved result for a missing rate, a zero baseline, or a quantile censored at the
    histogram's top bucket, and the other results survive.
- Review round 2 fix (PR #55 comment 7392767100): `aggregate.py` computes each pair's ratio from that pair's own
  values and censor flags. A censored pair's ratio is null and its runs are named even when the other pair is
  missing; an unaffected pair keeps its ratio. The archive replay reproduces `comparison.json` byte for byte.
  - It checks the required hash ticks 300–1800 in all four stable runs and reports a missing tick apart from a
    mismatch.
  - `operations.py` judges #765 on the indexed and target revision watermark, not the event count.
- The rejection families and `websocket_errors_total` are absent on **both** substrates in every run. A labelled
  family with no series is dropped from the scrape, so they are reported as missing, not as zero, as at the floor.

## Ordinary and UI gates at `84eb826`

[gates/status.jsonl](gates/status.jsonl):
- Passed: native and `linux/amd64` build, gofmt, revive, vet, and integration vet.
- Uncached `-race` unit suite, `TZ=UTC`: **357 passes, 0 fail or skip**.
- Uncached real-NATS integration suite, `-race`, default parallelism, `TZ=UTC`: **387 passes, 0 fail or skip**.

Reconciled by test name against the floor's 203/221 ([gates/reconcile.json](gates/reconcile.json)):
- Removed: 7 unit and 10 integration names. All are community/LPA tests: `TestLPALibraryOnDisjointCliques` in #24
  (`caba006`); `TestBridgeCommunityInversion`, `TestDecodeCommunity` (+4 subtests), `TestCommunityDataRemainsOptional`,
  `TestDebugDumpOutgoingIndex` and `TestLPADistinguishesDisjointFlocks` in #27 (`6ba49b1`), as ruled in #19.
- Added: 161 unit and 176 integration names (59 and 67 top-level tests). Each is attributed in `reconcile.json` to the
  first commit that adds its `func`. Unit: #14/#15 5, #24 8, #25 1, #27 4, #29 4, #37 19, #39 1, #40 16, #42 1.
  Integration: #12 1, #14/#15 5, #24 8, #25 1, #26 1, #27 5, #29 6, #37 20, #39 2, #40 17, #42 1.

UI, Node v22.20.0 ([ui/](ui/)): lint passes; svelte-check reports 353 files, 0 errors, 0 warnings; Vitest passes
35/35; the build passes.

## Workload campaign (D3–D5)

The method is unchanged from #28: A1 B1 A2 B2 stable, then churn. Seed 1, 200 boids, 20s warmup, 45s window. Each
run started at 0Hz and was admitted only on full public readiness before the dial was activated. Stable uses graph
30Hz with no zones. Churn uses graph 1Hz, three zones with steering rules on, cull on, and churn 1Hz × 5. All eight
runs and the six cold starts were valid and none was excluded. The two harness smoke runs (`smoke/`) are excluded
as trials. Raw data: [performance/qualification-evidence.tar.gz](performance/qualification-evidence.tar.gz)
(index with SHA-256). Derived data: [performance/comparison.json](performance/comparison.json).

Paired B/A ratios. Lower throughput is worse; higher latency or backlog growth is worse.

| Profile, measure | A1, A2 | B1, B2 | B/A pair 1, 2 | Direction |
| --- | --- | --- | --- | --- |
| stable, offered/s | 5,999.5, 5,999.0 | 5,999.3, 5,999.5 | 1.000, 1.000 | matched load |
| stable, accepted/s | 5,999.5, 5,999.0 | 6,000.4, 6,000.6 | 1.0002, 1.0003 | both new better (separated) |
| stable, committed writes/s | 2,533, 2,518 | 3,690, 3,633 | **1.457, 1.443** | both new better than both old (separated) |
| stable, backlog growth/s | 3,466, 3,481 | 2,310, 2,367 | 0.666, 0.680 | both new better (separated) |
| stable, e2e p50 s | 24.73, 24.12 | 15.43, 16.15 | 0.624, 0.669 | both new better (separated) |
| stable, e2e p99 s | 63.83, 63.61 | 32.40, 32.43 | 0.508, 0.510 | both new better (separated) |
| churn, offered = accepted/s | 409.97, 409.43 | 409.94, 409.96 | 0.99994, 1.0013 | no repeatable direction (pair 1 lower, pair 2 higher) |
| churn, committed writes/s | 414.97, 414.48 | 414.96, 414.99 | 0.99999, 1.0012 | no repeatable direction (pair 1 lower, pair 2 higher; both keep up) |
| churn, backlog growth/s | 0, 0 | 0, 0 | unknown (zero baseline) | equal in both pairs: 0 → 0 outstanding in all four |
| churn, e2e p50 s | 0.116, 0.110 | 0.065, 0.066 | 0.560, 0.603 | interpolated estimates: both new better (separated); all four in the (64, 128] ms bucket |
| churn, e2e p99 s | 0.304, 0.335 | 0.248, 0.249 | 0.816, 0.742 | both new better (separated) |

After review round 1, `comparison.json` was regenerated from the same archive. One verdict changed: churn backlog
growth went from "no repeatable direction" to "equal in both pairs", which matches what this table already said.
Every other verdict, ratio and floor is unchanged. All eight runs' p50 and p99 are uncensored histogram estimates:
`load.py` interpolates inside the bucket that holds the quantile, and none is above the top finite bucket (524 s).
Every stable p50 and p99 and every churn p99 lies in a different bucket on A than on B (stable p50 (16.4, 32.8] s on A,
(8.2, 16.4] s on B; stable p99 (32.8, 65.5] s and (16.4, 32.8] s; churn p99 (256, 512] ms and (128, 256] ms), so the
buckets alone order them. The churn p50 does not: all four medians lie in (64, 128] ms, and the B < A ordering rests on
interpolation inside that bucket. What the buckets do show is that B commits more writes within 64 ms: 49.4% and
48.9% of churn writes on B, against 29.8% and 31.3% on A (raw bucket deltas, end minus start scrape).

Stable is an overload on both arms: about 6,000/s offered against roughly 2,500 (A) and 3,700 (B) committed. The
gain is in how far behind each falls, not a keep-up result. Churn keeps up on both arms.

**Hard floors on B (D5): all pass** (`target_hard_floors` in `comparison.json`):
- Physics 29.997–30.018 FPS with 0 missed NATS ticks. Maximum frame gap was 37–46ms on B and 38–46ms on A.
- Churn committed equals offered within 1.3%, with an end backlog of 0.
- WebSocket deficit is 0.
- Boid-state SHA-256 at the required ticks 300–1800 (step 300) is present in all four stable runs and **identical across
  them, A and B** (correctness; `stable_seeded_hash_comparison.verdict` is `identical`, with no missing tick). Tick 2100
  also matches.

**Carried WebSocket behavior (D5), measured against the frozen behavior:**

| | A (4 runs) | B (4 runs) |
| --- | --- | --- |
| Disconnects in window | 1 per run, close 1006 at connection age 60.0s | none; the connection lived 64.97s and was closed 1000 by the observer at the end |
| Reconnect delay | 0.501–0.503s | n/a |
| Max frame gap | 0.533–0.567s | 0.038–0.066s |
| Whole-window tick deficit | 15, 15, 15, 16 | 0, 0, 0, 0 |

The 60-second read-deadline disconnect from #20's floor no longer reproduces on SemEngine. A still shows it.

Firing-cap warnings appear only on A (2 and 24 per churn run). B's steering publishes are uncapped (#29 D2), and B
never wrote a capped-action series.

## Cold starts at graph 30Hz (hold 2, D4)

These are three interleaved runs per arm with no readiness admission: the dial is at 30Hz from process start, with a
30s window. **All six:**
- every component was started and healthy at the end;
- both providers reported `bootstrap_complete` 1;
- writes committed throughout (A 2,533–2,593/s, B 3,573–3,742/s; physics 29.99–30.03 FPS);
- no `no responders`, `circuit` or `not connected` log line;
- the process exited 0.

The frozen-pin failure (shared-pin design D8) did not reproduce on either arm on this broker. In every sample the
readiness gauges read 0 (`building`), with ingest lag rising to 108–113k (B) and 167–169k (A). The same gauges also
read 0 throughout every 1Hz churn run on both arms, and after the demo's broker restart at 1Hz. The gauge reports 0
under any continuous load, so D6's "reach full readiness" cannot be met under load by either substrate. The judge
kept hold 2 open with full readiness unproved (PR #55 comment 7392393605). The reproduction is filed as
[SemEngine #871](https://github.com/C360Studio/semengine/issues/871). In the 1Hz churn runs, graph-ingest `lag`
climbs about 4.7/s while the ENTITY consumer has 0 outstanding.

## Restart cases (D6, D7 host/operations)

Both arms used a fresh broker and 30 boids at 1Hz. The first run is in the main archive; the round 1 rerun, again on
a fresh broker, is in [performance/operations-r2/](performance/operations-r2/). Every probe passed again in the
rerun. The warm-restart row below comes from the rerun, because the first run judged only the event count.

| Probe | A | B |
| --- | --- | --- |
| Fresh startup | 30 boids, ENTITY_STATES 30 | same |
| Process restart, retained broker | re-adopts 30 boids; 30 keys (seq 30 → 60) | same |
| Warm-restart watermark (#765), 35 samples from about 1.2s after restart | progress: indexed revision +1,050; longest flat span with work outstanding 4.07s (threshold 10s); outstanding max 30, final 16 | progress: +1,050; longest flat span 4.08s; outstanding max 30, final 16 |
| Broker restart, retained storage | seq 1110 retained; graph writes resume to 1140 | same |
| Index progress after broker reconnect | 1110 → 1120 | 1140 → 1143 |
| SIGTERM | exit 0, 0.04s | exit 0, 0.04–0.08s |
| SIGTERM during stalled NATS handshake | exit 1 after 5.03s (dial timeout) | exit 1 in 0.004s |
| Occupied API port (IPv4 + IPv6) | exit 1 in 0.17s, explicit bind error | exit 1 in 0.12s, explicit bind error |

#765 was not observed at 30 boids over a 35s window (graph-index `indexed_revision` against `target_revision`). The upstream plateau was at 41.5k entities, so this workload
does not reach that size.

## Browser pass and `task demo` (B)

`task demo` ran end to end from an archive of `84eb826`, on its own broker (`semboids-demo-nats`)
([demo/demo.log](demo/demo.log)). About 5 seconds earlier, a first direct `bash scripts/demo.sh` run had created that
broker. I stopped that run to rerun through `task demo`, so line 6 reads "NATS already running". Nothing else used
the broker, and I removed it afterwards. In the browser
([observations](browser/observations.json); [screenshots](browser/)):
- both panes rendered, with flock colours;
- Predator off and on was reflected in the backend log and `/boids/rules`;
- spawn took 200 → 225 boids, with 0 refused;
- the dial went 1 → 5 → 1;
- 2 culls ran with 0 reclaim failures and 0 fence errors.

After a backend restart, the screenshot at about +13s still showed the last pre-restart frame. A page read at about
+15s showed the new process's frames. That is an observer timing, not a measured reconnect delay, and no screenshot
of the recovered state was taken then. After a broker restart, frames and graph
writes resumed. I did not read the browser console. The task exited 143 because I stopped it with SIGTERM.

## D7 capabilities

| Capability | Evidence at B | Result |
| --- | --- | --- |
| Graph mutation/ingest | gates; stable/churn committed writes; cold starts | qualified; better than A at the stable overload, no repeatable direction in churn (both keep up) |
| Relationship correctness | neighbor reconcile and empty-clear integration tests (#26); cull-fence tests; graph pane | qualified (integration tests) |
| Rules | churn runs with steering on: `predator-flee`/`clear` fired 264 and 146 times; live toggles | qualified |
| Lifecycle | 225 spawns per churn run, 0 refused; re-adoption on restart; demo culls and reclaims | qualified; churn windows had 0 culls on B (see below) |
| Clustering | graph pane flock colours (#27) | qualified (browser observation) |
| Transport | WebSocket deficit 0; frames after both restarts; graph pane redrawn after the broker restart | qualified; better than A |
| Host/operations | restart, cancellation and port-conflict probes; `task demo` | qualified |
| Measurement | D1/D2 tools, mutation checks, missing families listed | qualified |

## Holds

| Hold | Measured at B | Disposition |
| --- | --- | --- |
| 1. Delayed-snapshot resurrection | `TestReclaimedBoidRejectsDelayedPreCullSnapshot` and `TestReusedBoidIDWaitsForItsPredecessorsDelete` pass in the uncached race integration suite. Churn and demo show 0 reclaim failures and 0 fence errors. | Closed under D6. The workload barely exercises it: B's churn windows saw 0 culls (A: 0 and 2) and the demo saw 2. |
| 2. Cold start at 30Hz | 3/3 cold starts started, healthy, bootstrapped and committing writes, with no no-responder or circuit log. Readiness gauges were 0 (`building`) in all 11 scrapes of each, and in every scrape of all four 1Hz churn runs, on both pins. | **Waived by the owner** ([#30 comment](https://github.com/C360Studio/semboids/issues/30#issuecomment-7392597411), 2026-12-03, relayed by the coordinator). Full readiness stays unproved (judge, PR #55 comment 7392393605); [SemEngine #871](https://github.com/C360Studio/semengine/issues/871) stays open upstream. |
| SemEngine #836 (RULE_STATE growth) | RULE_STATE records per churn run: B 978 → 1,911 and 998 → 2,426 (A 826 → 1,365 and 1,022 → 2,716) | **Waived by the owner** ([#30 comment](https://github.com/C360Studio/semboids/issues/30#issuecomment-7392580342), 2026-12-03, relayed by the coordinator; the upstream issue stays open) |
| SemEngine #867 (missing applied-sequence record held silently) | `reclaims_pending` max 0 and final 0 in both B churn runs; no applied-sequence warning (only a benign orphaned-port finding and the handler registration line). These observations cannot tell a missing record from ordinary waiting. | **Waived by the owner** ([#30 comment](https://github.com/C360Studio/semboids/issues/30#issuecomment-7392580342), 2026-12-03, relayed by the coordinator; the upstream issue stays open) |
| SemEngine #765 (index plateau after warm restart) | the watermark advanced 1,050 revisions; the longest flat span with work outstanding was 4.08s, at 30 boids over 35s (rerun) | not observed; not a hold |

## Observations not attributed

- **0 culls in B's churn windows (A: 0 and 2; floor: 1 and 6).** `predator-cull` fires on a lingered boid. On A,
  steering stops after three firings (the cap), so boids can linger. #29 made B's steering uncapped. That is the
  likely cause, but it is not proven here. The cull path did run on B in the demo (2 culls, clean reclaim).
- **Graph-pane edges.** After the demo's broker restart the graph pane drew more long edges across the pane
  ([screenshot](browser/03-after-broker-restart.png)). These are probably neighbor edges across the world's wrap
  edge, drawn at real positions. This was not investigated, and UI source is unchanged by the port.

## Reproduce

```sh
git archive f0d9ce7 | tar -x -C /tmp/A && git archive 84eb826 | tar -x -C /tmp/B
(cd /tmp/A && go build -trimpath -o /tmp/semboids-A ./cmd/semboids)
(cd /tmp/B && go build -trimpath -o /tmp/semboids-B ./cmd/semboids)
python3 scripts/qualification/campaign.py --baseline-binary /tmp/semboids-A --baseline-source /tmp/A \
  --target-binary /tmp/semboids-B --target-source /tmp/B --out /tmp/runs/campaign
python3 scripts/qualification/aggregate.py /tmp/runs/campaign --out /tmp/runs/comparison.json
python3 scripts/qualification/operations.py --binary /tmp/semboids-B --source /tmp/B --substrate semengine \
  --label operations-target --out /tmp/runs/operations/target
```

Not checked: the browser console; frames lost during the demo's broker outage; the A arm's UI. Residual risk: two
pairs per profile on a host not proven exclusive; the reclaim path under churn load on B is shown by tests and the
demo, not by the campaign.
