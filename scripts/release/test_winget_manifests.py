#!/usr/bin/env python3
"""Unit tests for WinGet manifest generation."""

from __future__ import annotations

import importlib.util
import pathlib
import tempfile
import unittest

SCRIPT = pathlib.Path(__file__).resolve().with_name("generate-winget-manifests.py")
SPEC = importlib.util.spec_from_file_location("generate_winget_manifests", SCRIPT)
MODULE = importlib.util.module_from_spec(SPEC)
assert SPEC.loader is not None
SPEC.loader.exec_module(MODULE)


class WingetManifestTests(unittest.TestCase):
    def test_generates_valid_three_file_winget_manifest(self) -> None:
        digest = "a" * 64
        with tempfile.TemporaryDirectory() as tmp:
            root = pathlib.Path(tmp)
            sha_file = root / "TryOmarchy.exe.sha256"
            sha_file.write_text(f"{digest}  TryOmarchy.exe\n", encoding="utf-8")

            rc = MODULE.main([
                "--tag", "v1.0.0",
                "--sha256-file", str(sha_file),
                "--date", "2026-12-19",
                "--output", str(root),
            ])
            self.assertEqual(rc, 0)

            out = root / "manifests/o/Omacom/TryOmarchy/1.0.0"
            version_text = (out / "Omacom.TryOmarchy.yaml").read_text(encoding="utf-8")
            locale_text = (out / "Omacom.TryOmarchy.locale.en-US.yaml").read_text(encoding="utf-8")
            installer_text = (out / "Omacom.TryOmarchy.installer.yaml").read_text(encoding="utf-8")

            self.assertIn("PackageVersion: 1.0.0\n", version_text)
            self.assertIn("ManifestType: version\n", version_text)
            self.assertIn("Publisher: Omacom\n", locale_text)
            self.assertIn("ReleaseNotesUrl: https://github.com/omacom/try-omarchy-windows/releases/tag/v1.0.0\n", locale_text)
            self.assertIn("InstallerType: portable\n", installer_text)
            self.assertIn("InstallerUrl: https://github.com/omacom/try-omarchy-windows/releases/download/v1.0.0/TryOmarchy.exe\n", installer_text)
            self.assertIn(f"InstallerSha256: {'A' * 64}\n", installer_text)
            self.assertIn("ReleaseDate: 2026-12-19\n", installer_text)

    def test_rejects_preview_tags_and_bad_digests(self) -> None:
        with self.assertRaises(ValueError):
            MODULE.parse_version("v1.0.0-preview")
        with self.assertRaises(ValueError):
            MODULE.parse_version("1.0.0")
        with self.assertRaises(ValueError):
            MODULE.parse_sha256("not-a-sha")
        with self.assertRaises(ValueError):
            MODULE.render_manifests("v1.0.0", "a" * 64, "12/19/2026")


if __name__ == "__main__":
    unittest.main()
