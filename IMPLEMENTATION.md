# Implementation status

These entries describe component coverage. Release verification requires a separate run against the candidate revision.

| Area | State | Evidence |
|---|---|---|
| Kernel build and CLI | Implemented | `make check`: Go tests, vet, gofmt; `make landing` |
| Typed action + instrument boundary | Implemented | 28 active JSON manifests and three built-in entries; 17 reference manifests are not loaded by default; unknown fields/params refused |
| Sandboxed runner | Limited | bwrap path tested; result records `bwrap` or `none`; no runtime escape probe |
| Ledger, head anchor, verify | Implemented | chain, head, truncation and rollback tests; `ledger verify` in landing |
| Evidence store | Implemented | content-addressed blobs, digest checks, private permissions |
| Seal and verify | Implemented | ledger bytes/count/tail/engagement/proxy-index checks |
| Recording proxy | Limited | HTTP/CONNECT, WAL, index, redaction; no upstream chaining |
| Recon engine | Implemented | 48 rules, 30 parsers, six-beat loop |
| Intel engine | Implemented | local corpus indexes, offline/live split |
| MCP adapter | Implemented | six tools over stdio; check/exec/ledger/intel/claim |
| Operator-owned swarm | Implemented | plan/grant validation, bounded local workers, pause/resume/cancel, shared inventory graph, signing/checkpoint, session binding |
| Egress | Limited | merged CAUSEWAY egress gateway builds and reaches its control socket |
| Install and landing | Implemented | `make install`, `medjed doctor`, `LANDING OK` |

## Known limits

- The current kernel does not enforce target scope or operator approvals.
- Ordinary `check`/`exec` actions carry no grant enforcement; swarm execution
  requires a plan-bound grant and graph records never expand authority.
- Seals are tamper-evident, not signatures; there is no external timestamp authority.
- The sandbox shares host networking and exposes the host filesystem read-only; it is not
  a confidentiality or egress boundary on its own.
- Evidence is stored unencrypted; protect the evidence root and transcripts separately.
- The recording proxy has no upstream chaining and no TLS interception CA.
- MCP calls are serial; a long-running instrument blocks later requests.
- Instrument binaries are operator-supplied and keep their own licenses and behavior.
- Per-engagement ledger files are namespace files, not a security boundary.

## Verification

```sh
make check
bash scripts/landing.sh
```
