#!/usr/bin/env python3
"""exposure-selfcheck.py — the operational-artifact OPSEC self-check.

A READ-ONLY local scan of the operator's own host and workspace for the
exposures that de-anonymise an engagement before a target ever sees traffic.
It exists because one did: an open directory on a non-default port plus
leaked session records de-anonymised the operator of a live campaign. The
lesson is that operational discipline is a tool, not a memory — this is the
tool.

WHAT IT CHECKS (four surfaces, all read-only, one scanned root)

  listener      the listening TCP sockets, from `ss -tlnp`. A non-default
                port is reported; a wildcard or interface bind (0.0.0.0, ::,
                a specific address) raises the severity, because that is the
                shape reachable from the network — the incident's open
                directory. Loopback on a default port is ordinary and silent.
  artifact      sensitive local artifacts under the scanned root: agent
                session state directories (`.claude`, `.codex`, `.gemini`),
                `CLAUDE.md` context files, session/transcript-shaped files,
                and `.git` remotes that point at a public forge host.
  im-config     the EXISTENCE of known messaging/notification client config
                paths (Discord, Signal, Element, Slack, Telegram, WeeChat,
                libpurple, msmtp, ntfy, gotify, ...). These stores hold the
                account and message state that links identities across
                engagements.
  permissions   report/evidence-shaped directories (reports/, evidence/,
                obs/, intel/, findings/, campaign-*) whose mode bits are
                world-readable or world-traversable.

THE HARD RULES (asserted by the test suite, not merely promised)

* READ-ONLY. Nothing is written, moved or changed. No network request is
  made, and no network client module is imported (`urllib.parse` is URL
  parsing only). `ss` is a local netlink read.
* NO CREDENTIAL FILE IS READ. The `im-config` surface is a path/existence
  check ONLY — no client config is opened, and every finding says so. The
  one file whose CONTENT is parsed is `.git/config`, and only its remote
  URLs: the URL is parsed in memory for the host, and only the remote name
  and host are printed. A userinfo token embedded in a remote URL can
  therefore never reach the output (the suite plants one and asserts it).
* FAIL-CLOSED. A check that cannot run (no `ss`, an unreadable directory, a
  scan truncated at its caps) is reported as a finding, never as silence.
  "Could not determine" is not "clean".

OUTPUT AND EXIT CODES

Each finding is one line:
    [SEVERITY] [surface] subject — why; fix: <the remedy>
followed by one summary line with per-severity and per-surface counts.
Exit 0 when there are no findings, 1 when any finding exists (including a
check that could not run), 2 on a usage error.

USAGE

    python3 scripts/exposure-selfcheck.py [--root DIR]
                                                 [--ss-output FILE]

`--root DIR` is the scanned root (default: the user's home). `--ss-output
FILE` parses a captured `ss -tlnp` table instead of running `ss` — the seam
that makes the listener surface testable against a fixture tree, and the
fallback for a host without iproute2.
"""

from __future__ import annotations

import argparse
import os
import re
import subprocess
import sys
import urllib.parse
from dataclasses import dataclass
from pathlib import Path

# The four check surfaces plus `scan`, the scan's own honesty counter (an
# unreadable directory or a truncated walk). Fixed order so the summary is
# stable and diffable.
SURFACES: tuple[str, ...] = (
    "listener", "artifact", "im-config", "permissions", "scan")

SEVERITY_RANK: dict[str, int] = {"high": 0, "medium": 1, "low": 2}

# Ports that an exposed service is EXPECTED to use. The listener surface's
# question is not "is this port open" but "is this port open on a bind a
# remote host can reach, and is that ordinary". A non-default port is the
# accident-shaped signal (the incident's open directory on 8080); a default
# port on a public bind is reported too, at a lower severity, because the
# exposure is real even when the service is deliberate.
DEFAULT_PORTS: frozenset[int] = frozenset(
    {22, 25, 53, 80, 110, 143, 443, 465, 587, 631, 993, 995})

WILDCARD_HOSTS: frozenset[str] = frozenset({"0.0.0.0", "::", "*"})

SS_TIMEOUT_SECONDS = 10
_PROCESS_RE = re.compile(r'"([^"]+)",pid=(\d+)')


@dataclass(frozen=True)
class Finding:
    """One exposure. `subject` names what was found, never a secret value."""

    surface: str
    severity: str
    subject: str
    why: str
    fix: str


