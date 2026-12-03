## 1. Approval

- [ ] 1.1 Owner approves `proposal.md` and `design.md` together. Hold: OPEN-Q proposal awaits owner approval

## 2. Baseline

- [ ] 2.1 At `1fbc86a`, record each lane's passing tests by package and full test or subtest name, and totals, from `go test -race -count=1
  -json ./...` and the same with `-tags=integration` (premise: `docs/migration/shared-pin/target/README.md:21-22`,
  203 / 221 at the frozen pin). Check: both totals and the commit are quoted in the PR body; name lists attached.

## 3. Fixture

- [ ] 3.1 Add `internal/natstest/nats-image` holding `nats:2.15.0-alpine@sha256:ac8f88a6…` (design Q1, ruled D2(a)), and `internal/natstest` with
  `New(t)` and `CreateStream(t, c, name, subjects...)` per design D3 (premises: SemStreams
  `natsclient/test_client.go:759-762,854-871,919-930`). Check: `go vet -tags=integration ./internal/natstest/`.
- [ ] 3.2 Exactly two top-level tests, no `t.Run` subtests, each with a `// spec:` citation of the new Requirement:
  an untagged unit test that the image line matches `^nats:[^@]+@sha256:[0-9a-f]{64}$` (runs in both lanes), and a
  `//go:build integration` test that `New` returns a client with JetStream reachable
  and `CreateStream` yields max age 1 h, max bytes 64 MiB, discard-old (literal oracle). Check: `task mutate:check`
  on `internal/natstest` reports `detection` for the bounds.

## 4. Convert callers

- [ ] 4.1 Replace `natsclient.NewTestClient` in the 12 files listed in design Context; drop `tc.BucketPrefix` at
  `internal/api/graphstream_fanout_integration_test.go:101,286`. Check: `grep -rn 'NewTestClient\|WithE2EDefaults\|
  WithStreams\|TestStreamConfig\|natsclient.TestClient' --include='*.go' .` prints nothing.
- [ ] 4.2 Add `// spec:` citations to every converted test the `--base` gate flags. Check: `task test:spec`.
- [ ] 4.3 CI pre-pull reads the image line (`.github/workflows/ci.yml:47-48`, design D4). Check: `go test
  ./test/contract/` passes.

## 5. Verification

- [ ] 5.1 Re-record 2.1 on the branch head and compare per design Q2 (ruled (a)), keyed by package and full test or
  subtest name: every baseline pass passes in its lane; zero failed or skipped tests; the only new names are task
  3.2's, so the plain lane is baseline +1 and the integration lane baseline +2, reported separately. A lost baseline
  pass fails this task whatever its explanation.
- [ ] 5.2 `task verify` passes; the broker image matches the one #20 records.

## 6. Close

- [ ] 6.1 After the approving review record, archive this change in a document-only commit.
