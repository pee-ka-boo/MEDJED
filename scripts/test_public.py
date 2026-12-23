"""Offline regression tests for public source checks."""
import runpy
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

check = runpy.run_path(str(Path(__file__).with_name("check-public.py")))["check"]


class PublicChecks(unittest.TestCase):
    def setUp(self):
        home = tempfile.TemporaryDirectory()
        self.addCleanup(home.cleanup)
        self.root = Path(home.name).resolve()
        swap = patch.dict(check.__globals__, ROOT=self.root)
        swap.start()
        self.addCleanup(swap.stop)

    def test_sensitive_names_rejected_before_io(self):
        for name in ("nested/auth.json", "id_rsa", "private.env", ".env.local", "var/output"):
            with self.subTest(name=name):
                self.assertEqual(check(name), "restricted filename")

    def test_examples_and_sensitive_shapes(self):
        page = self.root / "sample.md"
        page.write_text("example.test")
        self.assertIsNone(check(page.name))
        page.write_text("sk-" + "x" * 24)
        self.assertEqual(check(page.name), "possible secret")
        page.write_text("/home/" + "sample/work")
        self.assertEqual(check(page.name), "personal path")

    def test_site_links_and_symlinks(self):
        site = self.root / "web"
        site.mkdir()
        page = site / "index.html"
        page.write_text('<link href="styles.css">')
        self.assertEqual(check("web/index.html"), "broken website link")
        (site / "styles.css").write_text("body {}")
        self.assertIsNone(check("web/index.html"))
        (site / "linked.css").symlink_to("styles.css")
        self.assertEqual(check("web/linked.css"), "missing or linked source")
        (site / "og-image.png").write_bytes(b"\x89PNG\r\n\x1a\n")
        self.assertIsNone(check("web/og-image.png"))


if __name__ == "__main__":
    unittest.main()