def render(finding: Finding) -> str:
    return (f"[{finding.severity.upper()}] [{finding.surface}] "
            f"{finding.subject} — {finding.why}; fix: {finding.fix}")


# ---------------------------------------------------------------------------
# Surface: listener — the listening TCP sockets, from `ss -tlnp`.
# ---------------------------------------------------------------------------

def parse_local(value: str) -> tuple[str, int] | None:
    """(host, port) from an `ss` local address, or None when unparseable.

    Handles `0.0.0.0:8080`, `127.0.0.1:631`, `[::]:22`, `[::1]:631` and the
    older `*:80` spelling.
    """
    if value.startswith("["):
        end = value.find("]")
        if end < 0:
            return None
        host, rest = value[1:end], value[end + 1:]
        if not rest.startswith(":"):
            return None
        port_text = rest[1:]
    else:
        if ":" not in value:
            return None
        host, port_text = value.rsplit(":", 1)
    try:
        return host, int(port_text)
    except ValueError:
        return None


def bind_kind(host: str) -> str:
    """`wildcard` (every interface), `loopback`, or `interface` (one)."""
    if host in WILDCARD_HOSTS:
        return "wildcard"
    if host.startswith("127.") or host == "::1":
        return "loopback"
    return "interface"


def listener_severity(kind: str, port: int) -> str | None:
    """The severity this listener earns, or None when it is ordinary.

    Loopback on a default port is the ordinary local plumbing every host
    has (sshd's local socket, the stub resolver); it is silent by design.
    """
    non_default = port not in DEFAULT_PORTS
    if kind == "loopback":
        return "low" if non_default else None
    return "high" if non_default else "medium"


def process_desc(field: str) -> str:
    """`name pid=N` for the socket's owners, or `process unknown`."""
    pairs = _PROCESS_RE.findall(field)
    if not pairs:
        return "process unknown"
    return ", ".join(f"{name} pid={pid}" for name, pid in pairs[:3])


def check_listeners(ss_text: str, findings: list[Finding]) -> None:
    """Append one finding per reported listener row in an `ss -tlnp` table."""
    for line in ss_text.splitlines():
        parts = line.split()
        if not parts or parts[0] != "LISTEN":
            continue
        parsed = parse_local(parts[3]) if len(parts) >= 4 else None
        if parsed is None:
            findings.append(Finding(
                "listener", "low", line.strip()[:120],
                "this LISTEN row could not be parsed, so its exposure is "
                "undetermined", "review it manually"))
            continue
        host, port = parsed
        kind = bind_kind(host)
        severity = listener_severity(kind, port)
        if severity is None:
            continue
        bind_desc = {
            "wildcard": "wildcard bind (all interfaces)",
            "interface": f"bind on a specific address ({host})",
            "loopback": "loopback bind",
        }[kind]
        if severity == "high":
            why = (f"non-default port {port} on a {bind_desc} — reachable "
                   f"from the network")
            fix = "bind it to loopback (127.0.0.1) or stop the service"
        elif severity == "medium":
            why = (f"default port {port} on a {bind_desc} — an exposed "
                   f"standard service")
            fix = "confirm this service must be reachable from the network"
        else:
            why = (f"non-default port {port} on a loopback bind — local "
                   f"only, but a non-standard service worth knowing")
            fix = "stop it if it is not needed; any local process can reach it"
        findings.append(Finding(
            "listener", severity, f"{parts[3]} ({process_desc(' '.join(parts[5:]))})",
            why, fix))


def capture_ss() -> tuple[str, str]:
    """(table, error) from `ss -tlnp`. Never raises: an error is a string."""
    try:
        proc = subprocess.run(["ss", "-tlnp"], capture_output=True,
                              text=True, timeout=SS_TIMEOUT_SECONDS)
    except (OSError, subprocess.TimeoutExpired) as exc:
        return "", f"{exc.__class__.__name__}: {exc}"
    if proc.returncode != 0:
        return "", f"ss exited {proc.returncode}: {proc.stderr.strip()[:200]}"
    return proc.stdout, ""


# ---------------------------------------------------------------------------
# Surface: artifact — sensitive local artifacts under the scanned root.
#
# The walk is bounded (depth and entry caps) because the default root is the
# user's home; a cap that is hit is REPORTED, not silently swallowed, and
# heavy well-known directories are pruned so the scan stays a few seconds.
# ---------------------------------------------------------------------------

