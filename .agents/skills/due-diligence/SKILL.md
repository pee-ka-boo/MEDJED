---
name: due-diligence
description: Public-source due diligence for a person, company or institution — scope, source log, evidence labels, corporate/ownership/dispute/financing/academic/network mapping, person profiles, evidence-backed relation map, and verified reports. Use for all-round due-diligence investigations; public sources only, no active scanning or private-data access.
---

Run a public-source due-diligence investigation as one evidence-backed map, not as a collection of free-form summaries. Read [references/report-contract.md](references/report-contract.md) for the acceptance checklist and use the files in `templates/` to start the case workspace.

## Boundaries

- Public sources only: official registries and announcements, court/arbitration/enforcement notices, regulatory filings, annual reports, academic indexes, media, and passive public network records (DNS, WHOIS/RDAP, certificate transparency, archives, public profiles).
- No active scanning, probing, credential access, authentication bypass, private-data purchase, or contact with the subject or their circle unless the operator separately authorizes it for a specific target and scope.
- Treat the subject as a private individual when applicable: minimize and mask third-party personal data (phone numbers, e-mail local parts, addresses, identity numbers). Keep raw sensitive evidence private and do not publish it.
- Never invent an authorization record or a source. Record the operator's basis, scope, exclusions, evidence cut-off date and handling rules in `AUTHORIZATION.md`.
- A name match, handle match or co-mention is a lead, not an identity or relationship assertion. Use explicit confidence labels and list unresolved questions.

## Workflow

1. **Scope and questions.** Write `SCOPE.md` and `BRIEF.md`: subject identity anchors, questions (identity, companies, ownership, people, disputes, financing, academic, network assets, relationships, risk), known facts, and open questions. State evidence labels: **Confirmed**, **Single-source**, **Killed**, **Unresolved**.
2. **Plan the tracks.** Split discovery into independent tracks (organisation/identity; corporate cluster; people; disputes; financing/assets; academic; network assets; cross-border or industry roster; relationship map). Record sources in `templates/source-log.md` with source IDs (A, B, C …), URL, access date, quoted fact and primary/secondary grade.
3. **Collect public evidence.** Prefer primary sources first; use commercial registry aggregators only as flagged leads. Keep raw captures, access dates and extraction notes in `data/evidence/` or `evidence/`. Record rejected anti-bot/login pages and withdrawn claims explicitly. For public-profile work, hand off to the [social-profile](../social-profile/SKILL.md) skill; it records handle observations without treating them as identity.
4. **Build the relationship map.** After collecting entities and observations, use the [relation-map](../relation-map/SKILL.md) skill with declared entity/relation inputs and reproducibility verification. Separately label co-mention leads and investigator-declared relations; never present a co-mention as a fact.
5. **Adversarial verification.** Attack each candidate finding: try to disprove it, narrow it, or downgrade it to single-source/unresolved. Keep a killed-claims table with reasons. Re-check arithmetic, identifiers, dates, ownership ratios and name/entity disambiguation. For authorized-address work, use the [chain-analysis](../chain-analysis/SKILL.md) skill; for image leads use the [geo-estimate](../geo-estimate/SKILL.md) skill; run the local [exposure-selfcheck](../exposure-selfcheck/SKILL.md) when the operator's own workstation or campaign workspace is in scope.
6. **Deliver and verify.** Produce a README, the full report in Markdown and/or self-contained HTML, source log, data attachments, relation-map outputs, and a reproducible check script or command list. Follow the report format and audit items in [references/report-contract.md](references/report-contract.md). Prove JSON validity, arithmetic/identifier consistency, source-ID references exist, labels and masks are applied, and relation-map verification returns reproducible. Report skipped searches, withdrawn items and open questions.

## Tooling map

| Capability | Skill / bundled tool |
| --- | --- |
| Broad name sweep and handle observations | [social-profile](../social-profile/SKILL.md) (`scripts/name-search.py`, `scripts/social_analyzer/`) |
| Evidence-backed entity/relation graph | [relation-map](../relation-map/SKILL.md) (`scripts/relation-map.py`) |
| Sanctions-address cross-check | [chain-analysis](../chain-analysis/SKILL.md) (`scripts/sdn-addresses.py`) |
| Image geolocation lead (never evidence) | [geo-estimate](../geo-estimate/SKILL.md) (`scripts/geoest.py`) |
| Operator workstation/campaign exposure check | [exposure-selfcheck](../exposure-selfcheck/SKILL.md) (`scripts/exposure-selfcheck.py`) |
| Pre-credential login protocol facts, only when in scope | [login-protocol-recon](../login-protocol-recon/SKILL.md) |

The network-facing tools require the operator's declared egress environment; when no lane is configured they refuse rather than connecting directly. Local relation-map build/verify and the document checks need no network.

## Reporting logic

- Separate fact, source, inference and open question. Use three-state wording: what the source says, what is independently verified, and what remains unverified.
- Prefer primary/official sources for confirmations; label single-source claims as leads. A negative result is bounded by the searches actually run.
- Keep a with-drawn/killed list so refuted claims are not silently reused.
- Keep one source log; do not duplicate narrative round logs inside every report.
- Leave the archive self-contained: copy source reports/data into `reports/` and `data/`, fix local absolute paths to relative paths, and record checks run and their outcomes.
