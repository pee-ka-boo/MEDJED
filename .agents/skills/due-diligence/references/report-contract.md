# Due-diligence report contract

Use this checklist for all-round due-diligence deliverables. It is a working contract, not a claim that every case needs every section.

## Workspace layout

| Path | Content |
| --- | --- |
| `README.md` | Scope, deliverables index, one-minute conclusions, method, limits, verification commands and status |
| `SCOPE.md` | Subject, questions, method, evidence labels and boundaries |
| `AUTHORIZATION.md` | Operator basis, scope, exclusions, handling rules and evidence cut-off |
| `BRIEF.md` | Known facts, identity anchors, entities/people, disputes, academic/financing facts, open questions and work plan |
| `reports/` | Final Markdown/HTML reports and diagrams; fix local absolute paths to relative paths |
| `data/` or `evidence/` | Source ledger, raw captures, CSV/JSON attachments and working files kept outside final prose |
| `scripts/` | Reproducible collection, normalisation, assembly and verification scripts |

## Evidence labels

- **Confirmed** — a primary/official source and independent corroboration of the identity/link (shared registration, role, notice, filing).
- **Single-source** — one source or a media claim not independently verified; retain as a lead only.
- **Killed** — failed verification or disproved; record the reason and keep it out of active findings.
- **Unresolved** — the public record does not answer the question; list it explicitly.

## Acceptance checks

1. Every deliverable path listed in README exists and is non-empty.
2. No unresolved placeholders, TODO/TBD markers or truncated sections remain.
3. HTML reports are self-contained, parse cleanly and cross-links resolve to delivered files.
4. JSON/CSV inputs and outputs parse; row/entity counts match the README.
5. Arithmetic, ownership percentages, dates and identifiers recompute from the cited evidence.
6. Every source ID cited in the report exists in the source log with URL and access date.
7. Every confirmed claim has a primary/official source; single-source claims are labelled.
8. Killed claims and withdrawn items have a reason and are not reused as facts.
9. A name match or co-mention is not written as identity or relationship without evidence.
10. Third-party personal data is minimized/masked; private evidence is not published.
11. Relation-map inputs are declared; `relation-map.py verify` reports reproducible.
12. Report structure follows the agreed template and conclusion labels consistently.
13. Verification commands and observed outcomes are recorded; skipped checks have a reason.
14. No active scanning, private-data access, unapproved contact or fabricated authorization.
15. Scratch files and temporary runs are cleaned; the archive is self-contained and committed if it is a mission repo.

## Report skeleton

1. Subject and question.
2. Method, sources and evidence labels.
3. Identity and name disambiguation.
4. Organisation/company cluster and ownership.
5. People, roles and relationship map.
6. Disputes, enforcement and litigation/arbitration.
7. Financing, paid-in capital and asset penetration.
8. Academic, publications and career claims.
9. Network assets and public profiles (passive only).
10. Risk assessment for the operator's decision.
11. Killed claims and withdrawn items.
12. Open questions and limits.
13. Sources and verification record.
