# Proposal: Upgrade ATeam to v0.4.12 and Turn On Hold-My-Beer

Approved-by: Coby Leuschke (2026-12-02) sha256:b3a71a0c96e1

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- When an agent needs a ruling you would normally give, a judge agent from a different provider may give it instead,
  so a milestone keeps moving while you are away. You still approve every change to the review rules yourself.
- When a pull request is reviewed, the newest Claude and Codex models count as top tier, so a review by one of them
  can pass the merge check against an author on the other.
- When someone edits the review rules, review remains the only thing that catches it; no separate automatic check is
  added for those files, as today.
- When the harness starts a session, it runs the newest ateam release in every checkout of this repository.

## Why

SemBoids runs ateam `v0.4.1`. The SemEngine port (epic #16) will be developed, reviewed and judged under this harness,
and the owner wants it dogfooding the current release with cross-provider review and hold-my-beer on (#34). Eleven
releases have landed since: a coordinator and a judge role, stricter merge-check rules, and fixed Codex hooks.

## What Changes

- Pin `v0.4.12` in `.agents/ateam.json`, `Taskfile.yml`, both workflows, `scripts/doctor.sh` and the contract test.
- Take the `v0.4.12` protocol, base contracts and canonical skills; add the `coordinator` and `judge` contracts and
  the `coordinate` skill. The repository's own `go-*`, `svelte-*` and `technical-writer` contracts are unchanged.
- Set `"hold_my_beer": true` in `.agents/review-policy.json`, keep `cross_provider` and `review_launch: agent`, and
  replace the model table with ateam's reference table plus `claude-fable-5-2`, `gpt-6.2-astra` and `gpt-6.2-sol`.
- Carry the upstream fix that prints the merge-check probe's error before the step exits.
- Refresh `.agents/hosts/enjoy.toml`, the mirrored rule rows in `AGENTS.md`, and the proposal rules in
  `openspec/config.yaml`.

## Non-goals

- A `Gate files` workflow and ruleset entry (kept a non-goal, as in `adopt-ateam-v041`).
- SemEngine's `loop-supervision` skill: it points at SemEngine paths and arrives with the port.
- The first live hold-my-beer ruling: it happens on the port (epic #16), and friction is filed on `C360Studio/ateam`.
- Any SemStreams or SemEngine dependency change. The physics hot path is untouched.

Closes #34.
