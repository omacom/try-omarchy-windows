#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 1 ]]; then
    echo "usage: $0 OUTPUT_DIRECTORY" >&2
    exit 2
fi

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
recipe="$repo_root/runtime-build"
lock="$recipe/sources.lock.json"
output=$(mkdir -p "$1" && cd "$1" && pwd)
temp_root=${RUNNER_TEMP:-/tmp}
if command -v cygpath >/dev/null 2>&1; then
    temp_root=$(cygpath -u "$temp_root")
fi
if [[ -n "${RUNTIME_BUILD_WORK_DIR:-}" ]]; then
    work=$RUNTIME_BUILD_WORK_DIR
    if command -v cygpath >/dev/null 2>&1; then
        work=$(cygpath -u "$work")
    fi
    while [[ "$work" != "/" && "$work" == */ ]]; do
        work=${work%/}
    done
    mkdir -p "$(dirname "$work")"
    if ! mkdir "$work"; then
        echo "RUNTIME_BUILD_WORK_DIR already exists or cannot be created: $work" >&2
        exit 1
    fi
    work=$(cd "$work" && pwd)
else
    work=$(mktemp -d "$temp_root/try-omarchy-runtime.XXXXXX")
fi
trap 'chmod -R u+w "$work" 2>/dev/null || true; rm -rf -- "$work"' EXIT

python "$recipe/validate-lock.py" "$lock"
pacman -Q mingw-w64-ucrt-x86_64-SDL2 >/dev/null || {
    echo "Install native SDL2 with runtime-build/install-sdl2.sh" >&2
    exit 1
}

lock_value() {
    python - "$lock" "$1" "$2" <<'PY'
import json
import sys

with open(sys.argv[1], encoding="utf-8") as source:
    value = json.load(source)
print(value[sys.argv[2]][sys.argv[3]])
PY
}

source_date_epoch=$(python - "$lock" <<'PY'
import json
import sys

with open(sys.argv[1], encoding="utf-8") as source:
    print(json.load(source)["sourceDateEpoch"])
PY
)
# Native Windows Python writes CRLF even under MSYS2. Command substitution and
# read strip LF but can retain CR, which corrupts hashes and environment values.
source_date_epoch=${source_date_epoch%$'\r'}
export SOURCE_DATE_EPOCH="$source_date_epoch"
export TZ=UTC
export LC_ALL=C

clone_locked() {
    local name=$1
    local destination=$2
    local repository commit base
    repository=$(lock_value "$name" repository)
    commit=$(lock_value "$name" commit)
    base=$(lock_value "$name" baseCommit)
    repository=${repository%$'\r'}
    commit=${commit%$'\r'}
    base=${base%$'\r'}

    git init --quiet "$destination"
    git -C "$destination" remote add origin "$repository"
    git -C "$destination" fetch --quiet --depth=256 origin "$commit" "$base"
    git -C "$destination" checkout --quiet --detach "$commit"
    [[ $(git -C "$destination" rev-parse HEAD) == "$commit" ]]
    git -C "$destination" merge-base --is-ancestor "$base" "$commit" || {
        echo "$name commit is not based on its locked upstream commit" >&2
        exit 1
    }
}

apply_locked_patches() {
    local name=$1
    local destination=$2
    local relative digest
    while IFS=$'\t' read -r relative digest; do
        relative=${relative%$'\r'}
        digest=${digest%$'\r'}
        [[ -n "$relative" ]] || continue
        printf '%s  %s\n' "$digest" "$recipe/$relative" | sha256sum -c --quiet -
        git -C "$destination" apply --index "$recipe/$relative"
        echo "Applied $relative to $name"
    done < <(python - "$lock" "$name" <<'PATCHES'
import json
import sys

with open(sys.argv[1], encoding="utf-8") as source:
    component = json.load(source)[sys.argv[2]]
for entry in component.get("patches", []):
    print(f"{entry['file']}\t{entry['sha256']}")
PATCHES
)
}

