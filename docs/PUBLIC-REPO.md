# Public source boundary

The public tree contains the toolkit, source tests, reviewed data,
license notices and the static site in `web/`. The terminal application
and operator profiles have separate lifecycles. The public version is in
[VERSION](../VERSION). A version file alone does not establish a release.

## Review before publication

1. Review the candidate diff and its reachable history for personal paths,
   local configuration, credentials, binary outputs and assessment data.
   A later cleanup commit leaves older revisions readable.
2. Run `make hygiene` from a Git checkout with Git and Python 3.11 or
   later. It checks tracked and unignored files, required notices, common
   secret patterns, generated paths and web asset types. It skips personal
   path checks in the vendored example pages. It cannot establish the
   absence of secrets or review historical commits.
3. With Node 22.19 or later, run `make osv-test` for offline scanner tests
   and `make osv` for an online dependency review. The online check requires
   curl on first use and verifies the pinned scanner digest. It submits
   dependency metadata from `egress/Cargo.lock` and `kernel/go.mod` to OSV.
   Review new lockfiles before extending this list.
4. Review the [trust boundary](TRUST-BOUNDARY.md), licenses and public
   documentation against the candidate source. Verify tests and CI
   separately. Online ranges are outside these checks. Published access
   details or a lack of explicit prohibitions do not establish permission.
5. Review the exact website files independently of the repository. Keep
   Pages disabled until the repository, links and disclosure channel are
   ready.

The local OSV report is stored in
`$XDG_CACHE_HOME/medjed-public/security/osv.json` (default
`~/.cache/medjed-public/security/osv.json`). Exit 1 indicates findings.
Exit 2 indicates an incomplete scan. Both block approval. The Go module
uses the standard library only. Check the installed Go toolchain separately.

## Exclusions

Keep builds, caches, evidence, ledger files, proxy indexes, operator
credentials and personal configuration outside Git. Any host service
helper requires independent review and explicit authorization and does
not belong in unattended validation.