# Directories whose local state carries agent session transcripts. `.claude`
# is the class the motivating incident leaked; its siblings are here because
# the same exposure exists for any agent client that keeps a local
# transcript store — extend deliberately, one client per entry.
AGENT_STATE_DIRS: frozenset[str] = frozenset({".claude", ".codex", ".gemini"})

# A session/transcript-shaped FILE: a session keyword plus a document
# extension. Kept narrow on purpose — the class it catches is chat records,
# and widening it to bare `.jsonl` would flag every tool's machine output.
SESSION_KEYWORDS: tuple[str, ...] = (
    "session", "transcript", "conversation", "chatlog")
SESSION_SUFFIXES: frozenset[str] = frozenset(
    {".json", ".jsonl", ".log", ".txt", ".md"})

# Public forge hosts: a remote pointing here means anything pushed is public.
PUBLIC_FORGE_HOSTS: frozenset[str] = frozenset(
    {"github.com", "gitlab.com", "bitbucket.org", "codeberg.org", "sr.ht"})

# Well-known heavy or machine-owned directories the walk does not descend
# into. The IM-config surface is a direct path check, so pruning cannot
# blind it.
PRUNE_DIR_NAMES: frozenset[str] = frozenset({
    ".cache", ".npm", ".cargo", ".rustup", ".gradle", ".m2", ".mozilla",
    ".venv", "venv", "node_modules", "__pycache__", "snap"})
PRUNE_RELATIVE: frozenset[str] = frozenset(
    {".local/share", ".local/state", ".local/lib"})

MAX_WALK_DEPTH = 8
MAX_WALK_ENTRIES = 200_000

_REMOTE_SECTION_RE = re.compile(r'^\[remote\s+"(?P<name>[^"]+)"\]')
_URL_LINE_RE = re.compile(r"^\s*url\s*=\s*(?P<url>.+)$")


def is_session_file(name: str) -> bool:
    low = name.lower()
    if Path(low).suffix not in SESSION_SUFFIXES:
        return False
    return any(keyword in low for keyword in SESSION_KEYWORDS)


def is_public_forge(host: str) -> bool:
    return any(host == forge or host.endswith("." + forge)
               for forge in PUBLIC_FORGE_HOSTS)


def url_host(url: str) -> str:
    """The hostname of a git remote URL, or "" when it cannot be parsed.

    This function is the sanitizer: the raw URL may embed a userinfo
    credential (`https://user:token@host/...`), so it is parsed here and
    NEVER handed onward — callers print only the returned host.
    """
    value = url.strip()
    if "://" in value:
        try:
            host = urllib.parse.urlsplit(value).hostname
        except ValueError:
            return ""
        return (host or "").lower()
    match = re.match(r"^[^@/\s]+@(?P<host>[^:/\s]+):", value)  # scp-like
    if match:
        return match.group("host").lower()
    return ""


def check_git_remote(git_dir: Path, findings: list[Finding]) -> None:
    """Report a `.git` config whose remotes point at a public forge host.

    The config is parsed in memory and only (remote name, host) pairs are
    emitted; a userinfo token in a URL is never printed. A `.git` FILE (a
    worktree or submodule anchor) carries no remote and is skipped.
    """
    config = git_dir / "config"
    if not config.is_file():
        return
    try:
        text = config.read_text(encoding="utf-8", errors="replace")
    except OSError as exc:
        findings.append(Finding(
            "scan", "low", str(config),
            f"git config could not be read ({exc.strerror}); its remotes "
            f"were not examined", "check the permissions on this file"))
        return
    remote: str | None = None
    seen: set[tuple[str, str]] = set()
    for line in text.splitlines():
        section = _REMOTE_SECTION_RE.match(line)
        if section:
            remote = section.group("name")
            continue
        if line.startswith("["):
            remote = None
            continue
        if remote is None:
            continue
        match = _URL_LINE_RE.match(line)
        if not match:
            continue
        host = url_host(match.group("url"))
        if not host or not is_public_forge(host) or (remote, host) in seen:
            continue
        seen.add((remote, host))
        findings.append(Finding(
            "artifact", "medium",
            f"{git_dir.parent} remote '{remote}' -> {host}",
            "a git remote points at a public host: anything pushed there "
            "is public",
            "confirm the repo's history and content are publishable, or "
            "point the remote at a private host"))


