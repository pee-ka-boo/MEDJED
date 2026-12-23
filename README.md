<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="logo/medjed-mark-white.svg">
    <img src="logo/medjed-mark.svg" width="180" alt="MEDJED mark">
  </picture>
</p>

<p align="center">
  <a href="https://github.com/pee-ka-boo/MEDJED/actions/workflows/smoke.yml"><img src="https://img.shields.io/github/actions/workflow/status/pee-ka-boo/MEDJED/smoke.yml?branch=main&amp;label=smoke" alt="smoke workflow"></a>
  <a href="https://pee-ka-boo.github.io/MEDJED/"><img src="https://img.shields.io/badge/docs-website-7a2e1d" alt="project website"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0--or--later-blue" alt="license: AGPL-3.0-or-later"></a>
  <a href="kernel/go.mod"><img src="https://img.shields.io/badge/go-1.26%2B-blue" alt="go: 1.26+"></a>
  <a href="https://www.python.org/"><img src="https://img.shields.io/badge/python-3.11%2B-blue" alt="python: 3.11+"></a>
</p>

<h1 align="center">MEDJED</h1>

<p align="center">A local action platform for authorized security research.</p>

> **Use only with explicit authorization.** This revision does not enforce an
> engagement allowlist or an approval workflow. The sandbox shares host
> networking. Isolate the worker and restrict network access independently.
> See the [Trust Boundary](docs/TRUST-BOUNDARY.md).

## Overview

MEDJED turns target-facing security tools into **typed actions**. Each action
names an engagement namespace, an instrument, an action kind, a structured
target, and a closed set of parameters. The Go kernel validates the action
against the instrument manifest, renders `argv` itself, runs the tool in a
constrained local environment, and records the decision and result in a
hash-chained ledger. Evidence bytes are stored by SHA-256 digest so a reviewer
can verify what was recorded against what was retained.

The public source tree includes the Go kernel, Python engines, typed
manifests, reviewed rules and contracts, evidence formats, documentation, and
the static project website. Terminal interfaces, model settings, credentials,
and operator profiles are distributed separately.

The separately distributed terminal client keeps model, effort, context,
cache, cost, goal, plugin fields and live-work indicators in one compact
status footer. Active subagents and in-flight tools appear while work is
running (plus failed subagents), with explicit word labels, hover details and
click targets for the Agents panel; background jobs remain in the full-screen
Jobs view and transcript, and completed work stays in those views. The Agents
sidebar hides completed, cancelled and settled-unknown rows while the
transcript and full-screen Agents view retain history; settled subagent state
is reclaimed automatically after a bounded retention window and count. New
conversations default to session swarm mode; each swarm runs a fast community
protocol that consults Codex by default alongside local workers and other
available providers/models, lists live/failed local execution seats in the
Agents panel with their provider/model (settled history stays in transcript
cards and full-screen views), keeps read-only Codex consult seats out of the
sidebar and in usage statistics only, proposes in parallel, rechecks only
contested points once, votes with recorded dissent, and leaves execution with
evidence-based parent verification. The goal chip names itself; the retired
ledger/evidence and swarm plugin fields leave the claims chip when claims
exist. The MEDJED profile also omits the jobs chip,
estimated-cost field and working interrupt hint; cache and cwd sit at the
right edge of the row. The compact
footer measures fields in terminal cells and drops whole lower-priority
fields rather than ellipsizing all of them, while the footer stays three rows
tall.

A goal's elapsed timer runs only while the goal is active (pausing, blocking
or completing freezes it). On an empty prompt, ← opens the session manager
dashboard and → focuses the Todo sidebar, returning to the last active panel;
the sidebar starts on Todo. Its stable, centered, horizontally windowed tab
strip uses readable panel names in alphabetical order, with badges and
overflow arrows only when the tabs do not all fit; Info is merged into Usage,
and the separate Info, btw, Trajectory, Workspace, Jobs, Plugins, Swarm and
MEDJED tabs are not registered by the MEDJED profile. The sidebar width is
fixed: zoom and width adjustment controls are retired. ←/→ cycle panels with
wrap-around, 1–9 and 0
select by position, and Esc returns to the draft. Inside the session manager
←/→ cross the workspace rail and session list with edge exits back to chat,
one Esc exits when no menu or confirmation is open, and the Ctrl+X background
stop binding is retired. Read-only base plugin bundles show their enabled
state without a warning mark.
The Agents panel has no top-right expand control (`Ctrl+A` opens the dashboard),
sidebar panels scroll with `PageUp`/`PageDown`, and running DeepSeek Flash
seats use the blue status marker while other running seats remain yellow.
`/usage` input/output and estimated-cost totals aggregate the main session plus
all DeepSeek subagent cost buckets and exclude Codex reviewer calls; Codex
call statistics remain separate.

## At a Glance

