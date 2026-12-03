# Proposal: Qualify SemBoids on SemEngine alpha.11

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:4d8069186ba5

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- When the qualification runs the old and the new build side by side, each run is told which substrate it measures
  and refuses to start if the build disagrees, so a series that lost its name shows as missing instead of zero.
- When a measured series is absent from a scrape, every measuring tool says "missing"; the sweep marks its window
  invalid when a series it needs is missing, and reports the rejection series as missing rather than zero.
- Both builds run against a fresh, throwaway broker per run, on the broker image SemEngine tests on; the local
  development broker and its old data are never touched.
- The comparison repeats the earlier method run for run (two interleaved old/new pairs each of the steady and the
  churn load, zone steering on in churn), and adds three cold starts at full load per build for the startup hold.
- For each throughput and latency measure, the report gives both new-to-old ratios and which way each pair moved:
  lower throughput is worse, higher latency is worse. When both pairs worsen but the old and new runs overlap, it
  says "both pairs worsened"; it says "both new runs worse than both old" only when the two ranges separate in the
  worse direction. A failed floor (physics rate, keeping up under churn, no worse browser delivery) is reported on
  its own, and a flock-state mismatch between old and new is a correctness failure, not slowness. Any worse browser
  disconnect behavior is investigated even if it passes, and a missing required observation leaves the result
  unproved.
- The two SemEngine defects already filed (rule records growing under churn, #836; a missing applied-sequence
  record held silently, #867) are holds even if the runs show no effect: #30 cannot close until each is closed
  upstream or you waive it by number. A slow index after a warm restart (#765) becomes a hold only if reproduced.
- The report and its raw evidence go under the port's migration folder, with hashes, as the earlier one did.

## Why

#30 is the last gate in milestone "semengine-port 2": the whole workload, rules included, on `main` at SemEngine
`v0.1.0-alpha.11` (`84eb826`), against the frozen SemStreams baseline `f0d9ce7` and the #20 acceptance floor. The
#20 ledger also assigned #30 the metric-name mapping: every substrate series the measuring tools read is now
`semengine_*`, and they would record nothing without an error.

## What Changes

- `cmd/sweep` reads the `semengine_` families and reports absent families; `scripts/qualification` takes the arm's
  substrate, builds family names from one table, and cross-checks the binary's module list.
- The harness broker image moves to SemEngine's fixture pin; nothing else about the #28 method changes.
- A qualification report in `docs/migration/semengine-port/qualification/`: eight D7 capabilities, restart cases,
  cold start, ordinary gates reconciled by test name against the floor, UI gates, browser pass, `task demo`, raw
  evidence with hashes, hold dispositions.
- Specs: `ingest-telemetry` (MODIFIED: sweep validity, rejection names), `migration-qualification` (MODIFIED:
  comparison measurements).

## Physics hot path

Not touched. No production package changes; the measured binaries are built from `f0d9ce7` and `84eb826`.

## Non-goals

- Fixing any defect the runs find: each is filed (SemEngine upstream, SemBoids as an issue) and routed, never
  widened into this change.
- Clearing or reusing the `semboids-nats` dev broker. Opening milestone 4 (the owner's).
- Wiring the Python harness tests into CI.

Closes #30.
