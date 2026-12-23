# Toolkit audit — 2026-12-20

## Scope and case evidence

This audit supersedes the 2026-12-19 inventory after four authorized
assessments. Their ledgers and reports showed:

- All four used the kernel/ledger/claims, CAUSEWAY, and mission-local
  fixed-argv lane manifests.
- One also executed seven shipped manifests (`curl`, `dd-http-head`,
  `dd-nmap-discover`, `recon-curl`, `recon-httpx`, `recon-nmap`, `recon-nuclei`)
  and directly called two more.
- The other three used only mission-local manifests.
- `medjed spend` and its rules/instruments were not invoked and contradict the
  methodology's prohibition on credential guessing, spraying, and brute-force
  attempts.
- The deep-dive engine was not used to produce a result; one attempt reported a
  state-schema mismatch. Its dedicated manifests were used only as generic
  HTTP/Nmap transports in one case.

## Retired on 2026-12-20

Preserved in Git history rather than active source:

- `spend/`, `rules/spend/`, `instruments/spend-hydra.json`, the compiled-in
  `hydra` instrument, and the `medjed spend` command.
- `deepdive/`, `rules/deepdive/`, the eleven `dd-*` transport manifests, the
  `medjed deepdive` command, and the `benchmark/` development harness that
  depended on it.
- High-noise / prohibited-policy manifests: `hydra`, `hashcat`, `john`,
  `kerbrute`, `masscan`, `rustscan`.
- Duplicate generic alias `subfinder.json`; `recon-subfinder.json` remains the
  single active subfinder contract.

Historical ledgers, claims, evidence, campaign artifacts, and public
provenance notes are unchanged.

## Active catalog (28 manifests + 3 built-ins)

- Compiled-in: `nmap`, `httpx`, `nuclei`.
- Active manifests: `curl` plus the 27 `recon-*` manifests required by the
  48-rule recon corpus.

## Reference catalog (17 manifests)

`instruments/reference/` holds non-loaded reviewed manifests for specialized
surfaces (AD/identity, remote access, generic web tools): `certipy`, `chisel`,
`evil-winrm`, `feroxbuster`, `gobuster`, `ldapsearch`, `naabu`, `nc`, `nikto`,
`nxc`, `redis-cli`, `smbclient`, `ssh`, `whatweb`, `wpscan`, `ffuf`, `sqlmap`.
Copy one into `instruments/` or a mission-local directory after reviewing
scope, side effects, and rate limits.

`medjed doctor`, `medjed instruments`, and the kernel load only top-level
`instruments/*.json`. The reference subdirectory is installed for offline
reference; it is not an implicit grant to run a tool. The 48-rule recon corpus
is under `recon/rules/`.

## Missing / gap findings

### Installer coverage

`scripts/install-tools.sh` is a provisioning helper for the reviewed
toolchain; external binaries remain operator-supplied. It no longer installs
the retired credential/high-noise tools (`hydra`, `hashcat`, `john`,
`kerbrute`, `rustscan`).

### Methodology-v2 capability gaps

The typed target model and manifests remain host/service/URL oriented.
Methodology v2 adds identity, cloud, CI-CD, gRPC/WebSocket, source/SAST and
Java-deserialization surfaces. No reviewed typed manifests currently cover:

- cloud/Kubernetes/IaC: `kubectl`, `trivy`, `checkov`, `prowler`/`scoutsuite`;
- gRPC/WebSocket: `grpcurl`, `websocat`;
- source/CI/secret/SBOM: `semgrep`, `gitleaks` (TruffleHog covers part of
  secret scanning), SBOM/dependency tools;
- AD/identity collection beyond the reference manifests: Impacket/BloodHound;
- Java deserialization payload tooling: `ysoserial`/`marshalsec`.

Recommended: extend the target/action model first, then add reviewed
manifests with strict argv/params and side-effect classes.

## Stealth / high-noise policy

The methodology prohibits DDoS, brute-force/credential guessing, spraying,
stuffing, and high-volume flooding. The active catalog omits credential-attack
and high-rate scanner manifests; the installer no longer provisions them.

## Alignment status

- Active `instruments/`: identical in the private and public trees (28/28)
  plus 3 built-ins.
- Reference `instruments/reference/`: identical in both trees (17/17).
- Documentation (`README.md`, `ARCHITECTURE.md`, `INSTRUMENTS.md`,
  `DEEPDIVE.md`, `IMPLEMENTATION.md`) reflects the retired components.
- Kernel source and tests: private `toolkit/kernel/` and public `kernel/` are
  kept identical, including the operator-owned `grant` and `swarm` packages.
