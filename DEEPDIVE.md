# Deep-dive engine — retired 2026-12-20

The deterministic deep-dive engine, its 36 templates, its eleven `dd-*`
transport manifests, the `medjed deepdive` CLI forwarding, and the benchmark
harness were retired from the active toolkit on 2026-12-20. The decision
followed a maintenance and usage review: recent assessments used kernel
typed actions, CAUSEWAY egress, and mission-local instruments instead of the
separate phase machine, and the engine's state schema did not match the recon
state contract.

Historical records remain readable: ledger records, claims, evidence, and
released notes are unchanged. The retired source remains available in Git
history at the commit before the retirement. The active toolkit now contains
the kernel, recon and intel engines, reviewed rules, active instruments, the
non-loaded `instruments/reference/` catalog, CAUSEWAY egress, and the OSV
dependency scanner.

See [docs/TOOLKIT-AUDIT.md](docs/TOOLKIT-AUDIT.md) and
[CHANGELOG.md](CHANGELOG.md) for the inventory and retirement record.
