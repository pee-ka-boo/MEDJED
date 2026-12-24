# Changelog

Notable changes to this public repository. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/). The version is the `VERSION` file; the kernel, engines, rules, instruments, and documentation are released together.

## [Unreleased]

- **English-only external review and autonomous orchestration:** Codex prompts must be English (CJK rejected by workers); MEDJED acts decisively, treats refusals as non-votes, and decomposes ambiguous questions once without bypassing safety.
### Added

- **Methodology v2.3 — swarm toolkit and data flywheel alignment.** Public methodology now documents Analysis & Evidence Integrity (counter-deception, evidence trust schema, poisoning quarantine, retraction/claim invalidation), Deliberation Groups and the `medjed group` contract, dynamic timeboxing and concurrency estimation, a read-only anomaly watchdog, live group state, group-first question routing, a generic privilege-escalation playbook, session-phase data-flywheel guidance, one living report, and post-internalization cleanup.
- **External consultation.** Codex consult is English-only, neutral-brief, fresh ephemeral, with refusal/timeout non-votes and one-round decomposition.
### Added

- **Artifact-crypto envelope.** Added the `medjed-artifact-envelope/v1` specification and methodology role: local-only artifact-crypto group seals target-written content with AES-256-GCM, local 0600 keys, bound metadata/plaintext hash and audit; no target-side decryptor, remote key retrieval, plaintext fallback or defense suppression. The envelope remains identifiable; evidence should stay off target systems.
- **CyberSploit comparison adapter.** `medjed intel live cybersploit --input PATH` compares a CyberSploit-aligned `vulns.jsonl` export or an explicitly downloaded L0 metadata cache offline, returning ranked candidates with CVE/non-CVE ids, component/version, aspect coverage, provenance, evidence paths, a metadata-only marker and CyberSploit attribution. Candidate matches never establish exploitability; L1-L3 full records remain request-only.
- **Minimum-footprint and identity policy.** Methodology now prohibits fabricated organizations, people, contact details or supplier identities, account registration/supplier forms, and public uploads; defensive/operational signals are stop conditions. Added guidance for named provider-key slots and per-key rate-limit measurement.

### Security

- Ordinary `check`/`exec` actions do not enforce engagement scope, approval
  grants or budget policy. The operator-owned swarm path additionally requires
  a plan-bound grant bound to the plan digest, kinds, instruments, validity,
  budgets and replay prevention at execution; graph records never grant
  authority. Earlier release entries describe the earlier ordinary-action
  behavior. See [the current trust boundary](docs/TRUST-BOUNDARY.md).
- Update the vendored Rust lockfile to `serde_json` 1.0.157.
- Check public source paths, dependency inventory and required notices.
- Keep proxy defaults and host-specific paths out of public examples.

### Added

- **Platform notes and macOS arm64 assessment.** Add `docs/PLATFORM.md`
  describing component portability, host-specific adapters and the remaining
  gaps for a complete arm64 macOS installation (sandbox runner, CAUSEWAY
  data-plane integration, installer/tooling and OSV asset coverage).
- **Operator-owned swarm kernel layer.** Add `medjed swarm` plans and
  plan-bound grants, local multi-worker execution with pause/resume/cancel,
  hash-chained shared inventory graphs with `requires`/`for_each`/`emit`
  orchestration and offline verification, Ed25519 grant signing and trusted
  external checkpoints, session-bound state roots, and the sanitized
  `agent-social-engineering` skill. The public tree ships the kernel CLI and
  tests; terminal UI, profiles and operator settings remain separate.
- **Website share preview and tagline.** The project page now advertises
  `In. Done. Gone.` and a black-background, logo-only 1200×630 thumbnail
  (`web/og-image.png`) through absolute Open Graph/Twitter URLs, so mobile
  Safari link previews show the Medjed mark instead of no image.
