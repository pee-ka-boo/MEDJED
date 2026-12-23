"""Read-only CyberSploit comparison adapter.

CyberSploit (https://dangwenjing.github.io/Cybersploit/) publishes a
multi-source PoC dataset structured by eight key aspects.  Its L0 surface is
public metadata search; full records are released only through L1-L3 request
levels.  This module never touches the network.  It compares a local
CyberSploit-aligned inventory export (``vulns.jsonl``) or an explicitly
downloaded L0 index cache against a target query and returns ranked
candidates with provenance and an explicit metadata-only marker.

Version matching is candidate generation, not evidence of exploitability.
Validation and exploitation remain with separate owners.
"""

from __future__ import annotations

import json
import re
from pathlib import Path

CITATION = (
    "CyberSploit: Multi-Source Vulnerability PoC Dataset "
    "(Dang et al., TIFS'26; dataset v2026.11; "
    "https://dangwenjing.github.io/Cybersploit/)"
)
_CVE_RE = re.compile(r"CVE-\d{4}-\d{4,}", re.IGNORECASE)


def _rot13(value: str) -> str:
    out = []
    for ch in str(value):
        code = ord(ch)
        if 65 <= code <= 90:
            out.append(chr((code - 65 + 13) % 26 + 65))
        elif 97 <= code <= 122:
            out.append(chr((code - 97 + 13) % 26 + 97))
        else:
            out.append(ch)
    return "".join(out)


def _strings(value) -> list[str]:
    if value is None:
        return []
    if isinstance(value, str):
        return [value]
    if isinstance(value, (list, tuple, set)):
        return [str(item) for item in value if item is not None]
    if isinstance(value, dict):
        return [str(item) for item in value.values() if item is not None]
    return [str(value)]


def _extract_cves(row: dict) -> list[str]:
    aliases = row.get("aliases") if isinstance(row.get("aliases"), dict) else {}
    found: list[str] = []
    for value in _strings(aliases.get("cve")) + _strings(aliases.get("cnvd")):
        for match in _CVE_RE.findall(str(value)):
            found.append(match.upper())
    for key in ("title", "title_original", "notes"):
        for match in _CVE_RE.findall(str(row.get(key) or "")):
            found.append(match.upper())
    return _dedupe(found)


def _dedupe(values: list[str]) -> list[str]:
    seen: list[str] = []
    for value in values:
        if value not in seen:
            seen.append(value)
    return seen


def normalize_aligned(row: dict) -> dict:
    """Normalize one CyberSploit-aligned JSONL record."""
    component = row.get("component") if isinstance(row.get("component"), dict) else {}
    aspects = row.get("aspects") if isinstance(row.get("aspects"), dict) else {}
    evidence = row.get("evidence") if isinstance(row.get("evidence"), dict) else {}
    corroboration = row.get("corroboration") if isinstance(row.get("corroboration"), dict) else {}
    provenance = row.get("provenance") if isinstance(row.get("provenance"), dict) else {}
    scoring = row.get("scoring") if isinstance(row.get("scoring"), dict) else {}
    populated_aspects = {
        key: value for key, value in aspects.items() if value not in (None, "", [], {})
    }
    return {
        "origin": "cybersploit-aligned",
        "record_id": str(row.get("record_id") or row.get("finding_id") or ""),
        "record_type": row.get("record_type") or row.get("record_class") or "vulnerability",
        "title": str(row.get("title") or row.get("title_original") or ""),
        "status": str(row.get("status") or "unknown"),
        "cves": _extract_cves(row),
        "component": {
            "vendor": component.get("vendor"),
            "product": component.get("product"),
            "version": component.get("version"),
            "confidence": component.get("confidence"),
        },
        "platform": row.get("platform"),
        "vulnerability_type": row.get("vulnerability_type"),
        "aspects": populated_aspects,
        "aspect_count": len(populated_aspects),
        "evidence_tier": str(evidence.get("tier") or "unknown"),
        "evidence_paths": _strings(evidence.get("paths")),
        "corroboration": {
            "independent_sources": corroboration.get("independent_sources"),
            "status": corroboration.get("status"),
        },
        "provenance": {
            "author": provenance.get("author"),
            "source_systems": _strings(provenance.get("source_systems")),
            "references": provenance.get("references") if isinstance(provenance.get("references"), list) else [],
        },
        "scoring": {
            "severity": scoring.get("severity"),
            "cvss_v3_1": scoring.get("cvss_v3_1"),
            "epss": scoring.get("epss"),
            "kev": scoring.get("kev"),
        },
        "metadata_only": False,
        "notes": str(row.get("notes") or ""),
    }


