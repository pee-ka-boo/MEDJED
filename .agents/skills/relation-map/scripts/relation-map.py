#!/usr/bin/env python3
"""relation-map.py — the evidence-backed relationship map for casework.

Casework starts with a relationship map: who appears with whom, and which
relationships are asserted with a source behind them. This CLI builds that
map from collected observations instead of from memory. It reads a tracked
entity list (persons, organizations, accounts, wallets — any string), one or
more observation files (the `name-search` output schema, or any JSON list of
rows carrying title/snippet), and optionally an investigator-declared
relations file; it then derives co-mention edges from the observations,
merges the declared edges, and renders the map as a machine-readable
relations.json plus Mermaid and Graphviz renderings and a README evidence
table — every edge carrying the observation refs or declared citations that
support it.

THE DISCIPLINE (what the artifact refuses to pretend)

* A co-mention edge is NOT a relationship. Two names in one article is a
  lead: they share a page, not a proven tie. The edge type says `co_mention`
  and the README says what it means.
* A declared edge without evidence is `unasserted` and is listed loudly in
  the warnings, never silently dropped and never rendered as asserted.
* Unknown is not absence: an entity with zero mentions is reported with its
  zero, not omitted.
* Deterministic output: the same inputs render byte-identical output with
  the generation time pinned by SOURCE_DATE_EPOCH (the reproducible-builds
  convention; unset = the wall clock). Every input's sha256 is recorded, and
  `verify` re-derives the map from the recorded inputs and reports whether
  the result still matches.

INPUTS

  --entities      JSON `{"entities": [{"name": ..., "type": ...,
                  "aliases": [...]}]}`, a bare JSON list, or a plain text
                  file with one name per line ("#" comments allowed).
  --observations  repeatable; name-search observations.json, or any JSON
                  list / {"observations": [...]} of rows with title/snippet.
  --relations     optional; JSON `{"relations": [{"source": ..., "target":
                  ..., "type": ..., "basis": ..., "evidence": [{"ref": ...,
                  "url": ...}]}]}`. Source/target resolve against entity
                  names and aliases; a name that resolves to nothing is
                  added as type `unlisted` with a warning.
  --out           a directory that does not exist yet; outside the shipped
                  MEDJED tree (the checkout's gitignored tasks/ workspace
                  is the one in-tree exception). Recommended: the campaign
                  repo's evidence lane,
                  e.g. <campaign>/evidence/relation-map/<date>.

OUTPUTS in --out: relations.json (schema medjed-relation-map/1), relations
.mmd, relations.dot, README.md, SHA256SUMS. Refusals exit 2; a verify
mismatch exits 1.

Run:  python3 scripts/relation-map.py build \
          --entities entities.json --observations obs.json --out map-dir
      python3 scripts/relation-map.py verify --dir map-dir
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import re
import sys
from datetime import datetime, timezone
from pathlib import Path

MAX_EVIDENCE_REFS = 20
SCHEMA = "medjed-relation-map/1"
BOUNDARY = ("co_mention edges are shared-page leads, not relationships; "
            "declared edges are investigator assertions and unasserted "
            "declared edges carry no source; a name match is not an "
            "identity assertion; unknown is not absence")


class Refused(ValueError):
    """An input or output location does not satisfy the contract."""


# -- pure helpers ----------------------------------------------------------

def digest_file(path: Path) -> str:
    return hashlib.sha256(path.read_bytes()).hexdigest()


def generation_time() -> str:
    epoch = os.environ.get("SOURCE_DATE_EPOCH")
    if epoch is None:
        return datetime.now(timezone.utc).isoformat(timespec="seconds")
    try:
        stamp = int(epoch)
    except ValueError:
        raise Refused("SOURCE_DATE_EPOCH must be an integer epoch") from None
    return datetime.fromtimestamp(stamp, tz=timezone.utc).isoformat(
        timespec="seconds")


def _needle_regex(needle: str):
    """ASCII names match on word boundaries; CJK names match as substrings."""
    if any(ord(ch) > 0x2E80 for ch in needle):
        return None
    return re.compile(r"(?<![A-Za-z0-9])" + re.escape(needle)
                      + r"(?![A-Za-z0-9])", re.IGNORECASE)


def match_entity_ids(text: str, entities) -> list[str]:
    hits = []
    for entity in entities:
        for needle in [entity["name"], *entity["aliases"]]:
            pattern = _needle_regex(needle)
            if pattern is None:
                if needle in text:
                    hits.append(entity["id"])
                    break
            elif pattern.search(text):
                hits.append(entity["id"])
                break
    return hits


# -- loading ---------------------------------------------------------------

def load_entities(path_str: str):
    path = Path(path_str).expanduser()
    if not path.is_file():
        raise Refused(f"entities file not found: {path_str}")
    text = path.read_text(encoding="utf-8")
    rows = None
    try:
        data = json.loads(text)
    except ValueError:
        data = None
    if isinstance(data, dict):
        rows = data.get("entities")
    elif isinstance(data, list):
        rows = data
    if rows is None:
        rows = [{"name": line.strip()} for line in text.splitlines()
                if line.strip() and not line.strip().startswith("#")]
    if not isinstance(rows, list) or not rows:
        raise Refused("the entity list is empty")
    entities = []
    for row in rows:
        if isinstance(row, str):
            row = {"name": row}
        if not isinstance(row, dict):
            raise Refused("each entity must be a name or an object")
        name = str(row.get("name") or "").strip()
        if not name:
            raise Refused("every entity needs a non-empty name")
        raw_aliases = row.get("aliases") or []
        if isinstance(raw_aliases, str):
            # A string iterates character by character: "Marc" would become
            # the aliases M/a/r/c and match standalone letters (found in the
            # 2026-10-17 attack round).
            raise Refused("entity aliases must be a list of strings, not a "
                          "single string (a string would be read character "
                          "by character)")
        aliases = [str(item).strip() for item in raw_aliases
                   if str(item).strip()]
        etype = str(row.get("type") or "unknown").strip() or "unknown"
        entities.append({"name": name, "type": etype, "aliases": aliases})
    seen = {}
    for entity in entities:
        for needle in [entity["name"], *entity["aliases"]]:
            key = needle.casefold()
            if key in seen:
                raise Refused(f"ambiguous name or alias, listed twice: "
                              f"{needle}")
            seen[key] = entity
    order = sorted(range(len(entities)),
                   key=lambda i: (entities[i]["name"].casefold(),
                                  entities[i]["name"]))
    for position, index in enumerate(order, start=1):
        entities[index]["id"] = f"e{position:03d}"
    return entities


def load_observations(path_str: str):
    path = Path(path_str).expanduser()
    if not path.is_file():
        raise Refused(f"observations file not found: {path_str}")
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
    except ValueError:
        raise Refused(f"observations file is not JSON: {path_str}") from None
    if isinstance(data, dict):
        rows = data.get("observations")
    elif isinstance(data, list):
        rows = data
    else:
        rows = None
    if not isinstance(rows, list):
        raise Refused("observations must be a list or an object with an "
                      "observations list")
    label = path_str
    rows_out = []
    for index, row in enumerate(rows):
        if not isinstance(row, dict):
            continue
        title = str(row.get("title") or "")
        snippet = str(row.get("snippet") or "")
        if not title and not snippet:
            continue
        rows_out.append({"file": label, "row": index, "title": title,
                         "snippet": snippet, "url": row.get("url"),
                         "engine": row.get("engine"),
                         "fetched_at": row.get("fetched_at")})
    return rows_out


def load_relations(path_str: str | None):
    if not path_str:
        return []
    path = Path(path_str).expanduser()
    if not path.is_file():
        raise Refused(f"relations file not found: {path_str}")
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
    except ValueError:
        raise Refused("relations file is not JSON") from None
    rows = data.get("relations") if isinstance(data, dict) else data
    if not isinstance(rows, list):
        raise Refused("relations must be a list or an object with a "
                      "relations list")
    out = []
    for row in rows:
        if not isinstance(row, dict):
            raise Refused("each relation must be an object")
        source = str(row.get("source") or "").strip()
        target = str(row.get("target") or "").strip()
        rtype = str(row.get("type") or "").strip()
        if not source or not target or not rtype:
            raise Refused("each relation needs source, target and type")
        if rtype == "co_mention":
            # co_mention is DERIVED from the observations; a declared
            # relation wearing that type crashes the renderers (no weight)
            # after the out dir was created (found in the 2026-10-17 attack
            # round), and would present a lead as an assertion.
            raise Refused('"co_mention" is a derived edge type (it comes '
                          "from the observations); a declared relation needs "
                          "its own assertion type (e.g. co_founder, family, "
                          "transfer)")
        raw_evidence = row.get("evidence") or []
        if isinstance(raw_evidence, str):
            raise Refused("relation evidence must be a list of refs, not a "
                          "single string (a string would be read character "
                          "by character)")
        evidence = []
        for item in raw_evidence:
            if isinstance(item, str):
                item = {"ref": item}
            if not isinstance(item, dict) or not str(item.get("ref")
                                                      or "").strip():
                raise Refused("relation evidence entries need a non-empty "
                              "ref")
            evidence.append({"ref": str(item["ref"]).strip(),
                             "url": item.get("url")})
        out.append({"source": source, "target": target, "type": rtype,
                    "basis": str(row.get("basis") or "").strip() or None,
                    "evidence": evidence})
    return out


# -- derivation ------------------------------------------------------------

def derive(entities, observations, relations, generated_at: str):
    mentions = {entity["id"]: {"count": 0, "engines": {}, "first": None,
                               "last": None} for entity in entities}
    pair_evidence: dict[tuple, list] = {}
    matched_rows = 0
    for obs in observations:
        text = f'{obs["title"]} {obs["snippet"]}'.strip()
        hits = match_entity_ids(text, entities)
        if hits:
            matched_rows += 1
        for entity_id in hits:
            row = mentions[entity_id]
            row["count"] += 1
            engine = obs.get("engine")
            if engine:
                row["engines"][engine] = row["engines"].get(engine, 0) + 1
            stamp = obs.get("fetched_at")
            if stamp:
                if row["first"] is None or stamp < row["first"]:
                    row["first"] = stamp
                if row["last"] is None or stamp > row["last"]:
                    row["last"] = stamp
        if len(hits) >= 2:
            ref = {"file": obs["file"], "row": obs["row"],
                   "engine": obs.get("engine"), "url": obs.get("url"),
                   "fetched_at": obs.get("fetched_at")}
            for left in range(len(hits)):
                for right in range(left + 1, len(hits)):
                    key = tuple(sorted((hits[left], hits[right])))
                    pair_evidence.setdefault(key, []).append(ref)
    by_name = {}
    for entity in entities:
        for needle in [entity["name"], *entity["aliases"]]:
            by_name[needle.casefold()] = entity["id"]
    warnings = []
    needles = [(entity["id"], needle) for entity in entities
               for needle in [entity["name"], *entity["aliases"]]]
    for position, (left_id, left) in enumerate(needles):
        for right_id, right in needles[position + 1:]:
            if left_id == right_id:
                continue
            if left.casefold() in right.casefold():
                warnings.append(
                    f'name "{left}" ({left_id}) is contained in "{right}" '
                    f"({right_id}); their matches co-fire on the same text")
    auto_added = []
    for relation in relations:
        for role in ("source", "target"):
            key = relation[role].casefold()
            if key not in by_name:
                new_id = f"u{len(auto_added) + 1:03d}"
                by_name[key] = new_id
                auto_added.append({"id": new_id, "name": relation[role],
                                   "type": "unlisted", "aliases": [],
                                   "unlisted": True})
                warnings.append(
                    f'relation {role} "{relation[role]}" is not in the '
                    f'entity list; added as {new_id} (type unlisted)')
    entities = entities + auto_added
    for entity in auto_added:
        mentions[entity["id"]] = {"count": 0, "engines": {}, "first": None,
                                  "last": None}
    edges = []
    for (left, right) in sorted(pair_evidence):
        refs = pair_evidence[(left, right)]
        edges.append({"id": f"c{len(edges) + 1:03d}", "type": "co_mention",
                      "source": left, "target": right,
                      "weight": len(refs),
                      "evidence_count": len(refs),
                      "evidence": refs[:MAX_EVIDENCE_REFS],
                      "evidence_truncated": len(refs) > MAX_EVIDENCE_REFS})
    declared_seen = {}
    declared = []
    for relation in relations:
        source = by_name[relation["source"].casefold()]
        target = by_name[relation["target"].casefold()]
        if source == target:
            raise Refused("a relation cannot point at itself: "
                          + relation["source"])
        key = (source, target, relation["type"].casefold())
        if key in declared_seen:
            kept = declared_seen[key]
            existing = {item["ref"] for item in kept["evidence"]}
            for item in relation["evidence"]:
                if item["ref"] not in existing:
                    kept["evidence"].append(item)
            kept["evidence_count"] = len(kept["evidence"])
            if kept["evidence"] and kept["assertion"] == "unasserted":
                kept["assertion"] = "declared"
            warnings.append(f'duplicate declared relation merged: '
                            f'{relation["source"]} -> {relation["target"]} '
                            f'({relation["type"]})')
            continue
        row = {"id": f"x{len(declared) + 1:03d}", "type": relation["type"],
               "source": source, "target": target,
               "assertion": "declared" if relation["evidence"]
               else "unasserted",
               "basis": relation["basis"], "evidence": relation["evidence"],
               "evidence_count": len(relation["evidence"])}
        if not relation["evidence"]:
            warnings.append(
                f'unasserted declared relation: {relation["source"]} -> '
                f'{relation["target"]} ({relation["type"]}) carries no '
                "evidence")
        declared_seen[key] = row
        declared.append(row)
    edges.extend(declared)
    node_rows = []
    for entity in sorted(entities, key=lambda item: item["id"]):
        row = {"id": entity["id"], "name": entity["name"],
               "type": entity["type"], "aliases": entity["aliases"],
               "mentions": mentions[entity["id"]]["count"],
               "by_engine": mentions[entity["id"]]["engines"],
               "first_seen": mentions[entity["id"]]["first"],
               "last_seen": mentions[entity["id"]]["last"]}
        if entity.get("unlisted"):
            row["unlisted"] = True
        node_rows.append(row)
    edges.sort(key=lambda item: (item["source"], item["target"],
                                 item["type"], item["id"]))
    stats = {
        "entities": len(node_rows),
        "edges": len(edges),
        "co_mention_edges": sum(1 for item in edges
                                if item["type"] == "co_mention"),
        "declared_edges": sum(1 for item in edges
                              if item["type"] != "co_mention"),
        "unasserted_edges": sum(1 for item in edges
                                if item.get("assertion") == "unasserted"),
        "observations_read": len(observations),
        "observations_matched": matched_rows,
    }
    return {"schema": SCHEMA, "generated_at": generated_at,
            "entities": node_rows, "edges": edges, "warnings": warnings,
            "stats": stats, "boundary": BOUNDARY}


def _sanitize(value: str) -> str:
    return (value.replace('"', "'").replace("|", "/").replace("\n", " ")
            .replace("<", "(").replace(">", ")"))


def render_mermaid(report) -> str:
    lines = ["%% relation-map — co_mention edges are dashed leads; declared "
             "edges are solid",
             f"%% generated_at {report['generated_at']}",
             "flowchart LR"]
    for entity in report["entities"]:
        label = _sanitize(f'{entity["name"]} ({entity["type"]})')
        lines.append(f'    {entity["id"]}["{label}"]')
    for edge in report["edges"]:
        if edge["type"] == "co_mention":
            lines.append(f'    {edge["source"]} -.->|co_mention '
                         f'x{edge["weight"]}| {edge["target"]}')
        else:
            label = _sanitize(edge["type"])
            if edge.get("assertion") == "unasserted":
                label += " (unasserted)"
            lines.append(f'    {edge["source"]} -->|{label}| '
                         f'{edge["target"]}')
    return "\n".join(lines) + "\n"


def render_dot(report) -> str:
    lines = ["// relation-map — co_mention edges are dashed leads; declared "
             "edges are solid",
             f"// generated_at {report['generated_at']}",
             "digraph relations {", "    rankdir=LR;"]
    for entity in report["entities"]:
        label = _sanitize(f'{entity["name"]} ({entity["type"]})')
        lines.append(f'    {entity["id"]} [label="{label}"];')
    for edge in report["edges"]:
        if edge["type"] == "co_mention":
            lines.append(f'    {edge["source"]} -> {edge["target"]} '
                         f'[label="co_mention x{edge["weight"]}", '
                         "style=dashed];")
        else:
            label = _sanitize(edge["type"])
            if edge.get("assertion") == "unasserted":
                label += " (unasserted)"
            lines.append(f'    {edge["source"]} -> {edge["target"]} '
                         f'[label="{label}"];')
    lines.append("}")
    return "\n".join(lines) + "\n"


def render_readme(report, inputs, command) -> str:
    names = {entity["id"]: entity["name"] for entity in report["entities"]}
    lines = ["# Relationship map", "",
             f"Generated: {report['generated_at']}", "",
             f"Boundary: {report['boundary']}.", "",
             "## Inputs", ""]
    for role, items in inputs.items():
        for item in items:
            lines.append(f"- {role}: `{item['path']}` "
                         f"(sha256 {item['sha256'][:16]}…)")
    lines += ["", "## Edges", "",
              "| edge | type | from | to | weight/assertion | evidence |",
              "| --- | --- | --- | --- | --- | --- |"]
    for edge in report["edges"]:
        if edge["type"] == "co_mention":
            strength = f"weight {edge['weight']}"
        else:
            strength = edge.get("assertion", "declared")
        refs = "; ".join(
            item.get("ref") or f'{item.get("file")}#{item.get("row")}'
            for item in edge["evidence"][:5])
        if edge["evidence_count"] > 5:
            refs += f" … (+{edge['evidence_count'] - 5} more)"
        if not refs:
            refs = "(none)"
        lines.append(f"| {edge['id']} | {edge['type']} | "
                     f"{names.get(edge['source'], edge['source'])} | "
                     f"{names.get(edge['target'], edge['target'])} | "
                     f"{strength} | {refs} |")
    if not report["edges"]:
        lines.append("| (no edges) | | | | | |")
    lines += ["", "## Entities", "",
              "| id | name | type | mentions | first seen | last seen |",
              "| --- | --- | --- | --- | --- | --- |"]
    for entity in report["entities"]:
        lines.append(f"| {entity['id']} | {entity['name']} | "
                     f"{entity['type']} | {entity['mentions']} | "
                     f"{entity.get('first_seen') or '—'} | "
                     f"{entity.get('last_seen') or '—'} |")
    if report["warnings"]:
        lines += ["", "## Warnings", ""]
        lines += [f"- {warning}" for warning in report["warnings"]]
    lines += ["", "## Reproduce", "", "```bash", command, "```", ""]
    return "\n".join(lines)


def _inside_tree(path: Path, root: Path) -> bool:
    """True when ``path`` is ``root`` itself or below it."""
    return path == root or root in path.parents


def _map_out_allowed(out_dir: Path) -> bool:
    """The map lives outside the shipped tree.

    The checkout's gitignored ``tasks/`` workspace (``.gitignore``:
    ``/tasks/``) is the one in-tree exception: the operator keeps demo
    campaigns there, and the directory never enters git and never ships in
    the export, so the guard's purpose still holds.
    """
    medjed_root = Path(__file__).resolve().parents[4]
    resolved = out_dir.expanduser().resolve()
    return (not _inside_tree(resolved, medjed_root)
            or _inside_tree(resolved, medjed_root / "tasks"))


def write_map(out_dir: Path, report, inputs, command) -> None:
    if not _map_out_allowed(out_dir):
        raise Refused("the map belongs outside the shipped MEDJED tree "
                      "(the campaign repo's evidence lane, or the "
                      "checkout's gitignored tasks/ workspace)")
    if out_dir.exists():
        raise Refused("--out must not exist yet")
    # Render everything BEFORE the directory exists: a render-time failure
    # (e.g. a declared edge missing a field) must not leave an empty --out
    # behind, which would then block the retry with "--out must not exist
    # yet" (found in the 2026-10-17 attack round).
    files = {
        "relations.json": (json.dumps(report, indent=2, sort_keys=True,
                                      ensure_ascii=False) + "\n"),
        "relations.mmd": render_mermaid(report),
        "relations.dot": render_dot(report),
        "README.md": render_readme(report, inputs, command),
    }
    out_dir.mkdir(parents=True, mode=0o700)
    sums = []
    for name, content in files.items():
        target = out_dir / name
        with target.open("xb") as handle:
            os.chmod(target, 0o600)
            handle.write(content.encode())
        sums.append(f"{hashlib.sha256(content.encode()).hexdigest()}  "
                    f"{name}\n")
    with (out_dir / "SHA256SUMS").open("x") as handle:
        os.chmod(out_dir / "SHA256SUMS", 0o600)
        handle.write("".join(sorted(sums)))


# -- commands --------------------------------------------------------------

def _inputs_record(entities_path, observations_paths, relations_path):
    return {
        "entities": [{"path": entities_path,
                      "sha256": digest_file(Path(entities_path)
                                            .expanduser())}],
        "observations": [{"path": path,
                          "sha256": digest_file(Path(path).expanduser())}
                         for path in observations_paths],
        "relations": ([{"path": relations_path,
                        "sha256": digest_file(Path(relations_path)
                                              .expanduser())}]
                      if relations_path else []),
    }


def cmd_build(args) -> int:
    # The weight is the row count, so the same file passed twice silently
    # doubles every edge. Refuse it before any work; distinct lanes stay
    # allowed (the caller can still pass several observation files).
    seen_paths = set()
    for path in args.observations:
        resolved = Path(path).expanduser().resolve()
        if resolved in seen_paths:
            raise Refused("the same observations file was passed twice: "
                          f"{path}")
        seen_paths.add(resolved)
    entities = load_entities(args.entities)
    observations = []
    for path in args.observations:
        observations.extend(load_observations(path))
    relations = load_relations(args.relations)
    generated_at = generation_time()
    report = derive(entities, observations, relations, generated_at)
    inputs = _inputs_record(args.entities, args.observations, args.relations)
    report["inputs"] = inputs
    report["tool_sha256"] = digest_file(Path(__file__))
    command = ("python3 scripts/relation-map.py build"
               f' --entities "{args.entities}"'
               + "".join(f' --observations "{path}"'
                         for path in args.observations)
               + (f' --relations "{args.relations}"' if args.relations else "")
               + f' --out "{args.out}"')
    write_map(Path(args.out), report, inputs, command)
    print(json.dumps({"map": str(Path(args.out) / "relations.json"),
                      "stats": report["stats"],
                      "warnings": len(report["warnings"])}))
    return 0


def _readme_command(text: str) -> str | None:
    """The reproduce command embedded in a stored README, or None."""
    match = re.search(r"## Reproduce\n\n```bash\n(?P<cmd>.*?)\n```", text,
                      re.S)
    return match.group("cmd") if match else None


def cmd_verify(args) -> int:
    directory = Path(args.dir).expanduser()
    if not directory.is_dir():
        raise Refused(f"map directory not found: {args.dir}")
    sums_path = directory / "SHA256SUMS"
    if not sums_path.is_file():
        raise Refused("SHA256SUMS is missing — nothing seals the artifact")
    sums = {}
    for line in sums_path.read_text().splitlines():
        match = re.match(r"([0-9a-f]{64})  (.+)\Z", line)
        if match:
            sums[match.group(2)] = match.group(1)
    # An empty or partial sums file would leave files unsealed while verify
    # still reports reproducible (2026-10-17 attack round, tamper T3).
    expected_files = {"relations.json", "relations.mmd", "relations.dot",
                      "README.md"}
    uncovered = sorted(expected_files - set(sums))
    if uncovered:
        raise Refused("SHA256SUMS does not cover " + ", ".join(uncovered)
                      + " — a tampered file would pass unsealed")
    for name, expected in sums.items():
        target = directory / name
        if not target.is_file() or digest_file(target) != expected:
            print(json.dumps({"reproducible": False,
                              "reason": f"checksum mismatch: {name}"}))
            return 1
    report = json.loads((directory / "relations.json").read_text(
        encoding="utf-8"))
    if report.get("schema") != SCHEMA:
        raise Refused("relations.json does not carry the expected schema")
    # The tool's own identity: a report written by a different revision of
    # this script must not read as reproducible under this one (tamper T6
    # faked this field; it used to be copied back before the comparison).
    if report.get("tool_sha256") != digest_file(Path(__file__)):
        print(json.dumps({"reproducible": False,
                          "reason": "tool_sha256 does not match this "
                                    "relation-map.py"}))
        return 1
    # A pinned SOURCE_DATE_EPOCH decides the timestamp: under the pin, a
    # re-timestamped report is not reproducible (tamper T1).
    if os.environ.get("SOURCE_DATE_EPOCH") is not None:
        if report.get("generated_at") != generation_time():
            print(json.dumps({"reproducible": False,
                              "reason": "generated_at does not match "
                                        "SOURCE_DATE_EPOCH"}))
            return 1
    inputs = report.get("inputs") or {}
    entities_path = inputs.get("entities", [{}])[0].get("path")
    observation_paths = [item.get("path")
                         for item in inputs.get("observations", [])]
    relations_path = (inputs.get("relations") or [{}])[0].get("path")
    missing = [path for path in [entities_path, *observation_paths,
                                 relations_path]
               if path and not Path(path).expanduser().is_file()]
    if missing:
        print(json.dumps({"reproducible": None,
                          "reason": "input missing: " + ", ".join(missing)}))
        return 0
    # The recorded input hashes bridge the artifact and the files it claims
    # to be derived from; without this check an edited input with a stale
    # recorded hash still reads as reproducible (tamper T4).
    for role, items in inputs.items():
        for item in items:
            path = item.get("path")
            if not path:
                continue
            if item.get("sha256") != digest_file(Path(path).expanduser()):
                print(json.dumps({"reproducible": False,
                                  "reason": f"input hash mismatch: {role} "
                                            f"{path}"}))
                return 1
    entities = load_entities(entities_path)
    observations = []
    for path in observation_paths:
        observations.extend(load_observations(path))
    relations = load_relations(relations_path)
    rebuilt = derive(entities, observations, relations,
                     report["generated_at"])
    rebuilt["inputs"] = inputs
    rebuilt["tool_sha256"] = report.get("tool_sha256")
    if rebuilt != report:
        print(json.dumps({"reproducible": False,
                          "reason": "re-derived map differs from the stored "
                                    "relations.json"}))
        return 1
    # Re-derive the RENDERINGS too: the sums check cannot see a coherent
    # edit (file + refreshed SHA256SUMS), and the renderings are
    # deterministic functions of the stored report (tamper T2).
    readme_text = (directory / "README.md").read_text(encoding="utf-8")
    command = _readme_command(readme_text)
    if command is None:
        raise Refused("README.md does not carry the reproduce command — "
                      "cannot re-derive the renderings")
    renderings = {
        "relations.mmd": render_mermaid(report),
        "relations.dot": render_dot(report),
        "README.md": render_readme(report, inputs, command),
    }
    for name, content in renderings.items():
        if (directory / name).read_text(encoding="utf-8") != content:
            print(json.dumps({"reproducible": False,
                              "reason": f"re-derived {name} differs from "
                                        "the stored one"}))
            return 1
    print(json.dumps({"reproducible": True}))
    return 0


def main(argv=None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="command", required=True)
    build = sub.add_parser("build", help="derive and write the map")
    build.add_argument("--entities", required=True)
    build.add_argument("--observations", action="append", required=True)
    build.add_argument("--relations", default=None)
    build.add_argument("--out", required=True)
    verify = sub.add_parser("verify", help="re-derive and compare; offline")
    verify.add_argument("--dir", required=True)
    args = parser.parse_args(argv)
    if args.command == "build":
        return cmd_build(args)
    return cmd_verify(args)


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except Refused as exc:
        print(f"[refused] {exc}", file=sys.stderr)
        raise SystemExit(2)
    except Exception:
        print("[failed] input or output handling failed; no map written",
              file=sys.stderr)
        raise SystemExit(2)
