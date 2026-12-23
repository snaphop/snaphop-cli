# Architecture decisions

Read these records before changing the relevant boundary. Accepted records preserve historical context;
later records state what they supersede. Current operating instructions are in [CONTRIBUTING.md](../../CONTRIBUTING.md)
and [operations](../operations.md), rather than obsolete release procedures.

| Decision | Status |
| --- | --- |
| [0001 — Call the MCP server for parity, and speak JSON to agents](0001-call-the-mcp-server-for-parity.md) | Accepted 2026-09-30; its release policy superseded by 0002, then 0007, then 0008 |
| [0002 — Release from a tag, with build provenance](0002-release-from-a-tag-with-provenance.md) | Accepted 2026-09-30; amended by 0006; superseded by 0007 |
| [0003 — Ship an Agent Skill with the CLI](0003-ship-an-agent-skill-with-the-cli.md) | Accepted 2026-09-30 |
| [0004 — Send a key only to the service it is for](0004-send-a-key-only-to-its-service.md) | Accepted 2026-09-30; its SnapHop Maps API keys superseded by 0013 |
| [0005 — Keep a new key before printing it](0005-keep-a-new-key-before-printing-it.md) | Accepted 2026-09-30; superseded by 0013, which keeps no key |
| [0006 — Cut a release with one click](0006-cut-a-release-with-one-click.md) | Accepted 2026-10-01; superseded by 0007 |
| [0007 — Release from a maintainer's coding agent](0007-release-from-a-maintainers-agent.md) | Accepted 2026-10-01; superseded by 0008 |
| [0008 — Release from snaphop-build-deploy](0008-release-from-snaphop-build-deploy.md) | Accepted 2026-10-01; current release policy, amended by 0020 |
| [0009 — Enforce source and container security checks](0009-enforce-source-and-container-security-checks.md) | Accepted 2026-10-06 |
| [0010 — Adopt repository review skills and documentation](0010-adopt-repository-review-skills-and-documentation.md) | Accepted 2026-10-11 |
| [0011 — Build every platform in the check job](0011-build-every-platform-in-the-check-job.md) | Accepted 2026-11-23 |
| [0012 — Reach SnapHop Maps behind the control plane with an API token](0012-reach-maps-behind-the-control-plane.md) | Accepted 2026-11-30; amended by 0013 |
| [0013 — Make 0.9.0 the final release, behind the control plane](0013-make-0-9-0-the-final-release.md) | Accepted 2026-12-23; the last release of snaphop-maps-cli; its storage superseded by 0016 |
| [0014 — One repository, snaphop-cli, for every product's tools, and the snaphop-maps alias](0014-one-repository-for-every-products-tools.md) | Accepted 2026-12-23 |
| [0015 — Generate commands from each product's tool file](0015-generate-commands-from-each-products-tool-file.md) | Accepted 2026-12-23 |
| [0016 — Keep a token in the system keychain, bound to its control plane](0016-keep-tokens-in-the-keychain.md) | Accepted 2026-12-23; supersedes 0013's "nothing is kept" |
| [0017 — Run a program for a token, with no shell, and show nothing it says](0017-run-a-program-for-a-token.md) | Accepted 2026-12-23 |
| [0018 — Exit 8 for a proposal, 6 for a token not kept, and --yes for an explicit destructive hint](0018-exit-8-for-a-proposal.md) | Accepted 2026-12-23 |
| [0019 — Offer only the hybrid post-quantum key exchange](0019-offer-only-the-hybrid-key-exchange.md) | Accepted 2026-12-23 |
| [0020 — Sign each release with ML-DSA-65, from a maintainer's matching rebuild](0020-sign-each-release-with-ml-dsa-65.md) | Accepted 2026-12-23; amends 0008 |
