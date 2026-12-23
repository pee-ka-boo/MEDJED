# Skills

MEDJED ships a public skill catalog under `.agents/skills/` for public-source
investigation work. Skills are plain Markdown instructions with supporting
scripts under the same directory; they do not require an LLM in the engine,
and they do not contain campaign records, target observations, or credentials.

Repository-maintenance skills used by the MEDJED development workspace are
kept outside this public catalog.

## Public skill catalog

| Skill | Purpose | Bundled tools / notes |
| --- | --- | --- |
| [`due-diligence`](../.agents/skills/due-diligence/SKILL.md) | Public-source due diligence for a person, company, or institution: scope, source log, evidence labels, corporate/ownership/dispute/financing/academic/network tracks, report contract and checks | References and templates for source logs, scope, person profiles and report acceptance checks |
| [`social-profile`](../.agents/skills/social-profile/SKILL.md) | Bounded public-source name sweep and public-handle observations for one authorized subject | `name-search.py`, pinned `social_analyzer/` wrapper and campaign templates; network collection requires the operator's declared egress lane |
| [`relation-map`](../.agents/skills/relation-map/SKILL.md) | Evidence-backed entity/relationship map from declared inputs and collected observations | `relation-map.py` builds JSON, Mermaid and Graphviz outputs with a reproducibility verifier |
| [`chain-analysis`](../.agents/skills/chain-analysis/SKILL.md) | Read public on-chain data for an authorized address set and cross-check OFAC SDN addresses | `sdn-addresses.py` parses an OFAC SDN XML export |
| [`geo-estimate`](../.agents/skills/geo-estimate/SKILL.md) | Manual workflow and optional offline local-inference estimate for image geolocation leads | `geoest.py` and `geoest_runner.py`; image stays local; an estimate is never evidence |
| [`exposure-selfcheck`](../.agents/skills/exposure-selfcheck/SKILL.md) | Read-only self-check of the operator's own host/workspace for operational exposures | `exposure-selfcheck.py`; makes no network requests and reads no credential files |
| [`login-protocol-recon`](../.agents/skills/login-protocol-recon/SKILL.md) | Pre-credential protocol facts for an in-scope web login endpoint: error taxonomy, captcha lifecycle, session binding and lockout semantics | Instruction-only; no password guessing or brute-force |
| [`agent-social-engineering`](../.agents/skills/agent-social-engineering/SKILL.md) | Authorized agent-directed trust-boundary review (T1–T6 taxonomy, canary-first workflow, evidence states and cleanup); software agents only, never human social engineering | Instruction-only; read-only `probe`/`verify` under `discipline: agent-social`; no real credentials, personal data or third-party contact |

## Boundaries

- Public sources only for due-diligence work: no active scanning, credential
  access, authentication bypass, private-data purchase, or contact with a
  subject unless separately authorized for a specific target and scope.
- Name matches, handle matches and co-mentions are leads, not identity or
  relationship facts. Skills use the evidence labels **Confirmed**,
  **Single-source**, **Killed** and **Unresolved**.
- Outputs and evidence belong in a campaign workspace outside this repository;
  the public tree contains only instructions, templates and tools. Do not add
  real campaign data, target observations, personal data, or secrets here.
- Network-facing tools require an explicitly configured egress lane and refuse
  to collect when it is absent: `MEDJED_EGRESS_MODE=lane`,
  `MEDJED_EGRESS_ECHO_URL`, and `MEDJED_EGRESS_EXPECT_IP`.

See [`due-diligence`](../.agents/skills/due-diligence/SKILL.md) for the
end-to-end workflow and [`report-contract.md`](../.agents/skills/due-diligence/references/report-contract.md)
for the deliverable checklist.