- **Project mark.** `logo/medjed-mark.png` is the MEDJED mark — the Egyptian
  god Medjed, a veiled figure with white eyes and a gold scalloped hem —
  extracted from the generated artwork with a transparent background.
  `logo/medjed-mark.svg` is the vector version traced from the PNG;
  `logo/medjed-mark-white.svg` and `logo/medjed-mark-white.png` are the white
  variant for dark backgrounds. The README and the project page select the
  dark or white figure with `<picture>` and `prefers-color-scheme`, and the
  site icon uses the same figure. The earlier vector glyph and lockup were
  removed from `logo/`; the Medjed mark is the only logo asset.

### Changed

- **Consult visibility, sidebar paging and usage aggregation.** Codex consult
  seats are hidden from the Agents sidebar and retained as usage statistics
  only; running DeepSeek Flash seats use the blue marker while other running
  seats remain yellow; sidebar panels scroll with `PageUp`/`PageDown`; the
  Agents panel's top-right expand control is removed (`Ctrl+A` remains the
  dashboard). `/usage` input/output and estimated-cost rows aggregate the main
  session plus all DeepSeek subagent cost buckets and exclude Codex reviewer
  calls.
- **Terminal sidebar and session-manager cleanup.** Merge the Info sidebar
  sections into Usage, sort sidebar tabs alphabetically, and default the
  sidebar to Todo. Center the tab strip and show overflow arrows only when
  tabs do not all fit. Retire the separate Info, btw, Trajectory, Workspace,
  Jobs, Plugins, Swarm and MEDJED panels in the MEDJED profile, the MEDJED
  ledger/evidence, swarm, jobs, estimated-cost and working interrupt-hint footer fields, sidebar zoom
  and width adjustment (keys, divider drag and setting), the `/q` exit alias,
  and the session-manager Ctrl+X background-session stop binding. Running
  jobs no longer flash the Jobs tab; the Agents sidebar hides completed,
  cancelled and settled-unknown rows while the transcript and full-screen
  Agents view retain history, and settled subagent state is reclaimed after a
  bounded TTL/count window without dropping live rows or the viewed detail;
  cache and cwd sit at the right edge of the status row; and
  read-only base plugin bundles render their enabled state without a warning
  mark.
- **Swarm preview worker defaults.** When `--workers` is omitted, swarm
  previews now default to the host's available logical CPUs, bounded by the
  plan's task capacity and the grant's `max_concurrent`, instead of a single
  worker; explicit values up to the 64-worker cap still win.
- **Swarm mode default and community protocol.** New terminal conversations
  start in session swarm mode with the parallel workflow guidance already
  attached; `/swarm off` disables it explicitly per session and `/swarm on`
  re-enables it. Each swarm runs a fast community with bounded distinct
  deliberative lenses alongside CPU-sized execution fan-out: Codex consultation
  is default-on, seats may use different providers/models, live/failed local
  execution seats appear in the Agents panel with their provider/model
  (settled history stays in transcript cards and full-screen views), and
  read-only Codex consult seats stay out of the sidebar as usage statistics.
  Seats propose independently with evidence refs, only contested points get
  one neutral-label recheck, votes carry rationale and confidence, and raw
  evidence or failing tests override any tally while execution remains with
  evidence-based parent verification.
- **Repository layout consolidation.** Merge the non-loaded reference
  manifests into `instruments/reference/` and move the recon rule corpus from
  `rules/recon/` to `recon/rules/`, so top-level directories no longer overlap
  by content category. Kernel, recon, installer and tests follow the new
  defaults.
- **Methodology: difficulty triage and neutral parallel consultation.** Document
  the default loop for identifying difficult points, decomposing them into
  bounded neutral questions and consulting Codex in parallel with read-only
  ephemeral headless sessions (default 1–8, up to 32 bounded questions,
  concurrency up to 32), plus the parent verification and failure
  fallback duties.
- **Operator-owned swarm methodology.** Document plan-bound grants, bounded
  local workers, shared inventory graph orchestration, session isolation and
  agent-directed social-engineering guardrails alongside the sanitized skill.
- **Terminal interaction notes.** Document the empty-prompt ← / → navigation
  between the session-manager dashboard and Todo sidebar, the stable readable
  sidebar tab strip and remembered active panel, wrap-around panel cycling
  with 1–9/0 jumps, edge-exit pane switching with one-press Esc in the
  session manager, and goal elapsed-time freezing on pause/complete. Retire
  the Ctrl+B sidebar toggle, Alt+H background shortcut and Alt+Up prompt
  retraction; queued messages are recalled with ↑/Esc as documented.
