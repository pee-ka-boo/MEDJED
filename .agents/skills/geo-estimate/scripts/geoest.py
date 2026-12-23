#!/usr/bin/env python3
"""geoest.py — the wrapper for OPTIONAL local image-geolocation inference.

The geo-estimate skill's default is the manual workflow; this wrapper is the
A plan: one image, one local GeoCLIP estimate, printed as a LEAD for manual
verification and never as evidence. The engine stays stdlib-only — torch and
geoclip live in an external venv the operator creates, and nothing in
engine/ imports them: the pinned runner is executed as a subprocess with
that venv's own python.

INSTALLATION CONTRACT (checked BEFORE anything runs; nothing is ever
downloaded, and this file imports no network module)

  MEDJED_GEOEST_VENV      the optional venv's directory. No default: the
                          conventional location is
                          $MEDJED_TOOLS/.geoest-runtime/venv
  <venv>/../weights/      the pinned GeoCLIP weight files, verified by size
                          (and by sha256 when the operator records a
                          SHA256SUMS file):
                              image_encoder_mlp_weights.pth   3,938,907 B
                              location_encoder_weights.pth   37,806,041 B
                              logit_scale_weights.pth               759 B
                              coordinates_100K.csv            2,024,065 B
                          total 43,769,772 B; the copy step and the rest
                          of the setup live in
                          engine/skills/geo-estimate/SKILL.md
  scripts/geoest_runner.py
                          the pinned runner, executed with the venv's
                          python; it is the ONE file that imports
                          torch/geoclip and the engine never imports it

EXIT CODES

  0   a validated estimate was printed
  2   refused — a missing piece, an unreadable runner result, or a schema
      violation. Nothing was printed: there is no partial estimate and no
      best guess.

USAGE

  python3 scripts/geoest.py --check [--json]
  python3 scripts/geoest.py --image PATH [--json]
"""

from __future__ import annotations

import argparse
import hashlib
import json
import math
import os
import re
import subprocess
import sys
from collections.abc import Mapping
from dataclasses import dataclass
from pathlib import Path

VENV_ENV = "MEDJED_GEOEST_VENV"
CONVENTIONAL_VENV = "$MEDJED_TOOLS/.geoest-runtime/venv"
RUNNER_NAME = "geoest_runner.py"
WEIGHTS_DIR_NAME = "weights"
SUMS_NAME = "SHA256SUMS"
BOUNDARY_FIELD = "leads_not_evidence"
RUNNER_TIMEOUT_SECONDS = 600

# The pinned GeoCLIP weight files: byte counts verified against the geoclip
# 1.2.3 distribution (43,769,772 B total — see the skill for the copy step).
# A missing, truncated or swapped file is refused before any interpreter
# starts, so a run can never load half a model.
WEIGHT_FILES: dict[str, int] = {
    "image_encoder_mlp_weights.pth": 3_938_907,
    "location_encoder_weights.pth": 37_806_041,
    "logit_scale_weights.pth": 759,
    "coordinates_100K.csv": 2_024_065,
}
WEIGHTS_TOTAL = sum(WEIGHT_FILES.values())  # 43,769,772 B

INSTALL_REMEDY = (
    f"create the optional installation at the conventional location "
    f"({CONVENTIONAL_VENV}, with a {WEIGHTS_DIR_NAME} directory beside the "
    f"venv) and set {VENV_ENV} to its venv")
SCHEMA_REMEDY = (
    "use the pinned engine runner (scripts/geoest_runner.py); this "
    "wrapper prints only a validated estimate")

_SUMS_LINE = re.compile(r"([0-9a-fA-F]{64})\s+\*?(.+)")


def refuse(message: str, remedy: str = INSTALL_REMEDY) -> int:
    print(f"[geoest] refused: {message}", file=sys.stderr)
    print(f"[geoest] remedy: {remedy}", file=sys.stderr)
    return 2


def report(problems: list[str], remedy: str = INSTALL_REMEDY) -> int:
    """Print every problem, then the remedy; the caller exits 2."""
    for problem in problems:
        print(f"[geoest] refused: {problem}", file=sys.stderr)
    print(f"[geoest] remedy: {remedy}", file=sys.stderr)
    return 2


def sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for block in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(block)
    return digest.hexdigest()


