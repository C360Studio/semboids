# Proposal: Swap to SemEngine alpha.10 and Rewrite the Composition Root

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:bbf871acceec

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- When the graph pane's live views start, each runs on a goroutine the API service owns and waits for at shutdown; a
  view that cannot open yet keeps retrying as today, and a view lost after it was live stays down as today, rather than
  quietly reconnecting.
- When the simulation needs to spawn or cull boids, it receives the lifecycle manager from the program that starts it,
  built once before any component; nothing else changes about spawning.
- When components are registered, each is registered directly, and the simulation's live controls are captured the
  way they are today.
- Until #29, the rule processor is not built: zone rules do not run and rule toggles answer "not available"; #25
  says so in the UI.
- When a test breaks because of work another port issue owns, it is skipped with that issue's number, or deleted if
  it can no longer compile because the feature is gone, and every such test is listed in the pull request.
- When the program shuts down, it stops services first, then configuration, then the profiler, then the broker
  connection, each with its own time limit.
- Milestone 2 lands on a new `semengine-port` branch, as ruled on Q1: you first turn CI and the merge gate on for
  it in a small change to `main`, cut the branch, and extend the required-checks rule to it; issues close by hand.

## Why

SemEngine `v0.1.0-alpha.10` (#35) is the pin for milestone 2 of #16. The compiled crosswalk (#20) shows 29 production
compile errors and four changes that compile and fail at run time. The SemStreams module path has to go in one change:
no commit may import both modules, and the swap moves goroutine and context ownership at boot and shutdown, the class
PR #12 already fixed one teardown race in.

## What Changes

- `go.mod`: `github.com/c360studio/semengine v0.1.0-alpha.10`, `go 1.26.11`, `nats.go v1.55.0`,
  `client_golang v1.25.0`; every import renamed; no `semstreams` package in `go list -deps ./...`.
- Graph views run with `Run(ctx)` under supervisors the API service joins at Stop (design D1).
- The lifecycle manager reaches the sim through a factory closure (D2); registration is direct (D3).
- `processor/rule` leaves the build until #29 (D4).
- Metrics register through `metric.RegisterOrGet`; `UnmarshalEntityState` takes the key; `config.Manager.Stop(ctx)`;
  `MaybeStartPProf` with a logger and a `Shutdown` on exit (D6); the nil option to `NewBaseServiceWithOptions` goes.
- Test fixtures follow (`types.PlatformMeta`, `semengine.graph.mutation` ports in test configs, `Register`).
- `migration-qualification`: one requirement modified (the port branch uses SemEngine only), one added (host-owned
  goroutines and the lifecycle manager on SemEngine).

## Non-goals

`configs/flock.json` and the environment prefix (#25); neighbor reconcile source (#26); flock communities (#27);
zone steering (#29); metric consumer names and qualification (#30); the cull fence (#37). Physics does not move.

Closes #24.
