# Reference instrument manifests

These typed manifests are kept for reference and are not loaded by default:
`medjed doctor`, `medjed instruments`, and the kernel resolve only top-level
`instruments/*.json`. They preserve reviewed invocation contracts for
specialized assessment surfaces (AD, remote access, generic web tools) without
expanding the default runtime catalog. Copy a manifest into `instruments/` or
into a mission-local instrument directory after reviewing the scope, side
effects, and rate limits for that engagement.

Retired manifests that implemented prohibited or high-noise defaults
(credential-attack and high-rate scanning tools) are preserved in Git history
rather than shipped as loadable manifests.
