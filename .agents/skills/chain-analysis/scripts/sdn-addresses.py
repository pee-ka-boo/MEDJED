#!/usr/bin/env python3
"""sdn-addresses.py — read digital-currency addresses out of the OFAC SDN export.

The chain-analysis skill cross-checks a cluster against the OFAC SDN list, and
the cross-check must cite the list's own publication date. This script is that
reader: it parses a published SDN.XML export (read-only, stdlib only) and emits
one flat list of digital-currency addresses with the entity fields each address
belongs to, plus the export's publication date.

Real shape, verified 2026-10-16 against the 2026-10-15 publication of
https://sanctionslistservice.ofac.treas.gov/api/PublicationPreview/exports/SDN.XML:
a digital-currency address is an ``<id>`` inside an entity's ``<idList>``, with
``<idType>Digital Currency Address - XBT</idType>`` and the address in
``<idNumber>``; the entity carries ``<uid>``, ``<firstName>``/``<lastName>``,
``<sdnType>`` and ``<programList>``. The export family has also carried the
same label as a ``<featureType>`` with the address in ``<value>``, so a
``<feature>`` entry is accepted too. Tags are matched by local name, because
the published file uses a default namespace and a hand-held copy may not.

Usage:
  scripts/sdn-addresses.py --input SDN.XML [--json]

Text output is one row per address:
``address<TAB>currency<TAB>entity uid<TAB>name``.
``--json`` emits ``{schema, source, publication_date, record_count,
addresses: [...]}`` with one object per address (address, currency,
entity_uid, name, sdn_type, programs), in document order.

Refusals (exit 2, message on stderr, never a traceback): a missing or
unreadable file, a file that is not well-formed XML, and well-formed XML whose
root is not an ``<sdnList>`` list. A valid list that carries no digital-currency
addresses is NOT a refusal: it exits 0 with an empty result.
"""

from __future__ import annotations

import argparse
import json
import sys
import xml.etree.ElementTree as ET
from pathlib import Path

SCHEMA = "medjed-sdn-addresses/1"
ADDRESS_PREFIX = "Digital Currency Address - "


class Refused(Exception):
    """The input cannot be read as an OFAC SDN export."""


def _local(tag: str) -> str:
    """The tag without its ``{namespace}`` prefix, so both forms match."""
    return tag.rpartition("}")[2]


def _find(elem, name: str):
    for child in elem:
        if _local(child.tag) == name:
            return child
    return None


def _find_all(elem, name: str) -> list:
    return [child for child in elem if _local(child.tag) == name]


def _child_text(elem, name: str) -> str | None:
    child = _find(elem, name) if elem is not None else None
    if child is None or child.text is None:
        return None
    text = child.text.strip()
    return text or None


def _entity_name(entry) -> str:
    last = _child_text(entry, "lastName") or ""
    first = _child_text(entry, "firstName") or ""
    if first and last:
        return f"{last}, {first}"
    return last or first


def _programs(entry) -> list[str]:
    program_list = _find(entry, "programList")
    if program_list is None:
        return []
    programs = []
    for program in _find_all(program_list, "program"):
        if program.text and program.text.strip():
            programs.append(program.text.strip())
    return programs


def _row(address: str, label: str, uid: str, name: str,
         sdn_type: str | None, programs: list[str]) -> dict:
    return {
        "address": address,
        "currency": label[len(ADDRESS_PREFIX):].strip(),
        "entity_uid": uid,
        "name": name,
        "sdn_type": sdn_type,
        "programs": programs,
    }


def _entry_addresses(entry) -> list[dict]:
    uid = _child_text(entry, "uid") or ""
    name = _entity_name(entry)
    sdn_type = _child_text(entry, "sdnType")
    programs = _programs(entry)
    rows: list[dict] = []
    id_list = _find(entry, "idList")
    if id_list is not None:
        for id_elem in _find_all(id_list, "id"):
            label = _child_text(id_elem, "idType") or ""
            address = _child_text(id_elem, "idNumber")
            if label.startswith(ADDRESS_PREFIX) and address:
                rows.append(_row(address, label, uid, name, sdn_type,
                                 programs))
    feature_list = _find(entry, "featureList")
    if feature_list is not None:
        for feature in _find_all(feature_list, "feature"):
            label = _child_text(feature, "featureType") or ""
            address = _child_text(feature, "value")
            if label.startswith(ADDRESS_PREFIX) and address:
                rows.append(_row(address, label, uid, name, sdn_type,
                                 programs))
    return rows


def read_sdn(path: Path) -> dict:
    """Parse one SDN export into the flat address document.

    Raises Refused — never a bare OSError or ParseError — when the input is
    missing, unreadable, not well-formed XML, or not an ``<sdnList>``.
    """
    if not path.exists():
        raise Refused(f"input file not found: {path}")
    if not path.is_file():
        raise Refused(f"input is not a regular file: {path}")
    try:
        data = path.read_bytes()
    except OSError as exc:
        raise Refused(f"cannot read {path}: {exc}") from exc
    try:
        root = ET.fromstring(data)
    except ET.ParseError as exc:
        raise Refused(f"not well-formed XML: {path}: {exc}") from exc
    if _local(root.tag) != "sdnList":
        raise Refused(f"not an OFAC SDN list (root element "
                      f"{_local(root.tag)!r}, expected 'sdnList'): {path}")

    info = _find(root, "publshInformation")
    publication_date = _child_text(info, "Publish_Date")
    record_count_text = _child_text(info, "Record_Count")
    record_count = (int(record_count_text)
                    if record_count_text and record_count_text.isdigit()
                    else None)
    addresses: list[dict] = []
    for entry in _find_all(root, "sdnEntry"):
        addresses.extend(_entry_addresses(entry))
    return {
        "schema": SCHEMA,
        "source": str(path),
        "publication_date": publication_date,
        "record_count": record_count,
        "addresses": addresses,
    }


def render_json(doc: dict) -> str:
    return json.dumps(doc, indent=2, ensure_ascii=False) + "\n"


def render_text(doc: dict) -> str:
    return "".join(
        f"{row['address']}\t{row['currency']}\t{row['entity_uid']}\t"
        f"{row['name']}\n"
        for row in doc["addresses"])


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(
        prog="sdn-addresses.py",
        description="Read digital-currency addresses out of an OFAC SDN export.")
    parser.add_argument("--input", required=True, metavar="PATH",
                        help="path to a published SDN.XML export")
    parser.add_argument("--json", action="store_true",
                        help="emit the machine-readable JSON document")
    args = parser.parse_args(argv)
    try:
        doc = read_sdn(Path(args.input))
    except Refused as exc:
        print(f"sdn-addresses: refusing: {exc}", file=sys.stderr)
        return 2
    sys.stdout.write(render_json(doc) if args.json else render_text(doc))
    return 0


if __name__ == "__main__":
    sys.exit(main())
