# Design: Consumer-Owned NATS Test Fixture

Drafted by claude (opus, high) on 2026-12-02. Claims read in this run at SemBoids `1fbc86a`, SemStreams
`8b99efe9c66a` (module cache) and SemEngine tag `v0.1.0-alpha.10`.

## Context

- Call sites (`grep -rn NewTestClient`): `internal/boidgraph/{probe:75, debug_index:25, migration:36,
  neighbor_empty_verify:48, clustering_spike:141, snapshot:32}`, `internal/zone/ingest_integration_test.go:25`,
  `internal/api/{graphstream:26, graphstream_fanout:41}`, `internal/sim/{roundtrip:66, cull:105, integration_test:22}`.
  All carry `//go:build integration`. Options used: `WithE2EDefaults` (10 files), `WithStreams` of `ENTITY` on
  `entity.>` (8), none (`internal/sim/integration_test.go:22`). Fields used: `tc.Client` everywhere and
  `tc.BucketPrefix` at `internal/api/graphstream_fanout_integration_test.go:101,286`, always empty because no caller
  passes `WithBucketPrefix`.
- What `NewTestClient` does today (SemStreams `natsclient/test_client.go`): image `"nats:" + natsVersion` (`:417`)
  defaulting to `2.14-alpine` (`:598`); one container per call with `t.Cleanup` (`:854-871`); client built with
  `WithMaxReconnects(0)` and `WithHealthInterval(0)` (`:759-762`); streams bounded at 1 h, 64 MiB, discard-old
  (`:919-930`). `WithE2EDefaults` sets a 10 s client timeout, 60 s start budget, JetStream and KV
  (`test_options.go`).
- The frozen-pin gate ran 221 integration test and subtest passes on `nats:2.14-alpine` digest `sha256:4063edae…`
  (`docs/migration/shared-pin/target/README.md:22,28-29`).
- CI pre-pulls `nats:2.12-alpine` (`.github/workflows/ci.yml:47-48`), an image no test uses.
- `testcontainers-go v0.40.0` is already in the closure as indirect (`go.mod:78`).
- SemEngine: no exported fixture (`docs/test-infrastructure.md:158-161`); the consumer picks a testcontainers
  container on SemEngine's pinned image or an embedded `nats-server/v2` (`:186-189`). Its pin is
  `nats:2.15.0-alpine@sha256:ac8f88a6…` (`internal/harness/natsfixture/nats-image`, last line).
- Precedent: semteams `internal/natstest/natstest.go` (393 lines, semteams#400) adds a free-port retry, a JetStream
  probe, log capture and a container sweep.

## Goals / Non-Goals

Goals: no SemBoids file calls a removed fixture helper; unchanged test and subtest counts under `-race` with and
without `-tags=integration`; one spelling of the broker image shared by the fixture and CI. Non-goals: see proposal.

## Decisions

**D1. Broker source.** (a, recommended) testcontainers container, as today. Cost: about 100 lines; Docker stays
required; same binary the image ships, so the image pin is meaningful. (b) Embedded `nats-server/v2` in-process.
Cost: a new direct dependency with a large closure; no Docker; the server version is a Go module, so "the image #20
records" cannot apply, and it forecloses testing the shipped image. Seam: a developer calls `natstest.New(t)` and
never sees which; doing nothing leaves 12 files that fail to compile at the swap.

**D2. Broker image — ruled (a), see Q1.** (a, recommended) SemEngine's digest-pinned `nats:2.15.0-alpine@sha256:ac8f88a6…`: the image
SemEngine's graph components are proven against, carried unchanged across the swap. Risk: the count comparison
changes the fixture and the server version at once. (b) Keep `nats:2.14-alpine` at digest `4063edae…`: isolates the
fixture swap against the 221-pass baseline; the image then moves at #24, a second variable change there. (c)
`nats:2.12-alpine` (dev broker): matches neither fixture history nor SemEngine. Whatever #20 records wins (issue
#21 *Done when*). Seam: the image is one line in `internal/natstest/nats-image`; editing it moves fixture and CI.

**D3. Fixture surface.** (a, recommended) `New(t testing.TB) *natsclient.Client` (JetStream always on, 10 s
client timeout, 60 s start budget) plus `CreateStream(t, c, name, subjects...)` with the bounds above. Call-site
diff: `tc.Client` becomes the returned client, `tc.BucketPrefix` is dropped (always empty), `WithStreams` becomes one
`CreateStream` line. (b) Mirror SemStreams' `TestClient` struct and option set. Smaller call-site diff, but it
re-exports a retired API shape and keeps unused options alive. Seam: a new integration test calls `natstest.New`.

**D4. CI pre-pull.** (a, recommended) `docker pull "$(cat internal/natstest/nats-image)"`, one spelling. (b) Drop
the step and let testcontainers pull lazily: simpler, but the first test then pays the pull inside its start budget.

## Risks / Trade-offs

- One container per test keeps today's cost and the macOS Docker Desktop host-port loss SemEngine documents; marked
  `// shortcut:` with "upgrade when a port-loss flake is filed".
- Under D2(a), a lost baseline pass can be diagnosed by rerunning with the image line set to the 2.14 digest; the
  diagnosis explains it but never excuses it: any lost baseline pass fails the change (Q2).
- Fixture correctness is proven mainly by the 12 converted suites; its own tests cover the image line being
  digest-pinned and the stream bounds (literals from the Context above).

## Migration Plan

Record each lane's passing test and subtest names at `1fbc86a` first (`go test -race -count=1 -json ./...`, with and
without `-tags=integration`), add the package, convert the files, delete nothing else, re-record on the head and
compare per Q2. Rollback is a revert.

## Open Questions

- **Q1 (closed): which broker image?** Ruled D2(a) by a judge, codex (gpt-6.2-astra, high), in a PR #39 comment
  (2026-12-03, read at `ac6cf15`): pin
  `nats:2.15.0-alpine@sha256:ac8f88a6494bffc2c2a5289a0ca61cb28a9145c11ba5677cf24265d07f46d8d4`. The fixture must
  still match the image #20 records (PR #38 had recorded none at `fa97f2d`); if #20 records another image, this design
  is revised to it and resubmitted for approval. A rerun on the 2.14 digest diagnoses a lost pass; it does not excuse one (Q2).
- **Q2 (owner ruling): what does "same test and subtest counts" mean once the fixture adds its own tests?** Issue #21
  asks for equal counts, but task 3.2 adds one unit and one integration test, so totals rise even when nothing is
  lost (approval judge, PR #39 comment 2026-12-03T00:09:34Z). (a, recommended) Change the criterion to a name rule:
  in each lane (race unit; race integration) every test and subtest name passing at `1fbc86a` passes at the head; no
  test fails or skips; names new at the head are exactly the fixture tests task 3.2 lists, reported separately, so
  head total = baseline total + that list; any lost baseline pass fails, explained or not. Stronger than equal totals,
  which a lost test plus an added one would satisfy. Owed by the owner if chosen: edit issue #21's *Done when* to
  match. (b) Keep equal totals literally: the fixture's checks add no `Test` or `t.Run`, folding the digest check into
  `TestCIWorkflowGate` (`test/contract/workflow_gate_test.go:415`) and the bounds check into an existing integration
  test. Issue text unchanged, but two checks hide under unrelated names. Under (b) the spec scenario reverts to equal
  totals and tasks 3.2 and 5.1 follow it.
