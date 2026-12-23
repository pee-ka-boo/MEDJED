"""Check the public worktree without printing matched content or reading key files."""
import re
import subprocess
import sys
from pathlib import Path
from urllib.parse import urlsplit

ROOT = Path(__file__).resolve().parents[1]
SECRET = re.compile(r"(^|/)(?:\.env(?:\..*)?|.*\.env|auth\.json|credentials\.json|.*\.(?:pem|key|p12|pfx)|id_(?:rsa|ed25519|ecdsa).*|\.npmrc|\.netrc|\.git-credentials|\.ssh|\.gnupg|\.aws)(?:/|$)", re.I)
OUTPUT = re.compile(r"^(?:bin|var|kernel/var|egress/target|benchmark/(?:online/)?(?:run|results))/|(?:^|/)(?:node_modules|__pycache__)/|\.(?:db|sqlite3?|pyc)$")
KEY = re.compile(rb"(?m)^\s*-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY-----\s*$|gh[pousr]_[a-zA-Z0-9]{20,}|github_pat_[a-zA-Z0-9_]{40,}|(?<![a-zA-Z0-9_])sk-[a-zA-Z0-9_-]{20,}|AKIA[A-Z0-9]{16}")
HOME = re.compile(rb"/(?:home|Users)/[a-zA-Z0-9._-]+/")
REQUIRED = {
    "LICENSE", "NOTICE", "egress/LICENSE", "egress/NOTICE", "corpus/payloads/LICENSE",
    "README.md", "VERSION", "SECURITY.md", "docs/TRUST-BOUNDARY.md", "egress/Cargo.lock",
    "web/favicon.svg", "web/favicon-dark.svg", "web/medjed-mark.svg", "web/medjed-mark-white.svg",
    "web/og-image.png",
    "kernel/go.mod", "web/index.html", "web/styles.css", "scripts/osv/osv-scanner.json",
    "docs/METHODOLOGY.md", "docs/TOOLKIT-AUDIT.md", "docs/notes/audit-patterns.md",
}


def check(name):
    if SECRET.search(name) or OUTPUT.search(name):
        return "restricted filename"
    file = ROOT / name
    if file.is_symlink() or not file.is_file() or file.resolve() != file:
        return "missing or linked source"
    data = file.read_bytes()
    if name == "web/index.html":
        for match in re.findall(rb'(?:href|src|srcset)="([^"]+)"', data):
            url = urlsplit(match.decode())
            if not url.scheme and not url.netloc and not url.path and url.fragment:
                continue
            if url.scheme or url.netloc:
                if url.scheme == "https" and url.netloc == "pee-ka-boo.github.io" and url.path == "/MEDJED/":
                    continue
                if url.scheme != "https" or url.netloc != "github.com":
                    return "unexpected external URL"
                if url.path == "/pee-ka-boo/MEDJED":
                    continue
                prefix = "/pee-ka-boo/MEDJED/blob/main/"
                if not url.path.startswith(prefix):
                    return "unexpected repository link"
                target = ROOT / url.path[len(prefix):]
            else:
                target = ROOT / "web" / url.path
            if not target.resolve().is_relative_to(ROOT) or not target.is_file():
                return "broken website link"
    if KEY.search(data):
        return "possible secret"
    if b"private-" + b"archive" in data or b"TOOLKIT-" + b"PLAN" in data:
        return "internal reference"
    if not name.startswith("corpus/payloads/"):
        if name == "egress/src/dataplane.rs":
            data = data.replace(b"/home/" b"u/.local/share/causeway/bin/obfs-local", b"")
        if HOME.search(data):
            return "personal path"
    if name.startswith("web/") and file.suffix not in {".svg", ".png", ".css", ".html", ".txt"}:
        return "unreviewed website asset"
    return None


def main():
    raw = subprocess.check_output(["git", "ls-files", "-z", "--cached", "--others", "--exclude-standard"], cwd=ROOT)
    names = set(raw.decode().split("\0")) - {""}
    failures = 0
    for name in sorted(names | REQUIRED):
        reason = check(name) if name in names else "missing release file"
        if reason:
            failures += 1
            print(f"{reason} {name!r}", file=sys.stderr)
    if failures:
        return 1
    print(f"Public tree checks passed for {len(names)} files")
    return 0


if __name__ == "__main__":
    sys.exit(main())