def _parse_json_after(text: str, marker: str) -> dict | None:
    index = text.find(marker)
    if index < 0:
        return None
    start = text.find("{", index)
    if start < 0:
        return None
    depth = 0
    in_string = False
    escaped = False
    for pos in range(start, len(text)):
        ch = text[pos]
        if in_string:
            if escaped:
                escaped = False
            elif ch == "\\":
                escaped = True
            elif ch == '"':
                in_string = False
            continue
        if ch == '"':
            in_string = True
        elif ch == "{":
            depth += 1
        elif ch == "}":
            depth -= 1
            if depth == 0:
                try:
                    return json.loads(text[start : pos + 1])
                except json.JSONDecodeError:
                    return None
    return None


def _load_l0_meta(root: Path) -> dict:
    for candidate in (root / "data" / "meta.js", root / "meta.js"):
        if candidate.is_file():
            parsed = _parse_json_after(candidate.read_text(encoding="utf-8", errors="replace"), "CS_META")
            if parsed:
                return parsed
    return {}


def _l0_dirs(root: Path) -> list[Path]:
    if (root / "data").is_dir():
        data = root / "data"
        chunks = sorted(data.glob("idx_*.js"))
        if chunks:
            return chunks
    return sorted(root.glob("idx_*.js"))


def iter_l0_records(root: Path):
    """Yield normalized metadata records from a CyberSploit L0 index cache."""
    meta = _load_l0_meta(root)
    platforms = _strings(meta.get("platforms"))
    vtypes = _strings(meta.get("vtypes"))
    langs = _strings(meta.get("langs"))
    aspects_enabled = bool(meta.get("aspects"))
    for chunk in _l0_dirs(root):
        text = chunk.read_text(encoding="utf-8", errors="replace")
        data = _parse_json_after(text, "CS_IDX")
        if not data:
            continue
        products = [_rot13(str(value)) for value in data.get("products", [])]
        authors = [_rot13(str(value)) for value in data.get("authors", [])]
        for row in data.get("rows", []):
            if not isinstance(row, list) or len(row) < 10:
                continue
            def pick(array, index):
                if isinstance(index, int) and 0 <= index < len(array):
                    return array[index]
                return None
            product = pick(products, row[4])
            author = pick(authors, row[8])
            platform = pick(platforms, row[6])
            vtype = pick(vtypes, row[7])
            lang = pick(langs, row[9])
            features = row[10] if len(row) > 10 else 0
            flags = row[11] if len(row) > 11 else 0
            aspect_mask = row[12] if len(row) > 12 else 0
            title = _rot13(str(row[1] or ""))
            cve = str(row[2] or "").strip()
            if not _CVE_RE.fullmatch(cve):
                cve = ""
            yield {
                "origin": "cybersploit-l0",
                "record_id": f"cs-{row[0]}",
                "record_type": "poc-report",
                "title": title,
                "status": "metadata-only",
                "cves": [cve.upper()] if cve else [],
                "component": {
                    "vendor": None,
                    "product": product,
                    "version": str(row[5]) if row[5] not in (None, "", -1) else None,
                    "confidence": "metadata",
                },
                "platform": platform,
                "vulnerability_type": vtype,
                "language": lang,
                "features": features,
                "kev": bool(isinstance(flags, int) and (flags >> 1) & 1),
                "independent_sources": (flags >> 2 & 7) if isinstance(flags, int) else None,
                "aspect_mask": aspect_mask if aspects_enabled else None,
                "aspects": {},
                "aspect_count": bin(aspect_mask).count("1") if isinstance(aspect_mask, int) else 0,
                "evidence_tier": "L0",
                "evidence_paths": [],
                "corroboration": {
                    "independent_sources": (flags >> 2 & 7) if isinstance(flags, int) else None,
                    "status": "metadata",
                },
                "provenance": {"author": author, "source_systems": ["CyberSploit"]},
                "scoring": {},
                "metadata_only": True,
                "notes": "CyberSploit L0 public metadata only; full PoC requires L1-L3 request.",
            }


