from __future__ import annotations

import json
import tempfile
import unittest
from pathlib import Path

from medjed_intel import Intel
from medjed_intel import cybersploit


def _record(**overrides):
    row = {
        "schema_version": "1.0.0",
        "record_type": "vulnerability",
        "record_class": "finding",
        "record_id": "gdg-vuln-example-1",
        "title": "Example Widget 1.2 RCE CVE-2024-0001",
        "status": "confirmed",
        "component": {
            "vendor": "Example",
            "product": "Widget",
            "version": "1.2",
            "confidence": "reported",
        },
        "platform": "Web",
        "vulnerability_type": "Code / Command Execution",
        "aspects": {
            "software_version": "1.2",
            "test_platform": "Linux",
            "trigger_step": "send crafted request",
            "verification_oracle": "callback",
        },
        "evidence": {"paths": ["campaign/evidence/example.txt"], "tier": "L1"},
        "corroboration": {"independent_sources": 2, "status": "corroborated"},
        "provenance": {
            "author": "test",
            "source_systems": ["inventory"],
            "references": [{"id": "ref-1", "type": "evidence"}],
        },
        "scoring": {"severity": "high"},
        "aliases": {"cve": ["CVE-2024-0001"], "cwe": ["CWE-78"]},
    }
    row.update(overrides)
    return row


class CyberSploitCompareTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory(prefix="medjed-cybersploit-test-")
        self.root = Path(self.tmp.name)
        self.export = self.root / "export"
        self.export.mkdir()
        rows = [
            _record(),
            _record(
                record_id="gdg-vuln-example-2",
                title="Other Product 2.0 issue",
                component={"vendor": "Other", "product": "Other", "version": "2.0", "confidence": "reported"},
                aliases={"cve": ["CVE-2025-9999"]},
            ),
        ]
        (self.export / "vulns.jsonl").write_text(
            "\n".join(json.dumps(row) for row in rows) + "\n", encoding="utf-8"
        )

    def tearDown(self):
        self.tmp.cleanup()

    def test_exact_cve_product_version(self):
        result = Intel(live=False).cybersploit_compare(
            str(self.export), cve="CVE-2024-0001", product="Widget", version="1.2"
        )
        self.assertEqual(result["source_kind"], "cybersploit-aligned")
        self.assertEqual(result["matched"], 1)
        row = result["results"][0]
        self.assertEqual(row["record_id"], "gdg-vuln-example-1")
        self.assertEqual(row["cves"], ["CVE-2024-0001"])
        self.assertGreaterEqual(row["match_score"], 0.7)
        self.assertIn("cve-exact", row["match_reasons"])
        self.assertIn("CVE-2024-0001", row["title"])
        self.assertEqual(row["evidence_paths"], ["campaign/evidence/example.txt"])

    def test_product_query_filters(self):
        result = cybersploit.compare(str(self.export / "vulns.jsonl"), query="widget 1.2")
        self.assertEqual(result["matched"], 1)
        self.assertEqual(result["results"][0]["record_id"], "gdg-vuln-example-1")

    def test_l0_index_is_metadata_only(self):
        l0 = self.root / "l0"
        (l0 / "data").mkdir(parents=True)
        (l0 / "data" / "meta.js").write_text(
            'window.CS_META = {"platforms":["Linux"],"vtypes":["RCE"],"langs":["Python"],'
            '"aspects":["Trigger Step","Verification Oracle","Test Platform","Software Version",'
            '"Title","Author","Publish Time","Reference"],"enc":"rot13"};',
            encoding="utf-8",
        )
        chunk = {
            "products": [cybersploit._rot13("ExampleWidget")],
            "authors": [cybersploit._rot13("researcher")],
            "rows": [["ABC123", cybersploit._rot13("ExampleWidget 1.2 PoC"), "CVE-2024-0001",
                      2024, 0, "1.2", 0, 0, 0, 0, 1, 1, 9]],
        }
        (l0 / "data" / "idx_00.js").write_text(f"CS_IDX({json.dumps(chunk)});\n", encoding="utf-8")
        result = cybersploit.compare(str(l0), product="ExampleWidget", version="1.2", cve="CVE-2024-0001")
        self.assertEqual(result["source_kind"], "metadata-only")
        self.assertEqual(result["matched"], 1)
        row = result["results"][0]
        self.assertEqual(row["record_id"], "cs-ABC123")
        self.assertTrue(row["metadata_only"])
        self.assertEqual(row["evidence_tier"], "L0")
        self.assertEqual(row["component"]["product"], "ExampleWidget")


if __name__ == "__main__":
    unittest.main()
