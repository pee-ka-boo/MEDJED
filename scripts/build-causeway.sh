#!/usr/bin/env bash
# Build CAUSEWAY from the merged source in egress/.
#
# CAUSEWAY's build.rs stamps the binary with its source revision. Because the
# merged tree is not a Git checkout, its build.rs integration accepts
# CAUSEWAY_GIT_COMMIT/CAUSEWAY_GIT_BRANCH/CAUSEWAY_GIT_DIRTY from the
# environment instead of asking Git. The values below name the source revision
# recorded in egress/CAUSEWAY.md, so --build-info still identifies the source
# the binary was built from.
set -euo pipefail

script_dir=$(dirname "${BASH_SOURCE[0]}")
root=$(realpath "$script_dir/..")
out="${1:-$root/bin/causeway}"

if [ ! -f "$root/egress/Cargo.toml" ]; then
  echo "build-causeway: $root/egress/Cargo.toml is missing" >&2
  exit 1
fi

build() {
  env CAUSEWAY_GIT_COMMIT=fde6203dabb74437a9cb2ef5f1141e515b53f90c \
      CAUSEWAY_GIT_BRANCH=main \
      CAUSEWAY_GIT_DIRTY=false \
      cargo build --release --locked "$@" --manifest-path "$root/egress/Cargo.toml"
}

# Prefer the locked offline build. A fresh host whose Cargo cache predates the
# lockfile fails resolution, so fetch once and retry online instead of making
# the operator decode a cargo error.
if ! build --offline; then
  echo "build-causeway: offline build failed; fetching locked crates and retrying online" >&2
  cargo fetch --locked --manifest-path "$root/egress/Cargo.toml"
  build
fi

mkdir -p "$(dirname "$out")"
install -m 0755 "$root/egress/target/release/causeway" "$out"
echo "build-causeway: $out"
