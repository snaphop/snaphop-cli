# 0018 — Exit 8 for a proposal, 6 for a token not kept, and --yes for an explicit destructive hint

Accepted 2026-12-23. Carries out decisions 7 and 8 of Stack ADR 0022. Keeps exit statuses 0 to 5 and 7 as
[0001](0001-call-the-mcp-server-for-parity.md) and its successors defined them.

## Context

- Under Stack ADR 0013 a product may answer an agent's request with a proposal, a pending action a person confirms
  on dash with a passkey: `202` with `pending_action`, `status: waiting`, `digest`, `expires_at` and `link`. A
  pre-approved kind answers `200` with `status: applied`.
- An agent that reads a proposal as success would report something done that is not; one that reads it as failure
  would repeat it, and propose it twice.
- Exit status 6 meant a new Maps key that could not be kept, and has been unused since 0.9.0.

## Decision

- **Exit 8: proposed.** A `202` whose body names a `pending_action`, or a tool's result that names one with
  `status: waiting`, is printed whole on standard output, `link` included, with a `PROPOSED` warning saying to give
  the user the link and not to repeat the request. A `202` that is no proposal is an exchange that failed (exit 4).
  An applied one is exit 0. If the proposal cannot be written out, the hint says where the person finds it on dash.
- **`PERSON_REQUIRED` is a refusal, exit 3**, whether the gateway or a tool says it, with the product's reason in
  `error.detail` and a hint to ask the person to do it on dash. Nothing here can do it instead.
- **Exit 6: `auth login` received a token but could not keep it.** The token is then revoked with
  `DELETE /v1/token`; `error.revoked` says whether that worked, and the hint what to do either way. Nothing secret is
  printed.
- **`--yes`** is a flag only of a tool whose annotations say `destructiveHint: true` explicitly, and of `call` for
  such a tool in this build's copy. It guards against a slip and confirms nothing for a person; the product still
  decides. No flag, prompt or setting confirms anything a person must.
- `snaphop <product> pending-action PA_ID` comes as a generated command when a product offers that tool; none does
  yet.

## Consequences

Exit statuses are now 0 to 8, in `schema`, help, the README and the skill. Status 5 stays SnapHop Maps' own; another
product's own status needs an amendment of Stack ADR 0022.
