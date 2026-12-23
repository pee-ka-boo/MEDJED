# Instruments

Medjed runs commodity security tools through typed manifests. A manifest is an
invocation descriptor: it names the binary, the technique kinds it may serve,
its reversibility, whether it prefers the egress lane, and the closed set of
parameters the kernel may render into argv. The manifest is not a copy of the
tool, a wrapper library, or a license grant.

The active set is **28 JSON manifests** under `instruments/` plus **three
compiled-in entries** (`nmap`, `httpx`, `nuclei`). A manifest may not redefine a
built-in, and a manifest that references an undeclared parameter, an unknown
kind, or a duplicate name refuses the whole load.

`instruments/reference/` holds **17 reviewed reference manifests** for
specialized surfaces. They are not loaded by `medjed instruments`, `medjed
doctor`, or the kernel until copied into `instruments/` or a mission-local
instrument directory after review.

## How to read the table

- **Name** is the instrument name used in an action's `instrument` field.
- **Binary** is the executable the manifest renders. Medjed does not ship these
  binaries; install them from their upstream projects.
- **Kinds** are the action kinds the instrument may serve. A missing kind is a
  refusal, not a fallback.
- **Reversibility** is the worst effect an invocation can have: `read` leaves
  the target unchanged, `write` changes recoverable state, `destructive` can
  remove or break state.
- **Prefers lane** means the instrument is most useful through the egress
  plane. Treat this as advisory. Enforce network restrictions externally.

The tables are a capability map, not a license grant. Each instrument keeps
its own upstream license and repository. Medjed does not vendor, relicense, or
warrant these programs. Check the upstream project for the license, the exact
version, and the flags the manifest renders; the manifests are the
authoritative invocation definitions. Where a project's licensing is unclear,
the answer is "see upstream", not an assumption.

See [docs/TOOLKIT-AUDIT.md](docs/TOOLKIT-AUDIT.md) for the manifest audit and
the 2026-12-20 retirement record.

## Built-in instruments

| Name | Binary | Kinds | Reversibility | Prefers lane |
|---|---|---|---|---|
| `nmap` | nmap | probe, scan | read | no |
| `httpx` | httpx | probe | read | yes |
| `nuclei` | nuclei | scan, verify | write | yes |

## Active manifests (`instruments/`)

| Name | Binary | Kinds | Reversibility | Prefers lane |
|---|---|---|---|---|
| `curl` | curl | probe, verify | read | no |
| `recon-amass` | amass | probe | read | no |
| `recon-arjun` | arjun | scan | read | yes |
| `recon-curl` | curl | probe, verify | read | yes |
| `recon-curl-redirect` | curl | verify | read | yes |
| `recon-curl-ssrf` | curl | verify | read | yes |
| `recon-dalfox` | dalfox | verify | write | yes |
| `recon-dnsrecon` | dnsrecon | probe | read | no |
| `recon-dnsx` | dnsx | probe | read | no |
| `recon-enum4linux` | enum4linux-ng | scan | read | no |
| `recon-ffuf` | ffuf | scan | read | yes |
| `recon-gau` | gau | probe | read | no |
| `recon-git-dumper` | git-dumper | scan | read | yes |
| `recon-graphw00f` | graphw00f | probe | read | yes |
| `recon-h2csmuggler` | h2csmuggler | verify | write | yes |
| `recon-httpx` | httpx | probe | read | yes |
| `recon-jsluice` | jsluice | probe | read | no |
| `recon-jwt_tool` | jwt_tool | verify | read | no |
| `recon-katana` | katana | scan | read | yes |
| `recon-kr` | kr | scan | read | yes |
| `recon-nmap` | nmap | scan | read | no |
| `recon-nuclei` | nuclei | scan, verify | write | yes |
| `recon-sqlmap` | sqlmap | verify, exploit | write | yes |
| `recon-subfinder` | subfinder | probe | read | no |
| `recon-trufflehog` | trufflehog | scan | read | no |
| `recon-uncover` | uncover | probe | read | no |
| `recon-whois` | whois | probe | read | no |
| `recon-wpscan` | wpscan | scan, verify | read | yes |

## Reference manifests (`instruments/reference/`, not loaded by default)

| Name | Binary | Kinds | Reversibility | Prefers lane |
|---|---|---|---|---|
| `certipy` | certipy | probe, credential, exploit | write | no |
| `chisel` | chisel | lateral | write | no |
| `evil-winrm` | evil-winrm | lateral | write | no |
| `feroxbuster` | feroxbuster | scan | read | no |
| `ffuf` | ffuf | scan | read | no |
| `gobuster` | gobuster | scan | read | no |
| `ldapsearch` | ldapsearch | probe, credential | read | no |
| `naabu` | naabu | scan | read | no |
| `nc` | nc | probe, lateral | read | no |
| `nikto` | nikto | scan, verify | read | no |
| `nxc` | nxc | probe, credential, lateral | write | no |
| `redis-cli` | redis-cli | probe, exploit | write | no |
| `smbclient` | smbclient | probe, credential | read | no |
| `sqlmap` | sqlmap | verify, exploit | write | no |
| `ssh` | ssh | probe, lateral | write | no |
| `whatweb` | whatweb | probe | read | no |
| `wpscan` | wpscan | scan, verify | read | no |

## Retired manifests

The 2026-12-20 simplification removed `hydra`, `hashcat`, `john`, `kerbrute`,
`masscan`, `rustscan`, `spend-hydra`, and the eleven `dd-*` transport
manifests from active source. Historical ledgers remain readable; the
manifests are preserved in Git history.

## Upstream projects

The binaries above come from the following projects. The list is for
identification and attribution-by-reference, not a statement about any
project's license or redistribution terms:

- Network and DNS: Nmap, Naabu, Netcat, dnsx, dnsrecon, whois, Uncover, gau,
  Amass, Subfinder.
- Web: HTTPX, WhatWeb, Nikto, WPScan, ffuf, Feroxbuster, Gobuster, Katana,
  Arjun, jsluice, graphw00f, git-dumper, TruffleHog, Kiterunner (`kr`), Nuclei,
  SQLMap, Dalfox, jwt_tool, h2csmuggler, curl.
- Credentials and AD: NetExec (`nxc`), Certipy, OpenLDAP (`ldapsearch`), Samba
  (`smbclient`), enum4linux-ng.
- Remote access: OpenSSH (`ssh`), Chisel, Evil-WinRM, Redis (`redis-cli`).

Each project's repository is the authority for its license, version, and
documentation. A manifest may pin flags that only a compatible version accepts;
if a tool's interface changes, the manifest is the place to fix it.

## Licensing boundary

The manifests and the engine code are part of medjed and carry medjed's
AGPL-3.0 license. The referenced programs are separate works under their own
terms. This repository does not redistribute their binaries, source, or
documentation. A deployment that installs them is responsible for complying
with each upstream license, including any copyleft or source-offer obligation.
Names and marks belong to their respective projects.

If an upstream project believes a manifest misstates its interface or
licensing, open an issue in this repository; the manifest is the artifact to
correct.
