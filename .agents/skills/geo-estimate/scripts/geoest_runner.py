#!/usr/bin/env python3
"""geoest_runner.py — one GeoCLIP estimate from one image, fully offline.

This file is executed ONLY by the optional venv's python (named by
MEDJED_GEOEST_VENV; setup in engine/skills/geo-estimate/SKILL.md) and is the
ONE file in engine/ that imports torch and geoclip. Nothing in engine/
imports it: the wrapper scripts/geoest.py runs it as a subprocess,
forces the offline environment (HF_HUB_OFFLINE / TRANSFORMERS_OFFLINE, so a
missing cache entry fails instead of dialing out), and validates the JSON it
prints — including the leads_not_evidence boundary field — before printing
anything.

Every tensor is loaded from the local weights directory (three pinned .pth
files plus the 100K-coordinate GPS gallery); nothing is downloaded here, and
the model is constructed with from_pretrained=False so the package's own
copy is never the source of truth. One JSON object goes to stdout:

    {"estimate": {"latitude": ..., "longitude": ...},
     "confidence": <top-1 score in [0, 1]>,
     "leads_not_evidence": true,
     "model": {"name": "GeoCLIP", "version": "<distribution version>"}}

The score is the model's own ranking value over the gallery — NOT a
probability that the location is correct. Errors go to stderr with a
non-zero exit; the wrapper turns that into a refusal, never a guess.
"""

from __future__ import annotations

import argparse
import importlib.metadata
import json
import sys
from pathlib import Path


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(
        prog="geoest_runner.py",
        description="one local GeoCLIP estimate; run only with the optional "
                    "venv's python")
    parser.add_argument("--image", required=True,
                        help="one local image file")
    parser.add_argument("--weights", required=True,
                        help="the pinned GeoCLIP weights directory")
    args = parser.parse_args(argv)

    try:
        import torch
        from geoclip import GeoCLIP
        from geoclip.model.misc import load_gps_data
    except ImportError as exc:
        print(f"[geoest-runner] torch/geoclip are not importable ({exc}); "
              f"run this file only with the optional venv's python",
              file=sys.stderr)
        return 2

    weights = Path(args.weights)
    # Architecture only: the CLIP backbone resolves from the local cache
    # (the wrapper's offline flags make a missing entry fail, not dial out).
    model = GeoCLIP(from_pretrained=False)
    model.image_encoder.mlp.load_state_dict(
        torch.load(weights / "image_encoder_mlp_weights.pth",
                   map_location="cpu", weights_only=True))
    model.location_encoder.load_state_dict(
        torch.load(weights / "location_encoder_weights.pth",
                   map_location="cpu", weights_only=True))
    model.logit_scale = torch.nn.Parameter(
        torch.load(weights / "logit_scale_weights.pth",
                   map_location="cpu", weights_only=True))
    model.gps_gallery = load_gps_data(
        weights / "coordinates_100K.csv").to(model.logit_scale.device)
    model.eval()

    top_gps, top_prob = model.predict(args.image, top_k=1)
    try:
        version = importlib.metadata.version("geoclip")
    except importlib.metadata.PackageNotFoundError:
        version = "unversioned"
    print(json.dumps({
        "estimate": {
            "latitude": float(top_gps[0][0]),
            "longitude": float(top_gps[0][1]),
        },
        "confidence": float(top_prob[0]),
        "leads_not_evidence": True,
        "model": {"name": "GeoCLIP", "version": version},
    }, sort_keys=True))
    return 0


if __name__ == "__main__":
    sys.exit(main())