qemu_source="$work/qemu"
virgl_source="$work/virglrenderer"
clone_locked qemu "$qemu_source"
clone_locked virglrenderer "$virgl_source"
# Match QEMU's release process. Top-level ROM sources are included, and EDK2's
# direct dependencies are included separately. QEMU explicitly avoids a fully
# recursive EDK2 checkout because those dependencies do not use submodules of
# submodules; recursing downloads large unrelated trees such as pyca and krb5.
git -C "$qemu_source" submodule update --init --depth=1
git -C "$qemu_source/roms/edk2" submodule update --init --depth=1
apply_locked_patches qemu "$qemu_source"
apply_locked_patches virglrenderer "$virgl_source"
python "$recipe/test-win32-handles.py" "$virgl_source"
python "$recipe/test-host-memory.py" "$virgl_source"
python "$recipe/test-image-capabilities.py" "$virgl_source"
python "$recipe/test-buffer-upload.py" "$virgl_source"
python "$recipe/test-image-pitch.py" "$virgl_source"
python "$recipe/test-bgra-swap.py" "$virgl_source"
python "$recipe/test-ssbo-glsl430.py" "$virgl_source"
python "$recipe/test-venus-worker-destroy.py" "$virgl_source"
python "$recipe/test-usb-port.py" "$qemu_source/hw/usb/host-libusb.c"
python "$recipe/test-socket-close.py" "$qemu_source/util/oslib-win32.c"
python "$recipe/test-fd-setsize.py" "$qemu_source"
python "$recipe/test-file-drop.py" "$qemu_source/ui/sdl2.c"
python "$recipe/test-windows-share.py" "$qemu_source/hw/9pfs/9p-util-win32.c"
python "$recipe/test-sdl-scanout.py" "$qemu_source/ui/sdl2-gl.c"
python "$recipe/test-launcher-powerdown.py" "$qemu_source"
python "$recipe/test-sdl-input.py" "$qemu_source/ui/sdl2.c"
python "$recipe/test-whpx-cpu-model.py" "$qemu_source"
python "$recipe/test-sdl-keyboard-hook.py" "$qemu_source"
python "$recipe/test-sdl-scroll.py" "$qemu_source"
python "$recipe/test-virtio-scroll.py" "$qemu_source"
python "$recipe/test-sdl-cursor.py" "$qemu_source"
python "$recipe/test-sdl-mouse-grab.py" "$qemu_source"
python "$recipe/test-sdl-held-window.py" "$qemu_source"
python "$recipe/test-sdl-fullscreen-window.py" "$qemu_source"
python "$recipe/test-sdl-hotkey-modifiers.py" "$qemu_source"
python "$recipe/test-sdl-context.py" "$qemu_source/ui/sdl2.c"
python "$recipe/test-sdl-audio.py" "$qemu_source/audio/sdlaudio.c"
python "$recipe/test-sdl-capture.py" "$qemu_source"
python "$recipe/test-sdl-playback.py" "$qemu_source/audio/sdlaudio.c"
python "$recipe/test-sdl-endpoint.py" "$qemu_source/audio/sdlaudio.c"
python "$recipe/test-windows-pinch.py"
python "$qemu_source/scripts/qapi-gen.py" -o "$work/qapi-validation" -b "$qemu_source/qapi/qapi-schema.json"

qemu_ccache_args=()
if [[ -n "${CCACHE_DIR:-}" ]] && command -v ccache >/dev/null 2>&1; then
    if command -v cygpath >/dev/null 2>&1; then
        CCACHE_DIR=$(cygpath -u "$CCACHE_DIR")
    fi
    mkdir -p "$CCACHE_DIR"
    export CCACHE_DIR
    export CCACHE_BASEDIR="$work"
    ccache --zero-stats >/dev/null 2>&1 || true
    # QEMU's configure writes explicit compiler entries into Meson's machine
    # file, bypassing Meson's automatic ccache detection unless wrapped here.
    qemu_ccache_args=(--cc="ccache cc" --cxx="ccache c++")
fi

virgl_build="$work/virgl-build"
meson setup "$virgl_build" "$virgl_source" \
    --buildtype=release \
    --prefix=/ucrt64 \
    -Dvenus=true \
    -Dvideo=true \
    -Dtests=false