- **Platform-neutral documentation.** Describe the project by its portable
  action model rather than a single host OS across the README, site,
  contributor rules, security policy and trust-boundary notes; keep
  host-specific implementation details in the platform notes.
- **Toolkit simplification (2026-12-20).** Retired the unused `spend` and
  `deepdive` engines, their rules, transports, CLI commands, and the
  deep-dive benchmark harness; active instruments are now 28 manifests plus
  three built-ins (`nmap`, `httpx`, `nuclei`). Seventeen specialized
  manifests moved to the non-loaded `instruments/reference/` directory.
  Prohibited or high-noise credential/high-rate manifests (`hydra`,
  `hashcat`, `john`, `kerbrute`, `masscan`, `rustscan`, `spend-hydra`) were
  removed from active source; historical ledgers and provenance remain
  readable. See `docs/TOOLKIT-AUDIT.md`.
- **Terminal status footer design.** Document the separately distributed
  terminal client's live-work indicators for subagents, background jobs and
  in-flight tools, readable ledger/evidence/claims plugin labels, width-aware
  chip selection, hover details and routes to the Agents and Jobs views. The
  public tree still ships no terminal interface, model settings or operator
  profiles.
- **Terminal prompt input wrapping.** The separately distributed terminal
  client's home input now wraps long prompts across rows with a
  caret-following window and copies wrapped prompts without screen-border or
  indentation artifacts.
- Clarify the public CLI and terminal distribution boundary.
- **Project page identity.** The page pairs the theme-aware Medjed mark with a
  tracked MEDJED wordmark and a gold rule; the obsolete
  `web/medjed-wordmark.svg` is removed, and `web/favicon.svg` is the Medjed
  site icon.
- **Nuclei template root** moved from `/usr/share/nuclei-templates` to
  `/usr/local/share/nuclei-templates`, which is writable and conventional;
  the manifest, installer, and documentation agree.
- **Portable install and build.** The Makefile uses `install -d` plus
  `install -m 0755` instead of the GNU-only `install -Dm755`;
  `scripts/build-causeway.sh` installs portably and runs `cargo fetch` once when
  the offline build finds a cold crate cache.

### Fixed

- **Sidebar panel switching and tabs.** With the Todo sidebar focused, ←/→
  now cycle the side panels and Esc returns to the draft instead of ← leaving
  the sidebar. Panel tabs use readable labels in a stable, horizontally
  windowed strip instead of symbol icons, and switching remembers the last
  active panel.
- **Installer write surface.** `scripts/install-tools.sh` left two visible
  directories in the home directory. Go's checksum-database cache follows
  `GOPATH`, which was not pinned; the installer now pins it under
  `~/.local/share/go` beside the module and build caches, and takes `GOENV`
  from the path Go reports instead of a hard-coded one. nuclei installs the
  collection it keeps for itself under `~/nuclei-templates` on a first run and
  rewrites that directory whenever the collection is missing or outdated; the
  installer now points that root at a directory beside the nuclei
  configuration. The instruments are not affected, because every nuclei
  manifest passes `-t` and names the pinned tree, which is never used as the
  nuclei root. A root the operator chose is left alone. `--check` prints a
  note when the root is not where the installer puts it or a collection
  installed earlier is left behind; that configuration entry is the one write
  outside `~/.local`, and the script's header and usage text say so.
- **Installer exit code.** `scripts/install-tools.sh --check` printed "all
  tools present" and exited 0 while `smbclient` was missing, and an install
  run ended with `install complete` after a base package had failed. The exit
  code now follows the prerequisites the tools need as well as the provisioned
  tools; `cargo`, a fallback for rustscan, is reported but not required.
- The smoke workflow uses the same public source checks as `make hygiene`.
  The checks report filenames without including matched data.
