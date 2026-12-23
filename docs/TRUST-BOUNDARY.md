# Deployment and trust boundary

## Scope of this document

MEDJED is an offensive-security action platform for authorized engagements. This document
describes the deployment boundary between the operator, the action kernel, the external
instrument toolchain, and the evidence store on the host.

## Runtime surface

The kernel exposes typed actions and a constrained MCP tool surface. Ordinary
`check`/`exec` actions do not enforce target allowlists, grant approval or check
engagement budgets; the operator must enforce authorization and isolation
externally. The operator-owned swarm path requires a plan-bound authorization
grant at preview and execution (engagement, plan digest, kinds, instruments,
deterministic target rules, validity, action/host/concurrency budgets and replay
prevention) plus matching session bindings; graph membership never grants
authority. The MCP surface itself does not expose swarm start/control.
Seal creation is an operator-side procedure. The MCP tool surface consists of six
tools: `medjed_check`, `medjed_exec`, `medjed_ledger_verify`, `medjed_intel`,
`medjed_claim_add`, and `medjed_claim_report`. A caller may only shorten the server
timeout with a positive number of seconds; a nonpositive server timeout falls back to five
minutes.

The reference sandboxed runner uses `bwrap` with a read-only root bind, a private `/tmp`, unshared
PID/IPC/UTS namespaces, and one writable scratch directory. A caller cannot opt out of
sandboxing through MCP; `--unsafe-direct` is an explicit operator-side CLI choice and is
recorded in the ledger.

## Evidence and records

Ledger records form a hash chain with an external head anchor; truncation or a missing
anchor is detectable. Output and request payloads are stored in a content-addressed
evidence store. Seals bind ledger bytes, record count, final chain hash, and optional proxy
index bytes into a tamper-evident manifest. Seals are tamper-evident, not signatures.

Record source revision, binary digests, manifest digests, dependency inventory and test
results together. Verify provenance before promotion. Keep release artifacts immutable and
test rollback with a disposable state directory and synthetic evidence.

## Host separation

Keep production credentials, unrelated customer data, and the operator's interactive
session off the worker where the instrument toolchain runs. The sandbox shares host
networking and exposes the host filesystem read-only; it is not a confidentiality or
egress boundary on its own. Use CAUSEWAY — the author's independent local egress
gateway merged under `egress/` (see [egress/CAUSEWAY.md](../egress/CAUSEWAY.md)) —
or the recording proxy where egress control and traffic evidence are required.

## Acceptance evidence

| Layer | Required observation | Insufficient evidence |
| --- | --- | --- |
| Discovery | The intended service reaches a connected state and reports the expected tool set in the same session | Process exit code or a single cold-start snapshot |
| Protocol | Correct correlation IDs, valid content, a rejected invalid request and a subsequent successful read | A successful handshake |
| Evidence | Digest verification, no linked shards, private files, concurrent publication and independent recovery | A locally generated seal alone |
| Runtime | A bounded test in an isolated host environment with a harmless fixture and controlled failure | A binary on PATH |
| Cloud | Reviewed IAM, workload identity, denied unexpected egress, retention and restore evidence from the deployed environment | Local unit tests |

Separate startup, discovery and request latency. Count timeouts and invalid responses. A
timed-out state-changing request has an unknown outcome. Reconcile the ledger before any
manual retry. The stdio server processes requests serially; a long-running call may delay
later requests.