def _iter_aligned(path: Path):
    if path.is_dir():
        candidate = path / "vulns.jsonl"
        if not candidate.is_file():
            raise ValueError(f"no vulns.jsonl or CyberSploit L0 index under {path}")
        path = candidate
    with path.open(encoding="utf-8") as handle:
        for line in handle:
            line = line.strip()
            if not line:
                continue
            try:
                row = json.loads(line)
            except json.JSONDecodeError:
                continue
            if isinstance(row, dict) and (row.get("record_type") == "vulnerability" or row.get("record_id")):
                yield normalize_aligned(row)


def iter_records(input_path: str | Path):
    root = Path(input_path).expanduser().resolve()
    if not root.exists():
        raise ValueError(f"CyberSploit input not found: {root}")
    if root.is_dir() and (root / "vulns.jsonl").is_file():
        yield from _iter_aligned(root)
        return
    if root.is_dir() and _l0_dirs(root):
        yield from iter_l0_records(root)
        return
    if root.is_file():
        if root.name.lower().endswith(".jsonl"):
            yield from _iter_aligned(root)
            return
        if root.name.lower().endswith(".js"):
            yield from iter_l0_records(root.parent)
            return
    raise ValueError(f"unsupported CyberSploit input: {root} (need vulns.jsonl or an L0 index cache)")


def compare(
    input_path: str | Path,
    *,
    query: str = "",
    cve: str = "",
    product: str = "",
    version: str = "",
    limit: int = 50,
) -> dict:
    """Compare local CyberSploit records against a bounded query."""
    query = str(query or "").strip()
    cve = str(cve or "").strip().upper()
    product = str(product or "").strip()
    version = str(version or "").strip()
    limit = max(1, min(500, int(limit or 50)))
    terms = [term for term in re.split(r"\s+", query.casefold()) if term]
    rows: list[tuple[float, dict]] = []
    total = 0
    metadata_only = False
    for record in iter_records(input_path):
        total += 1
        if record.get("metadata_only"):
            metadata_only = True
        comp = record.get("component") or {}
        hay_parts = [
            record.get("title", ""), comp.get("vendor") or "", comp.get("product") or "",
            comp.get("version") or "", record.get("platform") or "",
            record.get("vulnerability_type") or "", record.get("record_id", ""),
            " ".join(record.get("cves", [])),
        ]
        hay = " ".join(str(part) for part in hay_parts).casefold()
        cves = record.get("cves", [])
        if cve and cve not in cves and cve.casefold() not in hay:
            continue
        product_match = bool(product) and product.casefold() in " ".join(
            str(part) for part in (comp.get("vendor"), comp.get("product"), record.get("title"))
        ).casefold()
        version_value = str(comp.get("version") or "")
        version_match = bool(version) and version.casefold() in version_value.casefold()
        if product and not product_match and product.casefold() not in hay:
            continue
        if version and not version_match and version.casefold() not in hay:
            continue
        if terms and any(term not in hay for term in terms):
            continue
        score = 0.30
        reasons: list[str] = []
        if cve and cve in cves:
            score += 0.25
            reasons.append("cve-exact")
        if product_match:
            score += 0.20
            reasons.append("product-match")
        if version_match:
            score += 0.20
            reasons.append("version-match")
        if terms:
            score += 0.05
            reasons.append("query-term-match")
        score += min(0.10, 0.025 * int(record.get("aspect_count") or 0))
        if int((record.get("corroboration") or {}).get("independent_sources") or 0) >= 2:
            score += 0.05
            reasons.append("multi-source")
        if record.get("evidence_tier") in ("L1", "L2", "L3"):
            score += 0.05
            reasons.append("local-evidence")
        score = round(min(0.95, score), 2)
        row = dict(record)
        row["match_score"] = score
        row["match_label"] = "strong-candidate" if score >= 0.7 else "candidate" if score >= 0.5 else "weak"
        row["match_reasons"] = reasons
        rows.append((score, row))
    rows.sort(key=lambda item: (-item[0], item[1].get("record_id", "")))
    selected = [row for _, row in rows[:limit]]
    return {
        "query": {"query": query, "cve": cve, "product": product, "version": version},
        "input": str(Path(input_path).expanduser().resolve()),
        "source_kind": "metadata-only" if metadata_only else "cybersploit-aligned",
        "total_scanned": total,
        "matched": len(rows),
        "results": selected,
        "attribution": CITATION,
        "notes": [
            "Candidate generation only; version/aspect matches are not exploitability evidence.",
            "CyberSploit L0 metadata is public; full PoC records require an L1-L3 request and citation.",
        ],
    }
