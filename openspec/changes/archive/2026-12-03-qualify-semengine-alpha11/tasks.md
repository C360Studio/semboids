## 1. Approval

- [x] 1.1 Judge approved `proposal.md` and `design.md` together (D1–D7; Q1–Q2 ruled on PR #55, comment 7391230588).

## 2. Measuring tools (D1, D2)

- [x] 2.1 Sweep reads `semengine_` families and lists absent ones. Premise: `cmd/sweep/main.go:331-343` (`sumSeries`
  returns 0 when absent), `:507-547` (`semstreams_` names), `:568-569` (validity checks only the tick counter).
  Check: table test over `summarize` with a literal scrape holding one positive sample per family (each delta and
  rate a hand-derived literal) and an empty scrape (every needed family listed, window invalid); mutation check
  reports `detection` for a renamed family and for dropping the presence check.
  Done: `TestSummarizeReadsSemEngineFamilies`, `TestSummarizeListsMissingFamilies`; `scripts/ateam mutate`
  `detection` ×2 (ingest family renamed to `semstreams_`; `len(neededMissing) == 0` dropped).
- [x] 2.2 Harness takes `--substrate semstreams|semengine`; one suffix table builds `COUNTERS`, the admission gauges
  and the poison and WebSocket names. Premise: `scripts/qualification/load.py:22-37,173-174`, `analyze.py:131-132`,
  `operations.py:133,143`, `campaign.py:16-21`. `load.py` refuses a binary whose `go version -m` lacks the named
  module. Check: `test_review_guards.py` gains a literal SemEngine scrape (positive sample per family), the
  SemStreams case still admitted, a mismatched substrate refused, and absent families reported `missing`.
  Done: `test_semengine_families_read_positive_samples`, `test_substrate_must_match_the_binary`, readiness test over
  both substrates; copy-based mutants (cp + SHA-256, `load.py` unchanged) `detection` ×3 (misspelt family, guard
  accepting a second substrate, `missing_families` using `and`). `analyze.py` adds the D6 hold-row measures
  (RULE_STATE records, `reclaims_pending`, applied-sequence log lines) and WebSocket connection ages (D5);
  `operations.py` adds the warm-restart index timeline (D6, #765); `campaign.py` adds the cold starts (D4).
- [x] 2.3 Harness image is `nats:2.15.0-alpine@sha256:ac8f88a6…d8d4`, read from `internal/natstest/nats-image`
  (premise `load.py:21`). Check: manifest of the first run names it.
  Done: every manifest names `nats:2.15.0-alpine@sha256:ac8f88a6…d8d4`.

## 3. Ordinary gates at `84eb826`

- [x] 3.1 Native and Linux/amd64 build, gofmt, revive, vet, integration vet; uncached `-race` unit and real-NATS
  integration suites under `TZ=UTC`, at default parallelism. Check: counts reconciled by test name against the
  floor's 203 / 221 (`docs/migration/shared-pin/target/`), each added or removed test named with its PR.
  Done: all pass; 357 unit / 387 integration passes, 0 fail or skip; 7 / 10 floor names removed by #24 and #27
  (`docs/migration/semengine-port/qualification/gates/reconcile.json`).
- [x] 3.2 UI: `npm run lint`, `check`, `test`, `build` in `ui/`, stdout retained.
  Done: lint, check (0 errors, 0 warnings), Vitest 35/35, build (`docs/migration/semengine-port/qualification/ui/`).

## 4. Workload campaign (D3–D5)

- [x] 4.1 Build A at `f0d9ce7` and B at `84eb826`; record SHA-256 and `go version -m` of each.
  Done: A `3895adbb…`, B `67f68281…` (`-trimpath`, from `git archive`).
- [x] 4.2 A1 B1 A2 B2 stable, then churn, per D4; zone steering rules on in churn. Each run polled live; a run
  wedged past twice its expected step is aborted and recorded.
  Done: eight valid runs, none excluded; polled every 30s, none wedged (`performance/comparison.json`).
- [x] 4.3 Three cold starts per arm at graph 30Hz, interleaved (PR #12's startup item, SemStreams #1447).
  Done: 6/6 started healthy and committing, no no-responder/circuit log; readiness gauges 0 under load on both
  arms; the judge kept the qualification blocker open, full readiness unproved (PR #55 comment 7392393605); reproduction
  filed as C360Studio/semengine#871.
- [x] 4.4 Restart cases per arm (`operations.py`): process restart re-adopting managed boids; broker restart with
  retained storage; index progress after it.
  Done: all probes pass on both arms.
- [x] 4.5 Residual-risk measurements (D6): RULE_STATE records start → end per churn run; `reclaims_pending` max and
  end; applied-sequence warnings; index plateau after the warm restart.
  Done: see the report's hold table; #765 not observed at 30 boids.

## 5. Browser and demo

- [x] 5.1 Browser pass on B: both panes, flock colors, rule toggles, spawn, dial, reconnect after a broker or
  process restart; screenshot and observations retained.
  Done: `docs/migration/semengine-port/qualification/browser/`.
- [x] 5.2 `task demo` end to end on its own broker; log retained.
  Done: `docs/migration/semengine-port/qualification/demo/demo.log`; demo broker removed afterwards.

## 6. Report and review

- [x] 6.1 `docs/migration/semengine-port/qualification/README.md` per D7; raw evidence `tar.gz` and
  `SHA256SUMS.json`; each defect found filed (SemEngine upstream, SemBoids as an issue) and linked.
  Done: no defect established; two unattributed observations listed in the report.
- [x] 6.2 Independent cross-provider Go and Svelte review of the evidence.
  Done: codex (gpt-6.2-astra, high) APPROVE at `aa6e14c` (round 3, PR #55 comment 7392929328).
- [x] 6.3 Disposition table: each qualification blocker closed, or filed in SemEngine and waived by the owner by number.
  Done: hold 1 closed; SemEngine #836 and #867 waived (#30 comment 7392580342), #871 / hold 2 waived (#30 comment
  7392597411); #765 not observed.
- [x] 6.4 Archive this change after the approving review record.

## 7. Review round 1 (REQUEST CHANGES at `eeb3c01`, codex gpt-6.2-astra high, comment 7392444950)

- [x] 7.1 The sweep requires and reads only `stream="ENTITY",consumer="graph-ingest-entity-wildcard"` at both scrapes
  (`cmd/sweep/main.go` `ingestBacklog`, `hasSeries`). Check: `TestSummarizeReadsOnlyGraphIngestBacklog` (an unrelated
  series only at one endpoint; a present zero beside a busy second consumer); mutation `detection` ×2.
- [x] 7.2 `aggregate.py`: a missing rate, a zero baseline or a missing floor input is unknown, and the other results
  survive. Check: `test_unavailable_rates_are_unproved_and_other_results_survive`; archive-copy replay; mutation
  `detection` ×2.
- [x] 7.3 Histogram lower-bound flags are carried into the comparison, so a censored quantile is unproved. The required
  hash ticks 300–1800 are checked in all four runs, with a missing tick reported apart from a mismatch. Check:
  `test_censored_quantiles_are_unproved_not_equal`, `test_stable_hashes_report_missing_ticks_apart_from_mismatches`;
  mutation `detection` ×2. The regenerated comparison changed one verdict (churn backlog growth: "equal in both
  pairs").
- [x] 7.4 The #765 probe judges `indexed_revision` against `target_revision` (a plateau is the watermark flat with work
  outstanding for at least 10s). Check: `test_warm_restart_judges_the_watermark_not_events` (a flat watermark with
  rising events; two early advances then a stall); mutation `detection`; rerun on fresh brokers, both arms
  `progress` (`performance/operations-r2/`).
- [x] 7.5 Report: hold-2 row (`710812a`), demo broker provenance, the backend-restart screenshot de-duplicated and
  labelled as an observer timing, and added tests attributed to their PRs (`gates/reconcile.json`).

## 8. Review round 2 (REQUEST CHANGES at `4cab20d`, codex gpt-6.2-astra high, comment 7392767100)

- [x] 8.1 `aggregate.py` computes each pair's ratio from its own two values and censor flags: a censored pair's ratio
  is null and its runs are named even when the other pair is missing; an unaffected pair keeps its ratio. Check: the
  combined case (pair 1 censored, pair 2 missing yields `[None, None]`, not `[1.0, None]`) and a one-pair-censored
  case in `test_censored_quantiles_are_unproved_not_equal`; mutation `detection` ×2; archive replay reproduces
  `comparison.json` byte for byte.
- [x] 8.2 Report: churn throughput reads "no repeatable direction" (committed B/A 0.99999, 1.0012; accepted 0.99994,
  1.0013); percentiles are "uncensored histogram estimates"; the churn p50 ordering is qualified (all four medians in
  the (64, 128] ms bucket), checked against the raw bucket deltas and `comparison.json` → `directions.churn`.
- [x] 8.3 `gates/reconcile.json`: full Git commit subjects; each suite's removal attribution filtered to its own
  removed tests.
