# Proposal: Consumer-Owned NATS Test Fixture

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:6d44f1d4eb06

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- When an integration test needs a message broker, it starts one in a throwaway container, as today; running the
  integration tests still needs Docker, and no new broker library enters the build.
- When tests start that broker, they run the broker version SemEngine's own tests run, fixed by content so it cannot
  change underneath us; if the crosswalk records a different version for the port, this proposal is edited to match
  and comes back to you.
- When a test file is converted, it receives a ready connected client and a one-line way to create a stream, instead
  of a copy of the old helper's option set; each test file changes a few lines and keeps its assertions.
- When we check that converting the tests lost nothing, we compare test names rather than totals: everything that
  passed before must still pass, and the fixture's own new tests are listed separately. This replaces the issue's
  "same counts" wording, which the fixture's own tests would break; you update the issue's wording to match.
- When CI prepares for the integration tests, it downloads that same pinned broker, read from the one place the
  version is written, replacing today's download of an older version no test uses.

## Why

SemEngine ships no test broker: `natsclient.NewTestClient` and its options are gone, and its admission ledger rules
that a consumer's broker fixture is consumer-owned (`docs/admission-ledger.yaml:32-40` at `v0.1.0-alpha.10`;
C360Studio/semengine#568). SemBoids builds every real-NATS test broker through `NewTestClient` in 12 files (the issue
counted 23; `grep -rl NewTestClient` at `1fbc86a` finds 12). Replacing it on `main` now, against the frozen SemStreams
pin, removes one blocker from the `go.mod` swap (#24) and leaves the fixture unchanged across it.

## What Changes

- New internal test package `internal/natstest`: starts one JetStream-enabled NATS container per test from a single
  digest-pinned image line, returns a connected production `*natsclient.Client`, and closes the client before
  terminating the container on `t.Cleanup`; a helper creates bounded streams.
- The 12 integration test files switch from `natsclient.NewTestClient` to it; assertions are unchanged.
- CI's pre-pull step pulls the pinned image instead of `nats:2.12-alpine`.
- A new `migration-qualification` Requirement records that integration tests own their broker fixture.

The physics hot path is untouched; nothing here runs outside tests.

## Non-goals

- The development and performance broker (`task dev:nats:start`, still `nats:2.12-alpine`): #20 records which image
  the port's measurements qualify on.
- A shared per-package broker via `TestMain`, or SemEngine's port-loss retry and orphan sweep: one container per test,
  as today, so test behavior and counts stay comparable.
- Any SemEngine dependency, production code change, or SemStreams issue (no substrate gap: the client stays
  substrate-supplied).

Closes #21.
