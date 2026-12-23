# Security policy

## Reporting a vulnerability

Report vulnerabilities through GitHub Security Advisories: use this repository's private vulnerability reporting (Security → Report a vulnerability). Do not open a public issue for an unfixed vulnerability.

Include what you can: the medjed version (`medjed version`) or the tree state, the deployment shape (kernel host, sandbox, proxy, egress), reproduction steps, and the impact you believe it has. Redact credentials, private targets, and engagement evidence.

## Scope

In scope, for example:

- **Ledger or seal integrity** — a ledger, head anchor, seal, or proxy index that verifies over tampered or truncated data.
- **Proxy and dial** — request handling, CNAME chain, redirect, rebinding, WAL or index integrity defects.
- **Sandbox escape** — an action that leaves the bubblewrap sandbox, or runs unsandboxed without an explicit record.
- **Secret leakage** — a credential or secret in argv, logs, evidence, state, or the ledger.
- **Manifest injection** — a manifest that renders an undeclared placeholder, injects argv, or loads a tool outside the typed parameter boundary.
- **CAUSEWAY egress gateway** — defects in the merged CAUSEWAY source under `egress/`, its control client, or its build integration.

Out of scope:

- findings that require an already-compromised operator account;
- operator misconfiguration — an explicit `--unsafe-direct` run, external tool configuration, or a host outside the supported reference environment;
- vulnerabilities in third-party instruments — report those upstream (see [INSTRUMENTS.md](INSTRUMENTS.md)).

## Disclosure

There is no bounty and no response-time guarantee. Reports are triaged against the current tree as time allows. Please allow a fix or mitigation to land before public disclosure.

## Supported versions

The `main` branch and the latest tagged release receive fixes. Older tags are not supported. The kernel, engines, rules, instruments, and documentation are versioned together from `VERSION`.
