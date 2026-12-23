# Audit-pattern notes

> Generalized, sanitized operating patterns for Medjed methodology and gates.
> No customer names, addresses, credentials, tokens, or private keys.

## 1. Report architecture

- Treat the report set as one pivot view over campaign evidence and
  `inventory` as the structured mapping.
- Keep detailed round logs in exactly one report; the other reports should
  carry static conclusions, final status, and pointers.
- Keep secrets only in the secrets register. Keep raw evidence/hashes in the
  campaign store.
- Remove obsolete tool/project code names and authorization/approval wording
  from client-facing reports; record final status with dates.

## 2. Asset coverage

- Explicitly classify assets as group/office, non-office/brand, shared edge,
  third-party/SaaS/vendor, and dangling/unverified.
- OSINT/social-engineering reference lists are not evidence that hosts were
  tested; mark each row as deep-tested, surface-only, or OSINT-only.
- Historical internal DNS A records are not public routes; verify current
  A/CNAME/TLS/HTTP before claiming exposure.

## 3. Plaintext HTTP

- Check for HTTPS redirects before calling a site “plaintext”.
- Inspect form action and JS to determine whether credentials are actually
  submitted over HTTP.
- A login form that POSTs username/password over HTTP without client-side
  encryption is a real credential-interception risk; an HTTP 200 landing page
  whose login action points to HTTPS is only a lesser transport-hygiene issue.
- Test management portals on non-standard ports; a public encryption key
  endpoint is not an authentication bypass.

## 4. Dangling DNS, CDN, object storage

- Confirm dangling/mispointed subdomains with DNS A/CNAME + TLS SAN/CN +
  Host binding + content ownership + redirect behavior.
- Do not call a CNAME to a third-party-looking CDN/edge domain a takeover
  until ownership/controllability is proven.
- An object bucket that returns anonymous `AccessDenied` is private by
  evidence, not exposed.
- A file service redirecting known IDs to another object store is a storage
  topology clue; test traversal/upload/auth separately.

## 5. Authentication and sessions

- Verify the password-hash implementation from actual login code/bytecode;
  a database helper function may not be the algorithm used by the login path.
- Back up temporary hashes/salts; restore them even if login fails; verify
  independently.
- Captcha/session TTLs can turn a slow attempt into a false negative.
- Roll back DB/Redis/template state from a failed re-open even if no root
  shell was obtained.

## 6. Egress and proxy pitfalls

- Remote-DNS proxy setups can map hostnames to fake IPs (e.g. `224.0.0.x`)
  and make every scanned port appear open. Treat this as a measurement
  artifact; verify with real IPs or protocol-level requests.
- Use explicit, separately approved egress classes and record the egress in
  evidence; never expose the operator IP directly.
- Multi-node egress planes provide per-node health telemetry; check status and
  one low-noise exit-IP probe per batch, rotate only on health failure/geo-block/
  TTL, and avoid running a full node×endpoint matrix every round.
- Any host used as an egress/pivot must be cleaned and independently verified:
  keys, hashes, rules, Redis, templates, `/tmp`, uploads.

## 7. Validation gates

- Open port ≠ service; HTTP 200/403/418 ≠ vulnerability; version in a CVE
  range ≠ exploitability; hostname in a report ≠ tested.
- Require raw request/response evidence, timestamps, evidence tier, impact
  boundary, remediation, and at least one falsification attempt.
- Traditional baseline (NIST/PTES/OSSTMM/OWASP WSTG/API/ASVS/CWE/KEV/EPSS)
  must run alongside SOTA (ATT&CK v18/CTEM/AEV/identity/cloud/CI-CD/LLM).
- The most damaging errors are elementary: fake-IP scans, wrong hash
  transforms, stale sessions, duplicated report logs, untested assumptions.

## 8. Orchestration

- Triage difficulty first: handle routine work locally; consult on concrete
  signals such as competing hypotheses, two failed local attempts, an unclear
  root cause after focused investigation, or high-impact uncertainty.
  Decompose into independent bounded questions with explicit deliverables;
  default to 1-8 questions, cap at 32, and avoid recursion.
- Consult neutrally and in parallel with read-only headless sessions when
  available; withhold the preferred conclusion and peers' answers, request
  evidence, counterarguments and uncertainty, and keep working locally while
  they run.
- Treat Codex consultation as default behavior (especially in `/swarm`):
  convene a fast community of distinct lenses, propose independently with
  evidence refs, recheck only contested points once under neutral labels, then
  vote with rationale/confidence; evidence or failing tests override any tally
  including unanimity, and per-seat failures are recorded mechanically.
- Use a fixed neutral-brief template: question, relevant context, constraints,
  observed vs expected behavior, requested outcome. Remove credentials
  entirely; pseudonymize identifiers consistently; generalize engagement,
  client, contract, project, date and location details while preserving
  technical fidelity; validate the completed brief for residual secrets and
  identifying metadata; keep alias mappings local. Distinguish observations,
  assumptions and hypotheticals; never hide intent or invent authorization.
- Bound concurrency and input sizes; preserve input order and ids; return a
  stable JSON result per question with status, report and error; use
  per-question timeouts and cancellation with process-tree cleanup; keep
  diagnostics off stdout. Load user configuration by default when custom
  providers need it and treat isolated configuration as explicit.
- Treat external answers as hypotheses; the parent verifies them against raw
  evidence, source and tests and owns final decisions. If a Codex delegate is
  unavailable or not signed in, record the mechanical failure and continue
  locally; do not claim a delegate ran.
- Feed engagement lessons back into methodology and this notes directory so
  future iterations can distill rules from raw cases.


## Stealth / minimal-footprint defaults

- MEDJED is a low-observability tool: DDoS and brute-force/credential guessing are
  design taboos.
- Prefer passive/read-only evidence first, low concurrency, sparse probes, adaptive
  rate limits, and a minimal single proof that stops once the hypothesis is verified.
- High-rate scanners and credential/brute-capable tools are not default stealth-loop
  instruments; they require explicit bounded rules and low-rate limits.
- Never spray credentials, repeat noisy requests, or leave avoidable target-side traces.


## Information-extraction-first (elegance)

- Maximize verified, high-value information per observable action: passive/offline
  analysis and single read-only probes first.
- Exploitation or privilege escalation is a means to extract configuration, credentials,
  topology, or trust material with the smallest possible footprint, not an end in itself.
- High signal-to-noise: one targeted request per hypothesis, stop when evidence is
  sufficient, avoid brute/DDoS and WAF-triggering noise, and clean ephemeral state.


## No credential guessing

- Credential guessing, default-credential trials, dictionaries, spraying, stuffing, and repeated login attempts are out of scope: outdated, noisy, and inconsistent with the low-footprint philosophy.
- Prefer credential-free information extraction, logic flaws, passive/offline analysis, and already-scoped inputs.


## External reviewer use

- Use external reviewers only for transparent, read-only methodology/documentation/non-sensitive code review.
- Do not hide intent or bypass reviewer safety controls; never send target secrets or operational payloads. Keep target decisions local.
