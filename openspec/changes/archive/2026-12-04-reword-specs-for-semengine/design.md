## Context

`main` imports only SemEngine `v0.1.0-alpha.11` (`go.mod:6`; ADR-002 Decision 1). Lines below were read at
`5a421eb` in this run.

- `openspec/specs/flock-egress/spec.md:26-29`: *Sim runs as a SemStreams Input component* — "owned by a SemStreams
  Input component registered in the component registry and wired via flow config, so ServiceManager governs its
  lifecycle". The code it describes: `internal/sim/component.go:182` (`NewComponent` returns a
  `component.Discoverable` from `github.com/c360studio/semengine/component`), `configs/flock.json:57-59` (`"sim"`,
  `"type": "input"`), `componentregistry/register.go:46` (`sim.NewFactory`), `cmd/semboids/main.go:421`
  (`service.NewServiceManager`). The neighbouring requirement already names SemEngine
  (`flock-egress/spec.md:36-40`, *At-most-once browser broadcast*).
- Citations of that heading: `internal/sim/component_test.go:95,137,157,258` (`// spec: flock-egress / Sim runs as a
  SemStreams Input component`), resolved by `task test:spec`.
- `openspec/specs/flock-physics/spec.md:15`: "`internal/flock` SHALL NOT import SemStreams packages." `git grep -n
  c360studio internal/flock` returns nothing: the package imports no substrate today.
- `openspec/specs/graph-snapshots/spec.md:37-39`: "one async batch (semstreams `PublishBatchToStream`, gh#470)".
  The call is `p.pub.PublishBatchToStream` (`internal/boidgraph/publisher.go:273`, interface `:36`), satisfied by
  SemEngine `natsclient.Client.PublishBatchToStream` (`natsclient/client.go:1450` at `v0.1.0-alpha.11`).

## Goals / Non-Goals

Goal: these three requirements say what is true on SemEngine, so #32's search finds no current-use SemStreams claim
in them. Non-goals: behavior, scenarios, new tests, `migration-qualification`, any wording that does not name
SemStreams.

## Decisions

### D1. The `flock-egress` requirement heading

- **(a) Recommended: rename to *Sim runs as a SemEngine Input component*** with a `RENAMED` delta and a `MODIFIED`
  body. Cost: the delta plus four citation comments. Blast radius: `task test:spec`, which fails loudly if a
  citation is missed. Forecloses nothing; matches *At-most-once browser broadcast*, which already names SemEngine.
- (b) Substrate-neutral: *Sim runs as a substrate Input component*. Same cost; survives a future substrate swap
  without a rename, but drops the precision the neighbouring requirement keeps and hides which component contract
  applies.
- (c) Keep the heading and edit the body only. Rejected: the heading itself is a current-use SemStreams claim and
  fails #32's search.

Adopter seam: a test author cites `flock-egress / Sim runs as a SemEngine Input component`. Doing nothing leaves the
four citations dangling once the change is archived, and `task test:spec` fails.

### D2. The `flock-physics` import rule

- **(a) Recommended: "SHALL NOT import SemEngine packages."** One word changes; the rule keeps guarding the import
  the hybrid split forbids (ADR-001). True today (Context).
- (b) "SHALL NOT import substrate packages (any `github.com/c360studio/sem*` module)." Broader and swap-proof, but
  it widens the rule to sibling modules nobody has proposed importing, which is a requirement change, not a reword.

Adopter seam: none; no code or test reads this sentence. Doing nothing leaves a rule naming a module `main` cannot
import, which guards nothing.

### D3. The `graph-snapshots` batch call

- **(a) Recommended: "(SemEngine `natsclient` `PublishBatchToStream`)".** Names the call that does the work today and
  drops gh#470, a closed SemStreams issue.
- (b) Drop the parenthetical. Shorter, but loses the pointer a reader uses to find the call.

Adopter seam: none. Doing nothing leaves a closed SemStreams issue as the requirement's reference.

## Risks / Trade-offs

- The rename is the only edit a tool checks; a missed citation fails `task test:spec` before merge.
- These are wording edits to approved specs; each body is copied from the current spec and changed only in the
  quoted phrase, so the scenarios stay identical (`git diff` on the archived spec shows only those lines).
- `task spec:check` warns that the `flock-physics` and `graph-snapshots` bodies exceed 500 characters. Both already
  did; splitting them would change requirements, which this rewording does not do.

## Migration Plan

After approval: apply the deltas to `openspec/specs/` with the archive, update the four citations in the same
commit, and archive this change in the #32 pull request before auto-merge is armed.

## Open Questions

None beyond the recommended options above; approving accepts D1 (a), D2 (a) and D3 (a).
