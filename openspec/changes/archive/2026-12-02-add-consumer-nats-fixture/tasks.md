## 1. Approval

- [x] 1.1 Judge approved `proposal.md` and `design.md` together.

## 2. Baseline

- [x] 2.1 At `1fbc86a`, record each lane's passing tests by package and full test or subtest name, and totals, from `go test -race -count=1
  -json ./...` and the same with `-tags=integration` (premise: `docs/migration/shared-pin/target/README.md:21-22`,
  203 / 221 at the frozen pin). Check: both totals and the commit are quoted in the PR body; name lists attached.
  Done: 269 plain / 287 integration passes, zero fail or skip, `TZ=UTC`, on a tree whose Go files equal `1fbc86a`.

## 3. Fixture

- [x] 3.1 Add `internal/natstest/nats-image` holding `nats:2.15.0-alpine@sha256:ac8f88a6…` (design Q1, ruled D2(a)), and `internal/natstest` with
  `New(t)` and `CreateStream(t, c, name, subjects...)` per design D3 (premises: SemStreams
  `natsclient/test_client.go:759-762,854-871,919-930`). Check: `go vet -tags=integration ./internal/natstest/`.
- [x] 3.2 Exactly two top-level tests, no `t.Run` subtests, each with a `// spec:` citation of the new Requirement:
  an untagged unit test that the image line matches `^nats:[^@]+@sha256:[0-9a-f]{64}$` (runs in both lanes), and a
  `//go:build integration` test that `New` returns a client with JetStream reachable
  and `CreateStream` yields max age 1 h, max bytes 64 MiB, discard-old (literal oracle). Check: `task mutate:check`
  on `internal/natstest` reports `detection` for the bounds. Done: `ateam mutate` has no `-tags`, so the
  integration-only bounds mutant (`64 << 20` → `32 << 20`) ran through the same `go test -overlay` by hand:
  detection (`MaxBytes = 33554432, want 67108864`), source SHA-256 unchanged; the image-line mutant ran through
  `ateam mutate`: detection.

## 4. Convert callers

- [x] 4.1 Replace `natsclient.NewTestClient` in the 12 files listed in design Context; drop `tc.BucketPrefix` at
  `internal/api/graphstream_fanout_integration_test.go:101,286`. Check: `grep -rn 'NewTestClient\|WithE2EDefaults\|
  WithStreams\|TestStreamConfig\|natsclient.TestClient' --include='*.go' .` prints nothing.
- [x] 4.2 Add `// spec:` citations to every converted test the `--base` gate flags. Check: `task test:spec`.
- [x] 4.3 CI pre-pull reads the image line (`.github/workflows/ci.yml:47-48`, design D4). Check: `go test
  ./test/contract/` passes.

## 5. Verification

- [x] 5.1 Re-record 2.1 on the branch head and compare per design Q2 (ruled (a)), keyed by package and full test or
  subtest name: every baseline pass passes in its lane; zero failed or skipped tests; the only new names are task
  3.2's, so the plain lane is baseline +1 and the integration lane baseline +2, reported separately. A lost baseline
  pass fails this task whatever its explanation. Done: plain 269 → 270 (+`TestImageIsDigestPinned`), integration
  287 → 289 (+`TestImageIsDigestPinned`, +`TestNewServesJetStreamAndBoundedStreams`), lost 0, fail/skip 0.
- [x] 5.2 `task verify` passes; the broker image matches the one #20 records. Done: `TZ=UTC task verify` passed
  (Go, UI, Governance); PR #38 at `9155528` records the same digest (`docs/migration/semengine-port/README.md:108,112`).

## 6. Review round 1 (REQUEST CHANGES at `9323aa8`, PR #39 comment 7363347427)

- [x] 6.1 Drop `natsclient.WithHealthInterval(0)` from `internal/natstest/natstest.go:82`: it is undefined in SemEngine
  `v0.1.0-alpha.10`, so the fixture would not carry across the swap. Check: both race lanes rerun on the frozen pin and
  compared per design Q2; a scratch copy outside the checkout, import path switched to SemEngine, builds and vets.
  Done: lanes unchanged from round 0 (plain 269 → 270, integration 287 → 289, lost 0, fail/skip 0); scratch module
  `/tmp/natstest-probe` on `v0.1.0-alpha.10` (go1.26.11, nats.go v1.55.0, testcontainers-go v0.45.0) passes `go vet`
  in both tag sets and `go test -race -tags=integration`.

## 7. Close

- [x] 7.1 After the approving review record (round 2 APPROVE at `375e790`, PR #39 comment 7363560676), archive this change in a document-only commit.