def check_weights(weights: Path) -> tuple[list[str], str]:
    """(problems, digest-note) for the pinned weight files at `weights`."""
    problems: list[str] = []
    if not weights.is_dir():
        return [f"the {WEIGHTS_DIR_NAME} directory is missing: {weights}"], \
            "not recorded — size-only verification"
    for name, expected in WEIGHT_FILES.items():
        path = weights / name
        if not path.is_file():
            problems.append(f"weights file missing: {path}")
            continue
        size = path.stat().st_size
        if size != expected:
            problems.append(
                f"weights file is {size} B, expected {expected} B: {path}")
    sums = weights / SUMS_NAME
    if not sums.is_file():
        return problems, "not recorded — size-only verification"
    digest_problems: list[str] = []
    recorded: dict[str, str] = {}
    for number, line in enumerate(
            sums.read_text(encoding="utf-8", errors="replace").splitlines(), 1):
        if not line.strip():
            continue
        match = _SUMS_LINE.fullmatch(line.strip())
        if match is None:
            digest_problems.append(
                f"{SUMS_NAME} line {number} is not a digest line: "
                f"{line.strip()[:80]!r}")
            continue
        recorded[match.group(2).strip()] = match.group(1).lower()
    for name in WEIGHT_FILES:
        if name not in recorded:
            digest_problems.append(f"{SUMS_NAME} does not cover {name}")
    for name, expected_digest in recorded.items():
        path = weights / name
        if name not in WEIGHT_FILES or not path.is_file():
            continue
        if sha256_file(path) != expected_digest:
            digest_problems.append(f"weights file sha256 mismatch: {path}")
    problems.extend(digest_problems)
    note = ("sha256 verified (SHA256SUMS)" if not digest_problems
            else "recorded in SHA256SUMS — not verified (see problems)")
    return problems, note


@dataclass
class Installation:
    venv_raw: str
    venv: Path | None
    python: Path | None
    runner: Path
    weights: Path | None
    problems: list[str]
    digest_note: str


def inspect(env: Mapping[str, str]) -> Installation:
    """Resolve the optional installation and collect EVERY problem found.

    Collecting all problems — not stopping at the first — is deliberate: the
    operator sees the complete list in one refusal.
    """
    problems: list[str] = []
    digest_note = "not recorded — size-only verification"
    raw = env.get(VENV_ENV, "").strip()
    venv: Path | None = None
    python: Path | None = None
    weights: Path | None = None
    if not raw:
        problems.append(f"{VENV_ENV} is not set")
    else:
        venv = Path(raw).expanduser()
        if not venv.is_dir():
            problems.append(f"{VENV_ENV} does not name a directory: {venv}")
            venv = None
        else:
            python = venv / "bin" / "python"
            if not (python.is_file() and os.access(python, os.X_OK)):
                problems.append(f"no executable python in the venv: {python}")
                python = None
            weights = venv.parent / WEIGHTS_DIR_NAME
    runner = Path(__file__).resolve().parent / RUNNER_NAME
    if not runner.is_file():
        problems.append(f"the runner is missing: {runner}")
    if weights is not None:
        weight_problems, digest_note = check_weights(weights)
        problems.extend(weight_problems)
    return Installation(raw, venv, python, runner, weights, problems,
                        digest_note)


def validate(payload: object) -> list[str]:
    """Every schema problem in a runner payload; empty means printable."""
    if not isinstance(payload, dict):
        return [f"the runner output is not one JSON object: "
                f"{type(payload).__name__}"]
    problems: list[str] = []
    estimate = payload.get("estimate")
    if not isinstance(estimate, dict):
        problems.append("estimate is missing or not an object")
    else:
        for key, low, high in (("latitude", -90.0, 90.0),
                               ("longitude", -180.0, 180.0)):
            value = estimate.get(key)
            if (isinstance(value, bool)
                    or not isinstance(value, (int, float))
                    or not math.isfinite(value)
                    or not low <= value <= high):
                problems.append(
                    f"estimate.{key} is not a finite number in "
                    f"[{low:g}, {high:g}]: {value!r}")
    confidence = payload.get("confidence")
    if (isinstance(confidence, bool)
            or not isinstance(confidence, (int, float))
            or not math.isfinite(confidence)
            or not 0.0 <= confidence <= 1.0):
        problems.append(
            f"confidence is not a finite number in [0, 1]: {confidence!r}")
    if payload.get(BOUNDARY_FIELD) is not True:
        problems.append(
            f"the {BOUNDARY_FIELD} boundary field is missing or not true — "
            f"this wrapper never guesses")
    model = payload.get("model")
    if not isinstance(model, dict):
        problems.append("model is missing or not an object")
    else:
        for key in ("name", "version"):
            value = model.get(key)
            if not isinstance(value, str) or not value.strip():
                problems.append(f"model.{key} is missing or empty")
    return problems