def walk_artifacts(root: Path, findings: list[Finding]) -> None:
    """One bounded read-only walk over `root` for the artifact surface.

    Never follows symlinks; never opens a file except `.git/config`, whose
    remote URLs are parsed for the host only.
    """
    stack: list[tuple[Path, int]] = [(root, 0)]
    seen = 0
    while stack:
        directory, depth = stack.pop()
        if depth >= MAX_WALK_DEPTH:
            continue
        try:
            with os.scandir(directory) as iterator:
                entries = sorted(iterator, key=lambda entry: entry.name)
        except OSError as exc:
            findings.append(Finding(
                "scan", "low", str(directory),
                f"directory could not be read ({exc.strerror}); its contents "
                f"were not examined", "check the permissions on this "
                "directory"))
            continue
        for entry in entries:
            seen += 1
            if seen > MAX_WALK_ENTRIES:
                findings.append(Finding(
                    "scan", "low", str(root),
                    f"scan truncated at {MAX_WALK_ENTRIES} entries; the "
                    f"findings below may be incomplete",
                    "re-run against a narrower --root"))
                return
            try:
                is_dir = entry.is_dir(follow_symlinks=False)
                is_file = entry.is_file(follow_symlinks=False)
            except OSError:
                continue
            name = entry.name
            if name == ".git":
                check_git_remote(Path(entry.path), findings)
                continue
            if is_dir and name in AGENT_STATE_DIRS:
                findings.append(Finding(
                    "artifact", "high", entry.path,
                    "agent session state: transcripts and prompts under this "
                    "directory can de-anonymise the operator",
                    "keep it off shared/engagement hosts, or clean it per "
                    "engagement"))
                continue
            if is_file:
                if name == "CLAUDE.md":
                    findings.append(Finding(
                        "artifact", "medium", entry.path,
                        "agent context file: may carry operator or engagement "
                        "context", "review it before sharing or committing "
                        "the tree"))
                elif is_session_file(name):
                    findings.append(Finding(
                        "artifact", "high", entry.path,
                        "session/transcript-shaped file: may carry chat "
                        "records that de-anonymise the operator",
                        "review and remove it, or keep it out of shared "
                        "trees"))
            if is_dir:
                rel = Path(entry.path).relative_to(root).as_posix()
                if rel in PRUNE_RELATIVE or name in PRUNE_DIR_NAMES:
                    continue
                if is_report_dir(name):
                    check_report_dir(Path(entry.path), findings)
                stack.append((Path(entry.path), depth + 1))


# ---------------------------------------------------------------------------
# Surface: im-config — messaging/notification client config EXISTENCE.
#
# HARD RULE: this surface is a path check ONLY. No client config is opened,
# parsed or searched — the exposure is that the store exists on this host at
# all, and reading it would put account identifiers and message state into
# the scan's own output, one channel this tool exists to keep clean. Every
# finding says so in its text, and the suite plants a fake secret inside one
# of these paths and asserts it never appears in the run's output.
# ---------------------------------------------------------------------------

IM_CONFIG_PATHS: tuple[tuple[str, str], ...] = (
    (".config/discord", "Discord desktop state (accounts, message cache)"),
    (".config/Signal", "Signal Desktop message store"),
    (".config/Element", "Matrix client state (sessions, message store)"),
    (".config/slack", "Slack desktop workspace state"),
    (".config/Telegram Desktop", "Telegram Desktop session and cache"),
    (".local/share/TelegramDesktop", "Telegram Desktop data store"),
    (".config/ferdium", "Ferdium multi-service messaging state"),
    (".weechat", "WeeChat config, incl. server credentials"),
    (".irssi", "Irssi IRC config"),
    (".purple", "libpurple/Pidgin account store"),
    (".msmtprc", "SMTP client credential file"),
    (".config/ntfy/client.yml", "ntfy CLI subscription config"),
    (".config/gotify/cli.json", "gotify CLI app token"),
)


def check_im_configs(root: Path, findings: list[Finding]) -> None:
    """Report the EXISTENCE of known messaging config paths. Stat only."""
    for rel, description in IM_CONFIG_PATHS:
        path = root / rel
        if not path.exists():
            continue
        findings.append(Finding(
            "im-config", "low", str(path),
            f"{description}; checked by path only — no file content was read",
            "keep messaging state off engagement hosts, or accept the "
            "linkage risk deliberately"))


# ---------------------------------------------------------------------------
# Surface: permissions — report/evidence-shaped directories whose mode bits
# let accounts other than the owner in. The name list is config-shaped and
# deliberately short: the surface exists for the trees that carry engagement
# evidence, and the mode bits, not the name, decide whether one is reported.
# ---------------------------------------------------------------------------

