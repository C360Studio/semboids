## 1. Approval

- [x] 1.1 Owner or judge approves `proposal.md` and `design.md` together.

## 2. Guard first

- [x] 2.1 D3: `componentregistry` unit test declares every component of `configs/flock.json` (enabled on the
  `RegisterAll` registry, disabled with `rule.Register` added) and asserts `graph-clustering` is absent. Premise:
  the probe in design Context. Check: it fails at `caba006`'s `configs/flock.json` naming the four refusals.

## 3. Configuration (`configs/flock.json`)

- [x] 3.1 `:123`, `:180`: `interface.type` → `semengine.graph.mutation`. Check: 2.1's `graph-ingest` case passes.
- [x] 3.2 `:240`: drop `delivery_mode`. Check: 2.1's `frames-websocket` case passes.
- [x] 3.3 `:317-386`: drop the `graph-clustering` block (D4). Check: 2.1 passes in full.
- [x] 3.4 `:201`: `rule-processor` `"enabled": false` (D1). Check: 2.1's disabled case passes.
- [x] 3.5 Mutation: restore `delivery_mode` in a copy (`cp` + SHA-256 before and after). Check: 2.1 reports
  `detection`; PR body records it.
- [x] 3.6 Found at the 6.1 boot, not in design: with the rule processor off, the sim's required `steering` input
  has no publisher and boot refuses (`orphaned_port on sim/steering: no_publishers`, an error-severity finding,
  `service/component_manager.go:387-415`). The input is marked `"required": false`; #29 sets it back. 2.1 now
  judges the file with `composition.Validate` (`composition/validate.go:21`), the offline twin of boot admission,
  so it caught this before the fix. Check: 2.1 fails with the port required, passes without.

## 4. Host and API

- [x] 4.1 D5: delete the `SEMSTREAMS_NATS_URLS` branch (`cmd/semboids/main.go:328-329`). Check: `go vet ./cmd/...`.
- [x] 4.2 D2: `internal/api/service.go:134` error text → `zone rules are unavailable on this substrate`; the 503
  status stays. Check: an API test asserts 503 and the text for `GET` and `PUT` with no rule control.

## 5. UI

- [x] 5.1 D2: `rules.svelte.ts` maps a 503 from `GET /boids/rules` to status `unavailable`; `toggle` is a no-op in
  it; `+page.svelte` disables the chips and shows `unavailable on this substrate`. Check: Vitest cases for the 503
  load, the no-op toggle and a non-503 failure still reaching `error`.
- [x] 5.2 `frame.test.ts:40-51`: the envelope case uses SemEngine's data frame (`type`, `subject`, `timestamp`,
  `payload`, no `id`). Check: `npm --prefix ui run test`.

## 6. Verify

- [x] 6.1 Manual boot: `task dev:nats:start`, then `go run ./cmd/semboids --config configs/flock.json` reaches
  "running" with no refused key; `GET /boids/rules` answers 503. Check: excerpt quoted in the PR body.
  Done: on a throwaway `nats:2.12-alpine -js` (`SEMBOIDS_NATS_URLS`), composition `errors=0 warnings=6`, all four
  components healthy at 30 s, rules 503 with the new text, websocket data frames without `id`, graceful shutdown.
  The shared `semboids-nats` reused a stale config bucket (from the first, refused boot) and holds 200 damaged
  entities from an earlier platform; see the PR body.
- [x] 6.2 `TZ=UTC task verify`, `task test:spec`, `task spec:check`. Check: quoted in the PR body.

## 7. Close

- [x] 7.1 After the approving review record, archive this change in a document-only commit.