- **Deep-dive privesc transport.** All 14 `dd-http-privesc` templates passed a
  bare shell command, but the lab's `/exec` endpoint reads `?cmd=<shell>` and
  `dd-http-privesc` renders the value through `curl --get --data-urlencode`.
  Every template now supplies the full `cmd=<shell>` value, matching
  `dd-http-flag`; a corpus test enforces the convention.
- **Portable tests.** The egress control-socket tests use a short socket path;
  the proxy WAL/index failure tests use a FIFO with a closing reader; the spend
  doctor test resolves `true` through `PATH`.
- **Manifest/document drift.** `recon/rules/README.md` now names
  `enum4linux-ng`, matching the `recon-enum4linux` manifest, and
  `INSTRUMENTS.md` lists the same binary.
- **`docs/PUBLIC-REPO.md` verification note** now distinguishes the 19 readiness
  checks from the 48-entry instrument tool matrix.
- **Documentation accuracy.** `IMPLEMENTATION.md` labels the 3/3 benchmark
  matrix as the stub-engine harness check and records the real-engine status;
  `DEEPDIVE.md` states the full-chain run as an acceptance check rather than a
  delivered result; the online harness is
  described as outside this snapshot; `deepdive/README.md` and `DEEPDIVE.md`
  point at the root `DEEPDIVE.md`.
- **Public-tree hygiene.** The gate test fixture uses `operator` instead of the
  maintainer's first name; `scripts/landing.sh` and `benchmark/run.py` use the
  system temp directory instead of an agent-harness path; the recon CLI
  docstring no longer cites a private planning document; the vendored egress
  README no longer names the maintainer's other projects; `.gitignore` drops an
  internal review-artifact directory.
- **Installer coverage.** The Fedora package set now includes `bubblewrap`, so
  the sandbox the README requires is provisioned rather than assumed.

## [0.1.0] - 2026-12-10

First public snapshot.

### Added

- **Kernel** (`kernel/`, module `medjed.dev/kernel`, Go 1.26): fail-closed RoE gate, hash-chained ledger with a head anchor, seal/verify, approval store, claims with evidence receipts, bubblewrap sandbox runner, MCP server, Causeway control client, recording HTTP/CONNECT proxy, and the `medjed` CLI.
- **Recon engine** (`recon/`): Python 3.11+ stdlib breadth engine with 48 rules, 30 parsers, and the six-beat loop; 272 tests (two skipped).
- **Spend engine** (`spend/`): Python 3.11+ stdlib credential planner with 9 rules, flat budgets, lockout handling, and keyed state; 152 tests.
- **Intel engine** (`intel/`): Python 3.11+ stdlib local CVE/PoC/technique/law indexes, live lookups, and five MCP tools; 130 tests.
- **Deep-dive engine** (`deepdive/`): Python 3.11+ stdlib deterministic template engine with 36 templates across map, access, escalate, pivot, and lateral; the report phase writes `report.json` and `report.md`; 93 tests.
- **Instruments**: 63 typed JSON manifests plus 4 built-ins (67 listed), including 11 `dd-*` deep-dive instruments.
- **Proxy**: built-in recording HTTP/CONNECT proxy with name and address scope checks, CNAME-chain judgement, dial-time re-check, and a sealable proxy index.
- **Egress**: merged CAUSEWAY egress gateway (the author's independent MIT-licensed local egress project, revision `fde6203`) behind `medjed egress`, with health-scored failover and a control socket.
- **Benchmark**: six-node lab benchmark (map, foothold, privesc, pivot, lateral, report), three cases, oracle/ledger/evidence cross-check, coverage and trajectory artifacts; 47 tests.
- **Corpus**: derived indexes for 375 CVE rows, 1,139 PoC rows, 45 technique rows, and 278 law rows; vendored PayloadsAllTheThings pages under MIT.
- **Documentation**: README, ARCHITECTURE, DEEPDIVE, INSTRUMENTS, IMPLEMENTATION, ABSORPTION, SECURITY, CONTRIBUTING, and this changelog.
- **CI**: `smoke` workflow for the Go and Python test suites and the CLI smoke checks.
- **Tests**: 694 Python tests at delivery (two skipped in recon), plus the Go test suites.
