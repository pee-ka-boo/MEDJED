# Architecture

MEDJED is a typed offensive-security action platform for authorized engagements. The Go
kernel owns action decoding, argv rendering for typed instruments, sandboxed execution,
hash-chained ledger and evidence capture, seal/verify, the recording proxy, MCP and the
doctor. Python engines provide breadth recon and local intel. Instruments do the
target-facing work; the calling session owns the operator loop.

```
 host agent ── CLI JSON / MCP ──► medjed kernel (Go, stdlib only)
                                  action → argv → sandbox runner
                                   │        │           │
                                   │        └─► ledger/evidence ─► seal
                                   └─ proxy (HTTP/CONNECT) ─┐
 Python engines ── exec ───────────┘                        │
 instrument child ◄─────────────────────────── Causeway ────┘
```

## Modules

- `kernel/internal/action` — typed action document, closed kind vocabulary, JSON shape.
- `kernel/internal/instrument` — manifest loading, parameter typing and argv rendering.
- `kernel/internal/runner` — bubblewrap sandbox (read-only root, private `/tmp`, unshared
  namespaces, one writable scratch) and direct-run fallback with explicit flag.
- `kernel/internal/ledger` — append-only hash chain with head anchor and verify.
- `kernel/internal/evidence` — content-addressed blob store keyed by SHA-256.
- `kernel/internal/seal` — tamper-evident binding of ledger/proxy index bytes, record
  count, chain tail and engagement metadata.
- `kernel/internal/proxy` — HTTP/CONNECT recording proxy with WAL and index.
- `kernel/internal/mcp` — stdio MCP server exposing six tools.
- `kernel/internal/claim` — falsifiable claim ledger with evidence receipts.
- `kernel/internal/grant` — plan-bound authorization grants, budgets, atomic
  replay consumption, and Ed25519 signing.
- `kernel/internal/swarm` — operator-issued plans, local worker execution,
  pause/resume/cancel, shared inventory graph and offline verification.
- `kernel/internal/doctor` — preflight checks for host, Python engines, sandbox and corpus.
- `kernel/internal/egress` — control client for CAUSEWAY, the repository
  author's independent local egress gateway merged under `egress/`.

CAUSEWAY is one Rust binary, one TOML configuration, and one systemd user unit
that exposes stable loopback HTTP-CONNECT/SOCKS5 endpoints per traffic class
and fails over upstreams with health-scored, zero-downtime switching. It is
userspace-only and keeps its runtime control on a local Unix socket. See
[egress/CAUSEWAY.md](egress/CAUSEWAY.md) for the definition and merged
revision.

## Communication protocols

- **Kernel MCP adapter:** newline-delimited JSON-RPC 2.0 over stdio (MCP
  revision `2024-11-05`); the same decision path as the CLI.
- **Swarm worker/control plane:** closed JSON run/preview/result files,
  append-only `events.jsonl`, hash-chained ledger and shared inventory graph
  under the session state root, advisory `flock` files and marker-file
  pause/cancel; local workers are an in-process goroutine pool (no worker RPC).
- **TUI to kernel:** argv plus bounded JSON stdout/stderr.
- **Local agent seats:** in-process host subagents/workflows and a batch
  external-reviewer CLI over stdin/stdout JSON; live seat metadata is kept
  separate from prompts/reports and mirrored into the Agents list for local
  execution seats; read-only Codex consult seats are excluded from the sidebar
  and retained only in usage statistics.
- **A2A boundary:** no A2A implementation is shipped and A2A is not used on the
  internal seat path. A2A v1.0 (JSON-RPC 2.0 over HTTP, Agent Card,
  `SendMessage`/`GetTask`, task states including `INPUT_REQUIRED`, artifacts)
  is only a candidate optional edge adapter for external seats: pin the Agent
  Card digest, import messages/artifacts as untrusted evidence, bind tasks to
  plan/grant digests, require auth/TLS off loopback, and never let a remote
  `COMPLETED` authorize a local action.

## Action model

An action names an engagement namespace, an instrument, one kind from `probe`, `scan`,
`verify`, `credential`, `exploit`, `privesc`, `lateral`, `exfiltrate`, a structured target,
typed parameters, optional stdin and the caller. Unknown fields are refused. There is no
free-form shell string or `extra_args`; payload bytes travel on stdin up to 8 MiB. The
kernel validates every parameter against the instrument manifest and renders argv itself.

`engagement` is the ledger file namespace and carries no authorization semantics.

## CLI

`medjed check`, `exec`, `instruments`, `ledger verify`, `seal`, `seal verify`, `proxy`,
`egress`, `mcp`, `claim add|report`, `swarm ...`, `recon`, `intel`, `doctor`, `version`
and `help`.
Exit codes: `0` success, `1` kernel/tool error, `2` usage.

Ordinary `check`/`exec` actions do not enforce scope or approvals. The
operator-owned swarm path requires a plan-bound authorization grant at preview
and execution, and its inventory graph records are provenance, never authority.

## Engines

- **recon** — 48 rules, 30 parsers, six-beat loop over nmap/masscan/httpx/ffuf/nuclei/
  subfinder outputs.
- **intel** — local CVE/PoC/FOFA/technique/law indexes with offline/live split.

The spend and deep-dive engines were retired on 2026-12-20; historical
contracts remain available in Git history and in the changelog.

## Ledger, evidence, seal

Every executed action appends decision and result records to `ledger/<engagement>.jsonl`;
`ledger verify` recomputes the chain and head anchor. Evidence bytes live under
`evidence/<sha256>` and are recorded by digest. `seal` and `seal verify` cover the ledger
bytes, count, tail hash, engagement and optional proxy index.

## Host integration

The public tree provides a toolkit CLI and protocol interfaces. A terminal
client, its account settings and its session UI are separate components.
The kernel does not enforce an engagement allowlist or issue approvals.
See the [trust boundary](docs/TRUST-BOUNDARY.md).

## Operating methodology

The methodology is intentionally outside the kernel: it describes the
operator loop, traditional and current test baselines, evidence tiers and
falsification/cleanup gates. See [docs/METHODOLOGY.md](docs/METHODOLOGY.md)
and the generalized [audit-pattern notes](docs/notes/audit-patterns.md).