meson compile -C "$virgl_build"
meson install -C "$virgl_build"

qemu_build="$work/qemu-build"
mkdir -p "$qemu_build"
(
    cd "$qemu_build"
    "$qemu_source/configure" \
        --target-list=x86_64-softmmu \
        --prefix=/ucrt64 \
        --enable-whpx \
        --enable-opengl \
        --enable-virglrenderer \
        --enable-slirp \
        --enable-libusb \
        --disable-debug-info \
        --disable-docs \
        --disable-plugins \
        ${qemu_ccache_args[@]+"${qemu_ccache_args[@]}"}
)
meson compile -C "$qemu_build"
if [[ -n "${CCACHE_DIR:-}" ]] && command -v ccache >/dev/null 2>&1; then
    ccache --show-stats || true
fi

stage="$work/install"
DESTDIR="$stage" meson install -C "$qemu_build"
installed_windowless=$(find "$stage" -type f -name qemu-system-x86_64w.exe -print -quit)
[[ -n "$installed_windowless" ]] || {
    echo "QEMU install did not produce qemu-system-x86_64w.exe" >&2
    exit 1
}
installed_bin=$(dirname "$installed_windowless")
installed_firmware=$(find "$stage" -type f -name bios-256k.bin -print -quit)
[[ -n "$installed_firmware" ]] || {
    echo "QEMU install did not produce bios-256k.bin" >&2
    exit 1
}
installed_share=$(dirname "$installed_firmware")
runtime="$work/runtime"
mkdir -p "$runtime/bin/share" "$runtime/LICENSES/qemu" \
    "$runtime/LICENSES/virglrenderer" "$runtime/LICENSES/msys2" \
    "$runtime/provenance"

for binary in qemu-system-x86_64.exe qemu-system-x86_64w.exe qemu-img.exe; do
    [[ -f "$installed_bin/$binary" ]] || {
        echo "QEMU install did not produce $binary" >&2
        exit 1
    }
    cp "$installed_bin/$binary" "$runtime/bin/"
    strip --strip-unneeded "$runtime/bin/$binary"
done
[[ -d "$installed_share" ]] || {
    echo "QEMU install did not produce its firmware directory" >&2
    exit 1
}
# Copy only the x86_64 SeaBIOS, direct-kernel, VGA, virtio, and keymap assets
# used by Try Omarchy instead of hundreds of megabytes of non-x86/EDK2 images.
for fw in bios-256k.bin bios.bin linuxboot_dma.bin vgabios-virtio.bin vgabios-stdvga.bin vgabios.bin; do
    [[ -f "$installed_share/$fw" ]] || {
        echo "QEMU install did not produce required firmware $fw" >&2
        exit 1
    }
    cp "$installed_share/$fw" "$runtime/bin/share/"
done
for fw in bios-microvm.bin qboot.rom kvmvapic.bin multiboot_dma.bin pvh.bin \
    vgabios-bochs-display.bin vgabios-ramfb.bin efi-virtio.rom pxe-virtio.rom; do
    if [[ -f "$installed_share/$fw" ]]; then
        cp "$installed_share/$fw" "$runtime/bin/share/"
    fi
done
if [[ -d "$installed_share/keymaps" ]]; then
    cp -R "$installed_share/keymaps" "$runtime/bin/share/keymaps"
fi
cp /ucrt64/bin/libvirglrenderer-1.dll "$runtime/bin/"
strip --strip-debug "$runtime/bin/libvirglrenderer-1.dll"

echo "Collecting runtime DLLs"
"$recipe/collect-dlls.sh" "$runtime/bin" "$runtime/provenance/dll-sources.txt"

for license in COPYING COPYING.LIB LICENSE; do
    [[ -f "$qemu_source/$license" ]] || {
        echo "QEMU source is missing $license" >&2
        exit 1
    }
    cp "$qemu_source/$license" "$runtime/LICENSES/qemu/$license"
done
[[ -f "$virgl_source/COPYING" ]] || {
    echo "virglrenderer source is missing COPYING" >&2
    exit 1
}
cp "$virgl_source/COPYING" "$runtime/LICENSES/virglrenderer/COPYING"
echo "Collected project licenses"

