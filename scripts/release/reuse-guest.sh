#!/usr/bin/env bash
# Take the guest files of an earlier release for a release that changes no
# guest input: a launcher or runtime fix. The guest image is rebuilt from
# Omarchy's package repositories, so building it again would hand every user
# new boot files, and newer packages, for a release that never touched them.
#
# The files come from the earlier release and must match the SHA256SUMS that
# release's signed launcher pins (app/testdata/SHA256SUMS.TAG). The runtime
# archives and the importer are left out: prepare-assets.sh and the workflow
# add this release's own.

set -euo pipefail

repo_root=$(cd "$(dirname "$0")/../.." && pwd)
tag=${1:-}
output=${2:-}
if [[ -z $tag || -z $output ]]; then
  echo "Usage: $0 TAG ARTIFACT_DIR" >&2
  exit 2
fi
[[ $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[a-z0-9.]+)?$ ]] || {
  echo "Invalid release tag: $tag" >&2
  exit 2
}
fixture="$repo_root/app/testdata/SHA256SUMS.$tag"
[[ -f $fixture ]] || { echo "No committed manifest pin for $tag" >&2; exit 1; }

# The guest is built from guest-build alone. Its runtime lock only names the
# archives prepare-assets.sh adds next to the guest.
if ! git -C "$repo_root" rev-parse --quiet --verify "refs/tags/$tag^{commit}" >/dev/null; then
  git -C "$repo_root" fetch --quiet --depth=1 origin "refs/tags/$tag:refs/tags/$tag"
fi
if ! git -C "$repo_root" diff --quiet "refs/tags/$tag" HEAD -- \
    guest-build ':(exclude)guest-build/runtime.lock.json'; then
  echo "The guest inputs changed since $tag, so its guest cannot be reused. Build the guest instead:" >&2
  git -C "$repo_root" diff --stat "refs/tags/$tag" HEAD -- \
    guest-build ':(exclude)guest-build/runtime.lock.json' >&2
  exit 1
fi

# What the release workflow publishes for the guest, and the unpacked image
# its smoke tests boot.
guest_files=(
  build-spec.json
  guest-manifest.json
  initramfs-linux.img
  LICENSE.omarchy
  packages.lock.txt
  provenance.json
  rootfs.ext4.zst
  vmlinuz-linux
)
readarray -t not_guest < <(python3 - "$repo_root/guest-build/runtime.lock.json" <<'PY'
import json
import pathlib
import sys

lock = json.loads(pathlib.Path(sys.argv[1]).read_text(encoding="utf-8"))
for role in ("runtime", "source"):
    print(lock[role]["filename"])
print("try-omarchy-import.pyz")
print("try-omarchy-import.sh")
PY
)

mkdir -p "$output"
[[ -z $(ls -A "$output") ]] || { echo "$output is not empty" >&2; exit 1; }

# Every line of the pinned manifest is a guest file, the unpacked image, or
# one of the files this release replaces. Anything else is a file this script
# does not know how to carry over.
: >"$output/SHA256SUMS"
declare -A pinned=()
while IFS= read -r line; do
  [[ $line =~ ^([0-9a-f]{64})\ \ ([A-Za-z0-9._-]+)$ ]] || {
    echo "Invalid line in the $tag manifest: $line" >&2
    exit 1
  }
  digest=${BASH_REMATCH[1]}
  name=${BASH_REMATCH[2]}
  [[ -z ${pinned[$name]:-} ]] || { echo "$name is listed twice in the $tag manifest" >&2; exit 1; }
  pinned[$name]=$digest
  kind=unknown
  [[ $name == rootfs.ext4 ]] && kind=guest
  for known in "${guest_files[@]}"; do
    [[ $name == "$known" ]] && kind=guest
  done
  for known in "${not_guest[@]}"; do
    [[ $name == "${known%$'\r'}" ]] && kind=replaced
  done
  case $kind in
    guest) printf '%s  %s\n' "$digest" "$name" >>"$output/SHA256SUMS" ;;
    replaced) ;;
    *) echo "The $tag manifest lists $name, which this script does not know" >&2; exit 1 ;;
  esac
done <"$fixture"
for name in rootfs.ext4 "${guest_files[@]}"; do
  [[ -n ${pinned[$name]:-} ]] || { echo "The $tag manifest has no $name" >&2; exit 1; }
done

if [[ -n ${TRYOMARCHY_REUSE_GUEST_DIR:-} ]]; then
  # A local copy of the release's files, for tests and for a retry without
  # the download. They are checked against the pinned manifest all the same.
  for name in "${guest_files[@]}"; do
    cp -- "$TRYOMARCHY_REUSE_GUEST_DIR/$name" "$output/$name"
  done
else
  patterns=()
  for name in "${guest_files[@]}"; do
    patterns+=(--pattern "$name")
  done
  (cd "$repo_root" && gh release download "$tag" --dir "$output" "${patterns[@]}")
fi
zstd --decompress --quiet --keep "$output/rootfs.ext4.zst" -o "$output/rootfs.ext4"

(
  cd "$output"
  sha256sum --check --strict SHA256SUMS
)
echo "Reusing the $tag guest: $(wc -l <"$output/SHA256SUMS") files match its pinned manifest"
