"""Tests for scripts/publish-docs.py versioning and site output logic."""

from __future__ import annotations

import importlib.util
import json
import sys
import tempfile
import unittest
from pathlib import Path

SCRIPT_PATH = Path(__file__).resolve().parent / "publish-docs.py"
SPEC = importlib.util.spec_from_file_location("publish_docs", SCRIPT_PATH)
assert SPEC and SPEC.loader
publish_docs = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(publish_docs)


class PublishDocsTests(unittest.TestCase):
    def test_one_version_per_major_and_downgrade_guard(self) -> None:
        versions = publish_docs.merge_versions([], (0, 1, 3))
        self.assertEqual(
            versions,
            [{"version": "v0", "title": "v0 (v0.1.3)", "aliases": ["latest"]}],
        )

        # Minor upgrade inside v0 replaces v0 in place.
        versions = publish_docs.merge_versions(versions, (0, 2, 0))
        self.assertEqual(
            versions,
            [{"version": "v0", "title": "v0 (v0.2.0)", "aliases": ["latest"]}],
        )

        # Downgrade inside v0 rejected without --force.
        with self.assertRaises(ValueError):
            publish_docs.merge_versions(versions, (0, 1, 9), force=False)

        # Force allows explicit downgrade.
        forced = publish_docs.merge_versions(versions, (0, 1, 9), force=True)
        self.assertEqual(forced[0]["title"], "v0 (v0.1.9)")

        # New major version v1 becomes latest while preserving v0.
        multi = publish_docs.merge_versions(versions, (1, 0, 0))
        self.assertEqual(
            multi,
            [
                {"version": "v1", "title": "v1 (v1.0.0)", "aliases": ["latest"]},
                {"version": "v0", "title": "v0 (v0.2.0)", "aliases": []},
            ],
        )

        # Updating v1 preserves v0 untouched.
        multi = publish_docs.merge_versions(multi, (1, 2, 4))
        self.assertEqual(
            multi,
            [
                {"version": "v1", "title": "v1 (v1.2.4)", "aliases": ["latest"]},
                {"version": "v0", "title": "v0 (v0.2.0)", "aliases": []},
            ],
        )

    def test_publish_end_to_end_with_stub_builder(self) -> None:
        repo_root = SCRIPT_PATH.resolve().parent.parent
        with tempfile.TemporaryDirectory() as tmp:
            tmp_path = Path(tmp)
            stub = tmp_path / "stub_mkdocs.py"
            stub.write_text(
                "import sys, pathlib\n"
                "d = pathlib.Path(sys.argv[sys.argv.index('-d') + 1])\n"
                "f = pathlib.Path(sys.argv[sys.argv.index('-f') + 1]).read_text()\n"
                "d.mkdir(parents=True, exist_ok=True)\n"
                "(d / 'index.html').write_text(f)\n",
                encoding="utf-8",
            )
            pages = tmp_path / "pages"
            pages.mkdir()
            cmd = f"{sys.executable} {stub}"

            publish_docs.publish(
                repo_root=repo_root,
                pages_dir=pages,
                version_str="v0.1.3",
                project="skillpick",
                site_base="https://th2zz.github.io",
                mkdocs_cmd_raw=cmd,
                force=False,
                push=False,
            )
            publish_docs.publish(
                repo_root=repo_root,
                pages_dir=pages,
                version_str="v1.0.0",
                project="skillpick",
                site_base="https://th2zz.github.io",
                mkdocs_cmd_raw=cmd,
                force=False,
                push=False,
            )

            versions = json.loads((pages / "skillpick" / "versions.json").read_text(encoding="utf-8"))
            self.assertEqual(len(versions), 2)
            self.assertEqual(versions[0]["version"], "v1")
            self.assertEqual(versions[0]["aliases"], ["latest"])
            self.assertEqual(versions[1]["version"], "v0")
            self.assertEqual(versions[1]["aliases"], [])

            self.assertIn("./v1/", (pages / "skillpick" / "index.html").read_text(encoding="utf-8"))
            self.assertIn("../v1/", (pages / "skillpick" / "latest" / "index.html").read_text(encoding="utf-8"))
            self.assertIn("https://th2zz.github.io/skillpick/v0/", (pages / "skillpick" / "v0" / "index.html").read_text(encoding="utf-8"))
            self.assertIn("skillpick", (pages / "index.html").read_text(encoding="utf-8"))
            self.assertTrue((pages / ".nojekyll").exists())
            self.assertTrue((pages / "404.html").exists())


if __name__ == "__main__":
    unittest.main()
