# CAUSEWAY egress gateway

CAUSEWAY is the repository author's independent supervised local egress
gateway. It was developed as a standalone Rust project and merged into MEDJED
under `egress/` as the data plane behind `medjed egress`. It is not a
third-party dependency.

## What it is

CAUSEWAY is one Rust binary, one TOML configuration file, and one systemd user
unit. Each traffic class gets a stable loopback listener that accepts both
HTTP-CONNECT and SOCKS5 on the same port, detected from the first byte;
connections are piped at L4 to the active data plane. The gateway supervises an
external adapter process, probes upstreams, scores them with success and RTT
EMAs, and switches upstreams with health-scored, zero-downtime failover. Its
selection policy is explicit configuration: a region allowlist for automatic
paths and a pinned mode where the active node changes only on operator action.

It is userspace-only: it never touches TUN devices, system DNS, or system
routes, and listeners must bind loopback addresses. The runtime control surface
is one local Unix socket used by the bundled `status`, `switch`, and `sites`
CLI subcommands and the dashboard TUI. See [README](README.md) and
[PITFALLS](PITFALLS.md) for the design and operational details.

## Merged source

- Revision: `fde6203dabb74437a9cb2ef5f1141e515b53f90c` (branch `main`;
  commit date 2026-12-03T00:59:06+08:00).
- License: MIT. [LICENSE](LICENSE) and [NOTICE](NOTICE) remain with the
  CAUSEWAY source.
- Merged files: 30 source, configuration, and install files. Compiled target
  output, Git metadata, and release-scan artifacts are excluded.
- Integration changes: `build.rs` accepts the source revision from
  `CAUSEWAY_GIT_COMMIT`, `CAUSEWAY_GIT_BRANCH`, and `CAUSEWAY_GIT_DIRTY`
  because the MEDJED tree is not a Git checkout; without those variables the
  original Git-based identity path is unchanged. `scripts/build-causeway.sh`
  supplies the revision above. `Cargo.lock` updates `serde_json` from 1.0.151
  to 1.0.157 (verify with `make osv`). Runtime source behavior is unmodified.
- Build: `make egress` builds `bin/causeway`; `bin/causeway --build-info`
  reports the source revision above.
- The source distribution excludes compiled artifacts, subscriptions, operator
  configuration, and local settings.