| Area | What Ships Here |
| --- | --- |
| **Kernel** | Go, standard library only: typed actions, manifest rendering, sandbox runner, ledger, evidence store, seal, recording proxy, operator-owned swarm plans/grants/shared inventory graph, MCP adapter, doctor |
| **Engines** | Python: `recon` and `intel` |
| **Instruments** | 28 active JSON manifests + 3 compiled-in entries, plus 17 non-loaded reference manifests under `instruments/reference/`; external binaries are operator-supplied |
| **Evidence** | Append-only hash-chain ledger, content-addressed evidence blobs, tamper-evident seals |
| **Methodology** | Operating loop, traditional + current test baselines, falsification and cleanup gates |
| **Skills** | Public-source due-diligence and OSINT skill catalog under `.agents/skills/`; sanitized, no campaign data |
| **Interface** | CLI JSON, stdio MCP server with six tools, and the [Project Website](https://pee-ka-boo.github.io/MEDJED/) |

## Architecture

- **Action Model** — closed kind vocabulary (`probe`, `scan`, `verify`,
  `credential`, `exploit`, `privesc`, `lateral`, `exfiltrate`), typed target
  and parameters, stdin-only payloads up to 8 MiB. Unknown fields are refused;
  there is no free-form shell string or `extra_args`.
- **Sandbox Runner** — `bwrap` with a read-only root bind, private `/tmp`,
  unshared PID/IPC/UTS namespaces, and one writable scratch directory.
  `--unsafe-direct` is an explicit operator-side CLI choice and is recorded.
- **Ledger and Evidence** — decisions and results append to
  `ledger/<engagement>.jsonl`; `ledger verify` recomputes the chain and head
  anchor; evidence is stored under `evidence/<sha256>`.
- **Seal** — binds ledger bytes, record count, chain tail, engagement metadata,
  and an optional proxy index into a tamper-evident manifest.
- **Operator-owned Swarm** — local workers execute only typed actions from an
  operator-issued immutable plan under a plan-bound grant (scope, kinds,
  instruments, validity, budgets, replay prevention); shared mission state is
  a hash-chained inventory graph with `requires`/`for_each`/`emit`
  orchestration, offline verification, Ed25519 grant signing, and external
  checkpoints. Graph records never grant authority; every action is checked
  at execution.
  When `--workers` is omitted, previews default to available logical CPUs,
  bounded by the plan's task capacity and grant `max_concurrent` (cap 64).
- **Engines** — recon (48 rules, 30 parsers) and local intel indexes. The
  former spend and deep-dive engines were retired on 2026-12-20; see
  [CHANGELOG.md](CHANGELOG.md) and [docs/TOOLKIT-AUDIT.md](docs/TOOLKIT-AUDIT.md).
- **Egress** — a recording HTTP/CONNECT proxy and a control client for
  CAUSEWAY, the author's independent supervised local egress gateway merged
  under `egress/`.

### CAUSEWAY Egress Gateway

CAUSEWAY is the repository author's independent supervised local egress
gateway, developed as a standalone Rust project and merged into MEDJED under
`egress/`. It is one Rust binary, one TOML configuration file, and one systemd
user unit. Each traffic class gets a stable loopback listener that accepts both
HTTP-CONNECT and SOCKS5 on the same port; the gateway supervises the data
plane, probes and scores upstreams, and switches them with health-scored,
zero-downtime failover. It is userspace-only and never touches TUN devices,
system DNS, or system routes; its runtime control surface is one local Unix
socket used by the bundled CLI and dashboard TUI. CAUSEWAY is not a third-party
dependency and keeps its own MIT license and notice. See
[egress/CAUSEWAY.md](egress/CAUSEWAY.md) for the definition and merged source
revision.

See [ARCHITECTURE.md](ARCHITECTURE.md) for the full module layout and
[IMPLEMENTATION.md](IMPLEMENTATION.md) for current limits.

## Quick Start

Requirements: Go 1.26+, Python 3.11+ (and Node.js for the optional OSV
scripts). External instrument binaries are not shipped by MEDJED; install them
from their upstream projects and review [INSTRUMENTS.md](INSTRUMENTS.md).
Host-specific components and current portability status are described in
[Platform Notes](docs/PLATFORM.md).

```sh
git clone https://github.com/pee-ka-boo/MEDJED.git
cd MEDJED

# Public-tree checks and dependency scan
make hygiene
make osv-test
make osv

# Kernel, Go and Python test suites
make check

# Build and run the local landing check
make landing

# Optional: install the kernel and reviewed CAUSEWAY binary
make install PREFIX="$HOME/.local"
medjed doctor
```

The installer refuses to replace a symbolic-link launcher. Use a separate
installation prefix when needed. See the [Makefile](Makefile), the
[Landing Script](scripts/landing.sh), and the
[Public Repository Checks](docs/PUBLIC-REPO.md).

## Skills

The public skill catalog under `.agents/skills/` provides sanitized
instructions and supporting tools for public-source investigation work. No
campaign records, target observations, personal data, or secrets are included.

| Skill | Purpose |
| --- | --- |
| [`due-diligence`](.agents/skills/due-diligence/SKILL.md) | Person/company/institution due-diligence loop: scope, source log, evidence labels, ownership/dispute/financing/academic/network tracks, report checks |
| [`social-profile`](.agents/skills/social-profile/SKILL.md) | Bounded public name sweep and handle observations; network collection needs an explicit egress lane |
| [`relation-map`](.agents/skills/relation-map/SKILL.md) | Reproducible entity/relationship map (JSON, Mermaid, Graphviz) from declared inputs |
| [`chain-analysis`](.agents/skills/chain-analysis/SKILL.md) | Public on-chain reading and OFAC SDN address cross-check |
| [`geo-estimate`](.agents/skills/geo-estimate/SKILL.md) | Manual + optional offline image-geolocation lead; never evidence |
| [`exposure-selfcheck`](.agents/skills/exposure-selfcheck/SKILL.md) | Read-only operator workstation/workspace exposure check |
| [`login-protocol-recon`](.agents/skills/login-protocol-recon/SKILL.md) | Pre-credential login protocol facts; no credential guessing |
| [`agent-social-engineering`](.agents/skills/agent-social-engineering/SKILL.md) | Authorized agent-directed trust-boundary review with canary-first operator-approved fixtures; never targets people or real credentials |

Repository-maintenance skills used by the development workspace are not part of
this public catalog. See [docs/SKILLS.md](docs/SKILLS.md) for tools, paths and
boundaries.

## Safety and Evidence Model

- **Evidence Before Claim.** A finding needs a reproducible artifact, an
  evidence tier, a counter-check, and a cleanup record.
- **Version Match Is Not Exploitability.** Reachability, authentication gates,
  configuration, and explicit validation are separate questions.
- **Low-Observability Defaults.** MEDJED is designed for passive/read-only
  evidence first, low concurrency, sparse targeted probes, and minimal
  follow-up. No DDoS, credential spraying, or persistent webshells in the
  default methodology; stop once the evidence is sufficient.
- **Known Boundary.** The sandbox shares host networking and exposes the host
  filesystem read-only; it is not a confidentiality or egress boundary on its
  own. Seals are tamper-evident, not signatures. Evidence is stored
  unencrypted; protect the evidence root and transcripts separately.

Read the [Methodology](docs/METHODOLOGY.md), the
[Audit-Pattern Notes](docs/notes/audit-patterns.md), and the
[Trust Boundary](docs/TRUST-BOUNDARY.md) before running an assessment.



CyberSploit comparison is offline candidate generation: `medjed intel live cybersploit --input PATH` reads a CyberSploit-aligned `vulns.jsonl` export or an explicit L0 metadata cache, cites CyberSploit, and marks metadata-only rows; version/aspect matches never establish exploitability. L0 metadata is not a scraping or mirroring license, and full L1-L3 records require the project's request process. Never fabricate organizations, people, contact details, supplier identities or official-sounding names, and never register accounts or submit supplier/partner forms; see [methodology Stage 0](docs/METHODOLOGY.md) for minimum-footprint rules and stop conditions.



Target-written artifacts may be sealed locally with an identifiable `medjed-artifact-envelope/v1` (AES-256-GCM, local 0600 vault, no keys/plaintext on target, no target-side decryptor or defense suppression); a dedicated local-only artifact-crypto group owns sealing/opening and hands sealed blobs to write owners. See [Artifact envelope spec](docs/ARTIFACT-ENVELOPE.md).

## Documentation

| Document | Purpose |
| --- | --- |
| [Architecture](ARCHITECTURE.md) | Kernel, action model, ledger/evidence/seal, engines, host integration |
| [Implementation Status](IMPLEMENTATION.md) | Component coverage and known limits |
| [Instruments](INSTRUMENTS.md) | Active and reference manifests, reversibility, lane preference, manifest rules |
| [Methodology](docs/METHODOLOGY.md) | Operating loop, baselines, gates, deliverables, reviewer rules |
| [Audit-Pattern Notes](docs/notes/audit-patterns.md) | Generalized, sanitized lessons from field practice |
| [Toolkit Audit](docs/TOOLKIT-AUDIT.md) | Manifest redundancy/gap audit and installer coverage |
| [Skills](docs/SKILLS.md) | Public-source due-diligence and OSINT skill catalog, tools and boundaries |
| [CAUSEWAY Egress Gateway](egress/CAUSEWAY.md) | Author's independent local egress gateway: definition, merged revision, integration |
| [Trust Boundary](docs/TRUST-BOUNDARY.md) | Runtime surface, evidence semantics, host separation |
| [Public Repository Checks](docs/PUBLIC-REPO.md) | Release hygiene and exclusion rules |
| [Engineering Pitfalls](docs/PITFALLS.md) | Recurring configuration/runtime drift, launcher and parity traps |
| [Security Policy](SECURITY.md) | How to report a defect privately |
| [Contributing](CONTRIBUTING.md) | Contribution and review rules |
| [Change History](CHANGELOG.md) | Versioned changes |

## License and Provenance

AGPL-3.0-or-later. See [LICENSE](LICENSE) and [NOTICE](NOTICE) for the required
notice and third-party components. CAUSEWAY, the author's independent local
egress gateway merged under `egress/`, retains its own MIT license and notice.
PayloadsAllTheThings retains its upstream MIT notice under `corpus/payloads/`.
External instrument binaries keep their own repositories, licenses, and terms.
