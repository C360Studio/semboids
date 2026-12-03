## 1. Approval

- [x] 1.1 Owner approves `proposal.md` and `design.md` together.

## 2. Baseline

- [x] 2.1 At `1fbc86a`, record test and subtest pass counts for `go test -race -count=1 -json -tags=integration
  ./...` (premise: `docs/migration/shared-pin/target/README.md:22`, 221 at the frozen pin). Check: the count and
  commit are quoted in the PR body.

## 3. One list

- [x] 3.1 Add `internal/payloads` with `Register(reg *payloadregistry.Registry) error` calling, in order,
  `message.RegisterPayloads`, `lifecycle.RegisterPayloads`, `zone.RegisterPayloads`, `boidgraph.RegisterPayloads`
  (design D1a, D2a; premises `internal/zone/payload.go:105`, `internal/boidgraph/payload.go:129`). Check:
  `go vet ./internal/payloads/`.
- [x] 3.2 Unit test citing the new Requirement: `Register` on a fresh registry yields exactly the keys
  `core.json.v1`, `lifecycle.harness.v1`, `boids.zone.v1`, `boids.boid.v1` (literal oracle from the four
  registrations' Domain/Category/Version), and a second `Register` on the same registry returns an error (SemStreams `payloadregistry/registry.go:163-168`). Check:
  `task mutate:check` on `internal/payloads` reports `detection` for each dropped call.

## 4. Switch callers

- [x] 4.1 `cmd/semboids/main.go:172-181` calls `payloads.Register` once; drop the `payloadbuiltins` import.
- [x] 4.2 Replace `payloadbuiltins.Register` (and the following `boidgraph.RegisterPayloads`) in the six
  `internal/boidgraph/*_test.go` files and the two `internal/sim/*_integration_test.go` files with
  `payloads.Register`; in `internal/zone/ingest_integration_test.go:35` call `message.RegisterPayloads` before the
  existing `RegisterPayloads`. Check: `grep -rn payloadbuiltins --include='*.go' .` prints nothing.
- [x] 4.3 Add `// spec:` citations to every changed test the `--base` gate flags. Check: `task test:spec`.

## 5. Verification

- [x] 5.1 Re-measure 2.1's count on the branch head; it matches.
- [x] 5.2 `task verify` passes; with `task dev:nats:start`, `task dev:backend` and `task dev:ui` running, the flock
  pane at `http://localhost:5173` shows moving boids and the three zones, and the graph pane shows community-colored
  nodes. Check: commit, commands and observation recorded on the PR.

## 5a. Review round 1 (codex gpt-6.2-astra, high, at `8e5e024`: REQUEST CHANGES)

- [x] 5a.1 Task 5.2 named a nonexistent `task dev` and was ticked without a browser check: reword it to the existing
  dev commands, run them, observe both panes, and record the observation on PR #42.

## 6. Close

- [x] 6.1 After the approving review record, archive this change in a document-only commit.