REPORT_DIR_NAMES: frozenset[str] = frozenset({
    "reports", "report", "evidence", "obs", "intel", "findings",
    "engagements"})
REPORT_DIR_PREFIXES: tuple[str, ...] = ("campaign-",)


def is_report_dir(name: str) -> bool:
    return name in REPORT_DIR_NAMES or name.startswith(REPORT_DIR_PREFIXES)


def check_report_dir(path: Path, findings: list[Finding]) -> None:
    """Report a report/evidence directory whose world bits are set."""
    try:
        mode = path.stat().st_mode & 0o777
    except OSError as exc:
        findings.append(Finding(
            "scan", "low", str(path),
            f"mode could not be read ({exc.strerror}); its exposure is "
            f"undetermined", "check the permissions on this directory"))
        return
    if mode & 0o004:
        findings.append(Finding(
            "permissions", "medium", f"{path} (mode {mode:04o})",
            "world-readable report/evidence directory: any local account "
            "can read the contents",
            "chmod 700 the directory, and review what it has already "
            "exposed"))
    elif mode & 0o001:
        findings.append(Finding(
            "permissions", "low", f"{path} (mode {mode:04o})",
            "world-traversable report/evidence directory: names can be "
            "listed and known paths opened",
            "chmod 700 the directory"))


def run(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(
        prog="exposure-selfcheck.py",
        description="Read-only local OPSEC self-check for the operator's "
                    "own host and workspace. No network request is made and "
                    "no credential file is read.")
    parser.add_argument(
        "--root", default=str(Path.home()),
        help="scanned root directory (default: the user's home)")
    parser.add_argument(
        "--ss-output", metavar="FILE", default=None,
        help="parse a captured `ss -tlnp` table from FILE instead of "
             "running ss (test/diagnostic seam)")
    args = parser.parse_args(argv)

    root = Path(args.root).expanduser().resolve()
    if not root.is_dir():
        parser.error(f"--root is not a directory: {root}")

    findings: list[Finding] = []

    # The listener table comes from the captured file when one is given,
    # else from `ss` itself; the walk and the path checks always run
    # against --root. Every surface appends to `findings`; an empty list is
    # a clean verdict only because each surface ran and found nothing.
    if args.ss_output is not None:
        capture = Path(args.ss_output)
        if not capture.is_file():
            parser.error(f"--ss-output is not a file: {capture}")
        try:
            ss_text = capture.read_text(encoding="utf-8", errors="replace")
        except OSError as exc:
            parser.error(f"--ss-output could not be read: {capture}: "
                         f"{exc.strerror}")
        check_listeners(ss_text, findings)
    else:
        ss_text, error = capture_ss()
        if error:
            findings.append(Finding(
                "listener", "medium", "ss -tlnp",
                f"could not run ({error}) — listener exposure is "
                f"undetermined", "install iproute2 (ss) or pass --ss-output"))
        else:
            check_listeners(ss_text, findings)

    walk_artifacts(root, findings)
    check_im_configs(root, findings)

    print("EXPOSURE SELF-CHECK — read-only local scan; makes no network "
          "request; reads no credential file and prints no credential value")
    print(f"root: {root}")
    for finding in sorted(findings, key=lambda f: (
            SEVERITY_RANK[f.severity], f.surface, f.subject)):
        print(render(finding))

    counts = {severity: sum(1 for f in findings if f.severity == severity)
              for severity in ("high", "medium", "low")}
    per_surface = {surface: sum(1 for f in findings if f.surface == surface)
                   for surface in SURFACES}
    print(f"EXPOSURE SELF-CHECK: {len(findings)} finding(s) — "
          f"{counts['high']} high / {counts['medium']} medium / "
          f"{counts['low']} low; surfaces: "
          + " ".join(f"{s}={per_surface[s]}" for s in SURFACES))
    return 1 if findings else 0


def main(argv: list[str] | None = None) -> int:
    """Entry point. A crash is a failed check, never a clean one."""
    try:
        return run(argv)
    except SystemExit:
        raise
    except Exception as exc:  # noqa: BLE001 - fail-closed by design
        print(f"EXPOSURE SELF-CHECK: FAILED — {exc.__class__.__name__}: "
              f"{exc}; a crashed check is not a clean check", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