def execute(image_arg: str, as_json: bool, env: Mapping[str, str]) -> int:
    """Preflight, run the pinned runner, validate its JSON, print it."""
    installation = inspect(env)
    if installation.problems:
        return report(installation.problems)
    if installation.python is None or installation.weights is None:
        return refuse("the optional installation is incomplete")
    image = Path(image_arg).expanduser()
    if not image.is_file():
        return refuse(f"--image is not a file: {image}")
    image = image.resolve()
    run_env = dict(env)
    # The offline contract: the HF libraries must resolve every artifact from
    # the local cache; a missing entry fails instead of dialing out.
    run_env["HF_HUB_OFFLINE"] = "1"
    run_env["TRANSFORMERS_OFFLINE"] = "1"
    run_env["PYTHONDONTWRITEBYTECODE"] = "1"
    command = [str(installation.python), str(installation.runner),
               "--image", str(image), "--weights",
               str(installation.weights)]
    try:
        proc = subprocess.run(command, capture_output=True, text=True,
                              timeout=RUNNER_TIMEOUT_SECONDS, env=run_env)
    except subprocess.TimeoutExpired:
        return refuse(f"the runner exceeded {RUNNER_TIMEOUT_SECONDS} s and "
                      f"was stopped; nothing was printed", SCHEMA_REMEDY)
    except OSError as exc:
        return refuse(f"the runner could not be started: {exc}",
                      SCHEMA_REMEDY)
    if proc.returncode != 0:
        tail = " / ".join(proc.stderr.strip().splitlines()[-3:])[:400] \
            or "no error text"
        return refuse(f"the runner exited {proc.returncode}: {tail}",
                      SCHEMA_REMEDY)
    try:
        payload = json.loads(proc.stdout)
    except json.JSONDecodeError as exc:
        return refuse(f"the runner did not print one JSON object: {exc}",
                      SCHEMA_REMEDY)
    problems = validate(payload)
    if problems:
        return report(problems, SCHEMA_REMEDY)
    if as_json:
        print(json.dumps(payload, indent=2, sort_keys=True))
    else:
        estimate = payload["estimate"]
        model = payload["model"]
        print("GEOEST ESTIMATE — a lead, not evidence; offline local "
              "inference")
        print(f"estimate:   {estimate['latitude']:.6f}, "
              f"{estimate['longitude']:.6f}  (latitude, longitude)")
        print(f"confidence: {payload['confidence']:.4f} — the model's own "
              f"ranking score, not a probability of correctness")
        print(f"boundary:   {BOUNDARY_FIELD}=true — verify with the manual "
              f"workflow; never evidence")
        print(f"model:      {model['name']} {model['version']}")
    return 0


def venv_summary(installation: Installation) -> str:
    if not installation.venv_raw:
        return f"— not configured ({VENV_ENV} is not set)"
    venv = Path(installation.venv_raw).expanduser()
    if installation.python is not None:
        return f"{venv} — present (python: {installation.python})"
    if venv.is_dir():
        return f"{venv} — present, but no executable {venv / 'bin' / 'python'}"
    return f"{venv} — not a directory"


def weights_summary(weights: Path | None) -> str:
    if weights is None:
        return f"— not resolvable (no usable {VENV_ENV})"
    if not weights.is_dir():
        return f"{weights} — directory missing"
    present = 0
    total = 0
    for name in WEIGHT_FILES:
        path = weights / name
        if path.is_file():
            present += 1
            total += path.stat().st_size
    return (f"{weights} — {present}/{len(WEIGHT_FILES)} files, {total} B of "
            f"{WEIGHTS_TOTAL} B")


def check(as_json: bool, env: Mapping[str, str]) -> int:
    """Report installation readiness without an image."""
    installation = inspect(env)
    ready = not installation.problems
    if as_json:
        print(json.dumps({
            "ready": ready,
            "venv": str(installation.venv) if installation.venv else None,
            "python": (str(installation.python)
                       if installation.python else None),
            "runner": str(installation.runner),
            "weights": (str(installation.weights)
                        if installation.weights else None),
            "problems": installation.problems,
        }, indent=2, sort_keys=True))
        return 0 if ready else 2
    print("GEOEST READINESS — optional local inference; no network at "
          "inference time")
    print(f"venv:    {venv_summary(installation)}")
    print(f"runner:  {installation.runner} — "
          f"{'present' if installation.runner.is_file() else 'missing'}")
    print(f"weights: {weights_summary(installation.weights)}")
    print(f"digests: {installation.digest_note}")
    if not ready:
        print("NOT READY — problems:")
        for problem in installation.problems:
            print(f"  - {problem}")
        print(f"remedy: {INSTALL_REMEDY}")
        return 2
    print(f"READY — run: python3 {Path(__file__).resolve()} --image PATH "
          f"[--json]")
    return 0


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(
        prog="geoest.py",
        description="One local image-geolocation estimate as an investigative "
                    "lead (never evidence); the image never leaves the "
                    "machine and no network module is imported.")
    parser.add_argument("--image", metavar="PATH",
                        help="one local image file to estimate")
    parser.add_argument("--json", action="store_true",
                        help="print the validated schema object as JSON")
    parser.add_argument("--check", action="store_true",
                        help="report installation readiness without an image")
    args = parser.parse_args(argv)
    if args.check:
        return check(args.json, os.environ)
    if not args.image:
        parser.error("--image is required (or use --check)")
    return execute(args.image, args.json, os.environ)


def entrypoint(argv: list[str] | None = None) -> int:
    """Entry point. A crash is a refusal, never an estimate."""
    try:
        return main(argv)
    except SystemExit:
        raise
    except Exception as exc:  # noqa: BLE001 - fail-closed by design
        print(f"[geoest] refused: the wrapper failed "
              f"({exc.__class__.__name__}: {exc}); a crash is not an estimate",
              file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(entrypoint())
