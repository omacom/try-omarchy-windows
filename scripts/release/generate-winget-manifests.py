#!/usr/bin/env python3
"""Generate official WinGet v1.10.0 multi-file manifests for Try Omarchy."""

from __future__ import annotations

import argparse
import datetime as dt
import pathlib
import re
import sys

PACKAGE_ID = "Omacom.TryOmarchy"
MANIFEST_VERSION = "1.10.0"
REPO_URL = "https://github.com/omacom/try-omarchy-windows"
HOMEPAGE_URL = "https://tryomarchy.com"
TAG_RE = re.compile(r"^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$")
SHA256_RE = re.compile(r"^[0-9A-Fa-f]{64}$")
DATE_RE = re.compile(r"^\d{4}-\d{2}-\d{2}$")


def parse_version(tag: str) -> str:
    match = TAG_RE.fullmatch(tag.strip())
    if not match:
        raise ValueError(f"release tag {tag!r} must be a stable vMAJOR.MINOR.PATCH tag")
    return f"{match.group(1)}.{match.group(2)}.{match.group(3)}"


def parse_sha256(raw: str) -> str:
    token = raw.strip().split()[0] if raw.strip() else ""
    if not SHA256_RE.fullmatch(token):
        raise ValueError(f"invalid SHA-256 digest: {raw!r}")
    return token.upper()


def render_manifests(tag: str, sha256: str, release_date: str) -> dict[str, str]:
    version = parse_version(tag)
    digest = parse_sha256(sha256)
    if not DATE_RE.fullmatch(release_date):
        raise ValueError(f"release date {release_date!r} must be YYYY-MM-DD")

    installer_url = f"{REPO_URL}/releases/download/{tag}/TryOmarchy.exe"
    release_notes_url = f"{REPO_URL}/releases/tag/{tag}"

    version_yaml = (
        f"# yaml-language-server: $schema=https://aka.ms/winget-manifest.version.{MANIFEST_VERSION}.schema.json\n"
        f"PackageIdentifier: {PACKAGE_ID}\n"
        f"PackageVersion: {version}\n"
        f"DefaultLocale: en-US\n"
        f"ManifestType: version\n"
        f"ManifestVersion: {MANIFEST_VERSION}\n"
    )

    locale_yaml = (
        f"# yaml-language-server: $schema=https://aka.ms/winget-manifest.defaultLocale.{MANIFEST_VERSION}.schema.json\n"
        f"PackageIdentifier: {PACKAGE_ID}\n"
        f"PackageVersion: {version}\n"
        f"PackageLocale: en-US\n"
        f"Publisher: Omacom\n"
        f"PublisherUrl: https://omarchy.org\n"
        f"PublisherSupportUrl: {REPO_URL}/issues\n"
        f"Author: Try Omarchy contributors\n"
        f"PackageName: Try Omarchy\n"
        f"PackageUrl: {HOMEPAGE_URL}\n"
        f"License: MIT\n"
        f"LicenseUrl: {REPO_URL}/blob/master/LICENSE\n"
        f"Copyright: Copyright (c) 2026 Try Omarchy contributors\n"
        f"ShortDescription: Run the full Omarchy Linux desktop in a window on Windows with no partitioning.\n"
        f"Description: |-\n"
        f"  Try Omarchy runs the full x86_64 Arch Linux Omarchy desktop inside a\n"
        f"  hardware-accelerated virtual machine on Windows 10 and 11, with persistent\n"
        f"  storage, clipboard and folder sharing, Windows Hello sudo, and one-command\n"
        f"  migration to a native Omarchy installation.\n"
        f"Moniker: try-omarchy\n"
        f"Tags:\n"
        f"- arch-linux\n"
        f"- hyprland\n"
        f"- linux\n"
        f"- omarchy\n"
        f"- qemu\n"
        f"- virtual-machine\n"
        f"ReleaseNotesUrl: {release_notes_url}\n"
        f"Documentations:\n"
        f"- DocumentLabel: User Guide\n"
        f"  DocumentUrl: {REPO_URL}/blob/master/docs/USER-GUIDE.md\n"
        f"ManifestType: defaultLocale\n"
        f"ManifestVersion: {MANIFEST_VERSION}\n"
    )

    installer_yaml = (
        f"# yaml-language-server: $schema=https://aka.ms/winget-manifest.installer.{MANIFEST_VERSION}.schema.json\n"
        f"PackageIdentifier: {PACKAGE_ID}\n"
        f"PackageVersion: {version}\n"
        f"Platform:\n"
        f"- Windows.Desktop\n"
        f"MinimumOSVersion: 10.0.19041.0\n"
        f"InstallerType: portable\n"
        f"Commands:\n"
        f"- try-omarchy\n"
        f"UpgradeBehavior: install\n"
        f"ReleaseDate: {release_date}\n"
        f"Installers:\n"
        f"- Architecture: x64\n"
        f"  InstallerUrl: {installer_url}\n"
        f"  InstallerSha256: {digest}\n"
        f"ManifestType: installer\n"
        f"ManifestVersion: {MANIFEST_VERSION}\n"
    )

    return {
        f"{PACKAGE_ID}.yaml": version_yaml,
        f"{PACKAGE_ID}.locale.en-US.yaml": locale_yaml,
        f"{PACKAGE_ID}.installer.yaml": installer_yaml,
    }


def write_manifests(output_root: pathlib.Path, tag: str, sha256: str, release_date: str) -> pathlib.Path:
    version = parse_version(tag)
    target = output_root / "manifests" / "o" / "Omacom" / "TryOmarchy" / version
    target.mkdir(parents=True, exist_ok=True)
    for filename, content in render_manifests(tag, sha256, release_date).items():
        (target / filename).write_text(content, encoding="utf-8", newline="\n")
    return target


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--tag", required=True, help="Published stable release tag, e.g. v1.0.0")
    digest_group = parser.add_mutually_exclusive_group(required=True)
    digest_group.add_argument("--sha256", help="SHA-256 hex digest of the published TryOmarchy.exe")
    digest_group.add_argument("--sha256-file", type=pathlib.Path, help="Path to TryOmarchy.exe.sha256")
    parser.add_argument(
        "--date",
        default=dt.date.today().isoformat(),
        help="Release date in YYYY-MM-DD format (defaults to today)",
    )
    parser.add_argument(
        "--output",
        type=pathlib.Path,
        required=True,
        help="Output root (e.g. a checkout of microsoft/winget-pkgs)",
    )
    args = parser.parse_args(argv)
    raw_sha = args.sha256 if args.sha256 is not None else args.sha256_file.read_text(encoding="utf-8")
    target = write_manifests(args.output, args.tag, raw_sha, args.date)
    print(target)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
