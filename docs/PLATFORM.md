# Platform notes and portability

MEDJED is written as a portable typed-action platform. The kernel and Python
engines share one code base across hosts; host-specific isolation, egress,
packaging and instrument installation are kept in explicit adapters or scripts.
The reference CI environment is Linux, but the project does not require Linux
for its core model, ledger, evidence formats, rules or Python engines.

## Component status

| Component | Portability | Current host-specific points |
| --- | --- | --- |
| Go kernel (`kernel/`) | Builds with `GOOS=darwin GOARCH=arm64`; standard library only | `bwrap` sandbox runner is Linux-oriented; without a sandbox the runner fails closed unless the operator passes `--unsafe-direct` (recorded as `sandbox=none`). Process identity lookups for `egress stop` use `/proc` on Linux and fail closed elsewhere. The egress Unix-socket peer check requires a platform implementation and refuses connections on non-Linux hosts. |
| Python engines (`recon/`, `intel/`) | Portable standard-library Python 3.11+; no host syscall bindings | Parsed tools and their output formats are host-independent; the external binaries must be installed for the host. |
| CAUSEWAY egress (`egress/`) | Rust source builds on Unix hosts, but the current data-plane integration is reference-host specific | Reads Linux `/proc/net/route` and `/proc/net/ipv6_route` for default-route observation, uses Linux `/proc` for adapter workspace identity and socket ownership, relies on Linux resolver symbols for the adapter, and ships an x86_64 Linux data-plane installer plus a systemd unit. A macOS port needs a route/process observation adapter, a `launchd` unit, and an arm64 data-plane distribution. |
| Instrument toolchain | External binaries are operator-supplied; most have macOS arm64 builds | `scripts/install-tools.sh` automates `dnf`-based hosts. On macOS, install equivalent upstream packages with Homebrew or the upstream installers and validate each manifest's arguments and paths. |
| OSV helper (`scripts/osv/`) | Node.js script | The pinned `osv-scanner` binary and digest table currently cover Linux x64 and arm64 only; other hosts need a matching asset and digest before `make osv` can run. |
| Separately distributed terminal client | Node.js/TypeScript; platform-specific branches exist for macOS (`pbpaste`/`pbcopy`, `open`, JXA clipboard images) and Windows | The client's native optional dependencies include darwin-arm64 builds. Its launcher/profile setup and host integration must be validated on the target host; the MCP profile currently relies on the kernel sandbox defaults described above. |

## arm64 macOS assessment

The core stack is close to portable, but a full turnkey MEDJED installation on
arm64 macOS is **not complete today**:

1. **Kernel and engines are ready to compile.** `GOOS=darwin GOARCH=arm64 go
   build ./...` succeeds for the kernel, and the Python engines have no
   Linux-only imports or syscalls. The ledger, evidence store, manifests,
   grants and swarm graph formats are host-independent.
2. **Action execution needs a sandbox decision.** `bwrap` is unavailable on
   macOS. The kernel therefore refuses unsandboxed execution unless the
   operator records `--unsafe-direct`; the bundled profile does not pass it.
   A macOS sandbox backend (`sandbox-exec`/Seatbelt or another isolated
   runner) or an explicit, audited unsandboxed policy is required before
   MCP-driven actions are usable.
3. **CAUSEWAY needs a port or must remain disabled.** Its data-plane workspace
   identity, default-route observation and adapter ownership checks depend on
   `/proc`, and its installer/supervisor target Linux. The kernel egress client
   also needs a macOS peer-credential implementation. Until these are ported,
   run without CAUSEWAY and use the recording proxy or another egress control
   appropriate to the host.
4. **Packaging and tool installation need adaptation.** `scripts/osv/scan.mjs`
   requires a Linux `osv-scanner` asset, `scripts/install-tools.sh` is
   `dnf`-oriented, and `scripts/build-causeway.sh`/the Makefile install path
   assume a host that can build the CAUSEWAY data plane. The separate terminal
   client has darwin-arm64 native dependencies in its lockfile, but its
   profile setup, MCP configuration and native binary checks need a macOS
   validation pass.

A practical migration path is: ship the Go kernel and Python engines first,
make the egress feature optional on macOS, add a sandbox backend or explicit
unsandboxed profile choice with ledger visibility, port CAUSEWAY's host
observation and service packaging, add Homebrew/manual tool instructions and
a darwin-arm64 OSV asset digest, then run the kernel, engine and terminal
suites on an arm64 macOS runner before declaring full support.
