#!/usr/bin/env bash
set -euo pipefail

# Use the native SDL2 from r28. The MSYS2 SDL2 virtual package now resolves
# to an SDL3 compatibility layer, which fails to start in the portable VM.
package=mingw-w64-ucrt-x86_64-SDL2
version=2.32.10-1
if [[ $(pacman -Q "$package" 2>/dev/null || true) == "$package $version" ]]; then
    exit 0
fi

work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
archive="$package-$version-any.pkg.tar.zst"
mirror=https://repo.msys2.org/mingw/ucrt64
curl -fsSL "$mirror/$archive" -o "$work/$archive"
curl -fsSL "$mirror/$archive.sig" -o "$work/$archive.sig"
printf '%s  %s\n' 9e77124b14bedaafbfb44ac26e5fb43890184db23292cebf2251b2178fad6693 "$work/$archive" | sha256sum -c
pacman-key --verify "$work/$archive.sig" "$work/$archive"
pacman -U --noconfirm "$work/$archive"