used_packages="$runtime/provenance/msys2-packages.txt"
: >"$used_packages"
while IFS= read -r source_path; do
    [[ -n "$source_path" ]] || continue
    owner=$(pacman -Qoq "$source_path" 2>/dev/null || true)
    if [[ -z "$owner" || "$owner" == *$'\n'* ]]; then
        echo "Could not resolve one package owner for $source_path" >&2
        exit 1
    fi
    package_line=$(pacman -Q "$owner" 2>/dev/null || true)
    if [[ -z "$package_line" ]]; then
        echo "Could not read the package version for $owner" >&2
        exit 1
    fi
    printf '%s\n' "$package_line" >>"$used_packages"
done <"$runtime/provenance/dll-sources.txt"
sort -u -o "$used_packages" "$used_packages"

echo "Collecting dependency licenses"
while read -r package _version; do
    license_root="$runtime/LICENSES/msys2/$package"
    while IFS= read -r license_path; do
        [[ -f "$license_path" ]] || continue
        relative=${license_path#*/share/licenses/}
        mkdir -p "$license_root/$(dirname "$relative")"
        cp "$license_path" "$license_root/$relative"
    done < <(pacman -Qql "$package" | grep '/share/licenses/' || true)
done <"$used_packages"
echo "Collected licenses for $(wc -l <"$used_packages") runtime packages"

cp "$lock" "$runtime/provenance/sources.lock.json"
if [[ -d "$recipe/patches" ]]; then
    mkdir -p "$runtime/provenance/patches"
    cp -R "$recipe/patches/." "$runtime/provenance/patches/"
fi
pacman -Q | sort >"$runtime/provenance/build-environment-packages.txt"
cat >"$runtime/README.txt" <<'EOF'
WINQ-EMU runtime for Try Omarchy

This portable runtime contains the patched QEMU and virglrenderer components
used by Try Omarchy. Exact source commits, binary hashes, dependency versions,
and licenses are included under provenance and LICENSES.

The corresponding source archive is published beside this runtime artifact.
EOF

source_bundle="$work/source"
echo "Preparing corresponding source"
mkdir -p "$source_bundle/qemu" "$source_bundle/virglrenderer" \
    "$source_bundle/build-recipe"
tar -C "$qemu_source" --exclude=.git --exclude='*/.git' -cf - . | \
    tar -C "$source_bundle/qemu" -xf -
tar -C "$virgl_source" --exclude=.git --exclude='*/.git' -cf - . | \
    tar -C "$source_bundle/virglrenderer" -xf -
cp "$recipe"/*.py "$recipe"/*.sh "$recipe"/*.json "$recipe"/*.txt "$recipe"/*.c \
    "$source_bundle/build-recipe/"
if [[ -d "$recipe/patches" ]]; then
    cp -R "$recipe/patches" "$source_bundle/build-recipe/patches"
fi

manifest="$runtime/provenance/runtime-manifest.json"
echo "Creating runtime archives"
python "$recipe/manifest.py" "$runtime" "$lock" "$used_packages" "$manifest"
runtime_zip="$output/winq-emu-alpha10-portable.zip"
source_zip="$output/winq-emu-alpha10-source.zip"
python "$recipe/archive.py" "$runtime" "$runtime_zip" --epoch "$source_date_epoch"
python "$recipe/archive.py" "$source_bundle" "$source_zip" --epoch "$source_date_epoch"
(
    cd "$output"
    sha256sum "$(basename "$runtime_zip")" "$(basename "$source_zip")" >SHA256SUMS
)

mkdir -p "$output/smoke"
for binary in qemu-system-x86_64.exe qemu-system-x86_64w.exe qemu-img.exe; do
    cp "$runtime/bin/$binary" "$output/smoke/"
done
cp "$runtime/bin"/*.dll "$output/smoke/"
cp -R "$runtime/bin/share" "$output/smoke/"
python "$recipe/verify.py" "$output"
echo "Built $(du -h "$runtime_zip" | cut -f1) runtime and $(du -h "$source_zip" | cut -f1) source archive"
