#!/usr/bin/env python3
"""Boot the factory image and prove instant provisioning works."""

from __future__ import annotations

import argparse
import base64
import ipaddress
import socket
import json
import os
import re
import selectors
import subprocess
import sys
import time
from pathlib import Path


SUCCESS = b"TRYOMARCHY_SMOKE:omarchy:instant-trial"

def guest_compat_revision() -> int:
    """The revision the guest build will stamp, from the newest guest patch.

    finalize-rootfs.sh sets this inside the guest source tree, which the release
    helper patches at build time, so the harness reads it from the patches rather
    than hardcoding a value that goes stale on every revision bump.
    """
    latest = 0
    patches = sorted((Path(__file__).resolve().parents[2] / "guest-build").glob("*.patch"))
    for patch in patches:
        for line in patch.read_text(encoding="utf-8", errors="ignore").splitlines():
            match = re.match(r"\+\s*compat_revision=(\d+)\s*$", line)
            if match:
                latest = int(match.group(1))
    return latest or 22


# Facts the built image must satisfy, checked from inside the booted guest
# and reported on the serial console as TRYOMARCHY_FACT:<name>:<value>.
FACT_CHECKS = {
    "icon-cache": "sudo gtk-update-icon-cache -f -t /usr/share/icons/hicolor >/dev/null 2>&1 && echo yes || echo no",
    "system-ownership": "test $(stat -c %u:%g /etc) = 0:0 && test $(stat -c %u:%g /usr/lib) = 0:0 && echo yes || echo no",
    "update-repository": "systemctl is-active try-omarchy-update-repository.service 2>/dev/null || true",
    "lock-pam": "test $(stat -c %U:%G:%a /etc/pam.d/omarchy-lock-password) = root:root:644 && pacman -Qo /etc/pam.d/omarchy-lock-password >/dev/null && cmp /etc/pam.d/omarchy-lock-password /usr/share/try-omarchy/omarchy-lock-password && echo yes || echo no",
    "runtime-package": "pacman -Q try-omarchy-runtime | cut -d ' ' -f2",
    "package-database": "sudo pacman -Dk >/dev/null 2>&1 && echo clean || echo inconsistent",
    "pacman-unlocked": "test ! -e /var/lib/pacman/db.lck && test ! -L /var/lib/pacman/db.lck && echo yes || echo no",
    "omarchy-version": "cat /usr/share/omarchy/version",
    "browser-policy": "test -d /etc/chromium/policies/managed && sudo test -f /etc/sudoers.d/omarchy-theme-browser && echo yes || echo no",
    "browser-theme-unprivileged": "sudo useradd -r -M -G wheel tryomarchy-policy-check && sudo -u tryomarchy-policy-check sudo -n /usr/bin/omarchy-theme-set-browser-policy 123abc >/dev/null && grep -q 123abc /etc/chromium/policies/managed/color.json && echo yes || echo no; sudo userdel tryomarchy-policy-check >/dev/null 2>&1",
    "browser-repair": "sudo rm /etc/sudoers.d/omarchy-theme-browser && sudo mv /etc/chromium/policies/managed /etc/chromium/policies/managed.before-test && sudo /usr/local/lib/try-omarchy/repair-browser-policy >/dev/null && sudo cmp /etc/sudoers.d/omarchy-theme-browser /usr/share/try-omarchy/omarchy-theme-browser && test -d /etc/chromium/policies/managed && echo yes || echo no",
    "media-tools": "command -v pamixer >/dev/null && command -v playerctl >/dev/null && echo yes || echo no",
    "clang": "command -v clang >/dev/null 2>&1 && echo present || echo missing",
    "yay": "pacman -Q yay >/dev/null 2>&1 && echo present || echo missing",
    "omarchy-nvim": "pacman -Q omarchy-nvim >/dev/null 2>&1 && echo present || echo missing",
    "nvim-config": "test -f ~/.config/nvim/init.lua && echo present || echo missing",
    "recorder": "pacman -Q gpu-screen-recorder >/dev/null 2>&1 && echo present || echo missing",
    "foreign": "pacman -Qmq 2>/dev/null | wc -l",
    "sshd": "systemctl is-active sshd 2>/dev/null || true",
    "quick-start-ssh": "k=$(mktemp -u) && ssh-keygen -q -t ed25519 -N '' -f $k && sudo sshd -T -h $k -C user=omarchy,host=h,addr=127.0.0.1 | grep -qix 'passwordauthentication no' && sudo sshd -T -h $k -C user=someone,host=h,addr=127.0.0.1 | grep -qix 'passwordauthentication yes' && echo yes || echo no",
    "omarchy-repo-signed": "grep -A2 '^\\[omarchy\\]' /etc/pacman.conf | grep -q TrustAll && echo no || echo yes",
    "input-group": "id -nG | tr ' ' '\\n' | grep -qx input && echo yes || echo no",
    "compat-version": "test \"$(cat /usr/share/try-omarchy/compat-version)\" = \"19:$(uname -r)\" && echo yes || echo no",
    "kernel-modules": "test -f /usr/lib/modules/$(uname -r)/modules.dep.bin && echo yes || echo no",
    "ready-service": "systemctl is-enabled try-omarchy-ready.service 2>/dev/null || true",
    "tun-device": "sudo modprobe tun && test -c /dev/net/tun && echo yes || echo no",
    "camera-device": "sudo modprobe v4l2loopback && test -c /dev/video42 && echo yes || echo no",
    "camera-service": "test \"$(readlink -f /etc/systemd/user/graphical-session.target.wants/omarchy-windows-camera-bridge.service)\" = /usr/lib/systemd/user/omarchy-windows-camera-bridge.service && echo yes || echo no",
    "audio-service": "test \"$(readlink -f /etc/systemd/user/graphical-session.target.wants/omarchy-windows-audio-bridge.service)\" = /usr/lib/systemd/user/omarchy-windows-audio-bridge.service && test -x /usr/local/bin/omarchy-windows-audio-bridge && echo yes || echo no",
    "audio-port-rule": "grep -Fq 'ATTR{name}==\"dev.tryomarchy.audio\"' /etc/udev/rules.d/70-try-omarchy-audio.rules && echo yes || echo no",
    "complete-modules": "test -f /usr/lib/modules/$(uname -r)/modules.order && test -f /usr/lib/modules/$(uname -r)/modules.builtin && test -f /usr/lib/modules/$(uname -r)/modules.builtin.modinfo && echo yes || echo no",
}
EXPECTED_FACTS = {
    "icon-cache": "yes",
    "system-ownership": "yes",
    "update-repository": "active",
    "runtime-package": "from build-spec.json",
    "package-database": "clean",
    "lock-pam": "yes",
    "pacman-unlocked": "yes",
    "omarchy-version": "from build-spec.json",
    "browser-policy": "yes",
    "media-tools": "yes",
    "browser-repair": "yes",
    "browser-theme-unprivileged": "yes",
    "clang": "present",
    "yay": "present",
    "omarchy-nvim": "present",
    "nvim-config": "present",
    "recorder": "present",
    "foreign": "0",
    "sshd": "inactive",
    "quick-start-ssh": "yes",
    "omarchy-repo-signed": "yes",
    "input-group": "no",
    "compat-version": "yes",
    "kernel-modules": "yes",
    "ready-service": "enabled",
    "tun-device": "yes",
    "camera-device": "yes",
    "camera-service": "yes",
    "audio-service": "yes",
    "audio-port-rule": "yes",
    "complete-modules": "yes",
}


def parse_facts(transcript: bytes) -> dict[str, str]:
    """Return the last real value printed for each smoke fact.

    The serial console echoes the command before its output and may attach
    terminal escape sequences to the first result, so matches can occur
    anywhere. Echoed printf placeholders are not results.
    """
    facts = {}
    for name, value in re.findall(
        r"TRYOMARCHY_FACT:([A-Za-z0-9-]+):([^\s\x1b'\"\\]+)(?=\s|\x1b|$)",
        transcript.decode("utf-8", errors="replace"),
    ):
        if "%" not in value:
            facts[name] = value
    return facts


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("artifacts", type=Path)
    parser.add_argument("--timeout", type=int, default=600)
    parser.add_argument("--package-update", action="store_true", help="also exercise pacman against current signed repositories in the disposable snapshot")
    parser.add_argument("--displays", type=int, choices=range(1, 17), help="also boot the graphical desktop and verify this many guest displays")
    parser.add_argument("--network-address", help="verify TCP and UDP forwarding through this host IPv4 address")
    parser.add_argument("--accel", choices=("kvm", "tcg"), default="kvm", help="use TCG for nested Windows runtime testing")
    parser.add_argument("--login-delay", type=float, help="wait for provisioning before the first serial login; TCG defaults to 60 seconds")
    parser.add_argument("--compat-revision", type=int, default=guest_compat_revision(), help="expected guest compatibility revision; defaults to the newest guest patch")
    parser.add_argument("--disk-image", type=Path, help="disposable test disk, for example an expanded QCOW2 overlay of the factory image")
    parser.add_argument("--disk-format", choices=("raw", "qcow2"), default="raw")
    parser.add_argument("--file-transfer-round-trip", action="store_true", help="exercise native Windows bridge file drops with the opt-in Windows test process")
    args = parser.parse_args()
    if args.file_transfer_round_trip and (not args.displays or args.compat_revision < 19):
        parser.error("file transfer round trip requires a graphical compatibility-19 guest")
    if not 1 <= args.compat_revision <= 999999:
        parser.error("compatibility revision is invalid")
    FACT_CHECKS["compat-version"] = f'test "$(cat /usr/share/try-omarchy/compat-version)" = "{args.compat_revision}:$(uname -r)" && echo yes || echo no'
    if args.compat_revision >= 20:
        FACT_CHECKS["vulkan-environment"] = "sh -c '. /usr/local/lib/try-omarchy/vulkan-env; test \"$VN_PERF\" = no_async_present && test \"$VK_LOADER_DISABLE_DYNAMIC_LIBRARY_UNLOADING\" = 1' && test -f /usr/share/uwsm/env.d/20-try-omarchy-vulkan && test -f /etc/profile.d/try-omarchy-vulkan.sh && echo yes || echo no"
        EXPECTED_FACTS["vulkan-environment"] = "yes"
    if args.compat_revision >= 19:
        FACT_CHECKS["file-transfer"] = "file-transfer --help >/dev/null 2>&1 && echo present || echo missing"
        EXPECTED_FACTS["file-transfer"] = "present"
        FACT_CHECKS["file-transfer-window"] = "test -x /usr/local/bin/file-transfer-window && desktop-file-validate /usr/share/applications/try-omarchy-file-transfers.desktop && python -c \"import gi; gi.require_version('Gtk', '4.0'); from gi.repository import Gtk, Gdk\" >/dev/null 2>&1 && echo present || echo missing"
        EXPECTED_FACTS["file-transfer-window"] = "present"
    if args.compat_revision >= 22:
        # Revision 22 restores the Neovim theme link the 4.0.3 factory builder
        # dropped from /etc/skel. omarchy-nvim ships lua/plugins/theme.lua as a
        # relative symlink to the active theme's generated neovim.lua, so new
        # accounts keep the Omarchy colorscheme and pacman -Qk stays clean.
        theme_link = "*/omarchy/current/theme/neovim.lua"
        FACT_CHECKS["nvim-theme-skel"] = (
            "if test -L /etc/skel/.config/nvim/lua/plugins/theme.lua; then "
            f"case \"$(readlink /etc/skel/.config/nvim/lua/plugins/theme.lua)\" in {theme_link}) echo yes;; *) echo no;; esac; "
            "else echo no; fi"
        )
        EXPECTED_FACTS["nvim-theme-skel"] = "yes"
        FACT_CHECKS["nvim-theme-user"] = (
            "if test -L ~/.config/nvim/lua/plugins/theme.lua; then "
            f"case \"$(readlink ~/.config/nvim/lua/plugins/theme.lua)\" in {theme_link}) echo yes;; *) echo no;; esac; "
            "else echo no; fi"
        )
        EXPECTED_FACTS["nvim-theme-user"] = "yes"
        FACT_CHECKS["omarchy-nvim-files"] = "sudo pacman -Qk omarchy-nvim >/dev/null 2>&1 && echo yes || echo no"
        EXPECTED_FACTS["omarchy-nvim-files"] = "yes"
    if args.compat_revision >= 85:
        # The image takes Arch packages from Omarchy's stable snapshot, with
        # the installed release's own template, and its first boot decided
        # that there was nothing to switch.
        FACT_CHECKS["snapshot-mirrorlist"] = (
            "cmp -s /etc/pacman.d/mirrorlist /usr/share/omarchy/default/pacman/mirrorlist-stable "
            "&& grep -qx 'Server = https://stable-mirror.omarchy.org/[$]repo/os/[$]arch' /etc/pacman.d/mirrorlist "
            "&& grep -q 'already names' /var/lib/try-omarchy/snapshot-switch "
            "&& test ! -e /var/lib/try-omarchy/snapshot-sync-pending && echo yes || echo no"
        )
        EXPECTED_FACTS["snapshot-mirrorlist"] = "yes"
    if args.compat_revision >= 68:
        # Omarchy 4.5's first-install VM step would turn off animations and
        # transparency for new users only; the image keeps the step inert so
        # new and updated disks look alike.
        FACT_CHECKS["vm-appearance-flags"] = (
            "ls ~/.local/state/omarchy/toggles/hypr 2>/dev/null | grep -cxE 'no-animations[.]lua|window-opaque[.]lua' || true"
        )
        EXPECTED_FACTS["vm-appearance-flags"] = "0"

    if args.compat_revision >= 78:
        FACT_CHECKS["folio-action"] = (
            "pacman -Q folio >/dev/null && ! pacman -Q nautilus >/dev/null 2>&1 "
            "&& ! pacman -Q nautilus-python >/dev/null 2>&1 "
            "&& test -x /usr/local/bin/open-in-windows "
            "&& jq -e '.actions[0].command == [\"open-in-windows\"]' "
            "/usr/share/folio/plugins/try-omarchy-open-in-windows/manifest.json >/dev/null && echo yes || echo no"
        )
        EXPECTED_FACTS["folio-action"] = "yes"
        FACT_CHECKS["chrome-default"] = (
            "test \"$(xdg-mime query default x-scheme-handler/https)\" = google-chrome.desktop "
            "&& grep -Fqx -- --enable-wayland-ime ~/.config/chrome-flags.conf "
            "&& test -d /etc/opt/chrome/policies/managed && echo yes || echo no"
        )
        EXPECTED_FACTS["chrome-default"] = "yes"
        FACT_CHECKS["ntsync"] = (
            "test -c /dev/ntsync && modprobe -qn ntsync && echo yes || echo no"
        )
        EXPECTED_FACTS["ntsync"] = "yes"
        FACT_CHECKS["critical-power-policy"] = (
            "pacman -Qq upower >/dev/null && busctl call org.freedesktop.UPower "
            "/org/freedesktop/UPower org.freedesktop.UPower GetCriticalAction "
            "| grep -qx 's \"Ignore\"' && echo yes || echo no"
        )
        EXPECTED_FACTS["critical-power-policy"] = "yes"

    if args.compat_revision >= 79:
        FACT_CHECKS["runtime-system-defaults"] = (
            "cmp /usr/share/omarchy/default/uwsm/env.d/10-omarchy /usr/share/uwsm/env.d/10-omarchy "
            "&& cmp /usr/share/omarchy/default/systemd/zram-generator.conf.d/90-omarchy.conf "
            "/usr/lib/systemd/zram-generator.conf.d/90-omarchy.conf "
            "&& read -r zram_bytes < /sys/block/zram0/disksize "
            "&& read -r _ memory_kib _ < /proc/meminfo "
            "&& expected_mib=$((memory_kib / 2048)) "
            "&& ((expected_mib = expected_mib < 8192 ? expected_mib : 8192)) "
            "&& ((zram_bytes / 1048576 == expected_mib)) && echo yes || echo no"
        )
        EXPECTED_FACTS["runtime-system-defaults"] = "yes"

    if args.compat_revision >= 88:
        FACT_CHECKS["privilege-policies"] = (
            "sudo test -f /etc/sudoers.d/omarchy-theme-splash "
            "&& sudo test -f /etc/sudoers.d/omarchy-chromium-claude "
            "&& sudo test -f /etc/sudoers.d/omarchy-sudo-no-lecture "
            "&& sudo visudo -c >/dev/null 2>&1 "
            "&& test -f /etc/tmpfiles.d/omarchy-chromium.conf "
            "&& cmp -s /usr/share/omarchy/default/polkit/org.omarchy.pkg-add-curated.policy "
            "/usr/share/polkit-1/actions/org.omarchy.pkg-add-curated.policy "
            "&& echo yes || echo no"
        )
        EXPECTED_FACTS["privilege-policies"] = "yes"
        FACT_CHECKS["splash-theme-unprivileged"] = (
            "sudo useradd -r -M -G wheel tryomarchy-splash-check "
            "&& sudo -u tryomarchy-splash-check sudo -n -l -l /usr/bin/omarchy-theme-set-splash-colors 1a1b26 c0caf5 a8cd76 f7768e 2>/dev/null | grep -q '!authenticate' "
            "&& sudo -u tryomarchy-splash-check sudo -n /usr/bin/omarchy-theme-set-splash-colors 1a1b26 c0caf5 a8cd76 f7768e >/dev/null "
            "&& grep -qx 'background=#1a1b26' /var/lib/omarchy/login/colors "
            "&& test -s /var/lib/omarchy/login/shutdown.png "
            "&& sudo -u tryomarchy-splash-check sudo -n -l -l /usr/bin/omarchy-install-chromium-claude 2>/dev/null | grep -q '!authenticate' "
            "&& echo yes || echo no; sudo userdel tryomarchy-splash-check >/dev/null 2>&1"
        )
        EXPECTED_FACTS["splash-theme-unprivileged"] = "yes"

    login_delay = args.login_delay if args.login_delay is not None else (60 if args.accel == "tcg" else 0)
    if login_delay < 0:
        parser.error("login delay must not be negative")
    network_ports = []
    if args.network_address:
        ipaddress.IPv4Address(args.network_address)
        for kind in (socket.SOCK_STREAM, socket.SOCK_DGRAM):
            with socket.socket(socket.AF_INET, kind) as probe:
                probe.bind((args.network_address, 0))
                network_ports.append(probe.getsockname()[1])
    if args.package_update and args.compat_revision >= 71:
        # A downgrade-capable upgrade, as omarchy refresh pacman runs it, must
        # find nothing to downgrade on the image's own repositories.
        FACT_CHECKS["downgrades"] = (
            "sudo pacman -Syy >/dev/null 2>&1; ig=$(/usr/local/lib/try-omarchy/pacman-layer ignore); "
            "if targets=$(sudo pacman -Suu --print --print-format '%n %v' ${ig:+--ignore \"$ig\"} 2>/tmp/tryomarchy-downgrades.log); then "
            "printf '%s\\n' \"$targets\" | while read -r name version; do "
            "installed=$(pacman -Q \"$name\" 2>/dev/null | cut -d' ' -f2); "
            "test -n \"$installed\" && test \"$(vercmp \"$version\" \"$installed\")\" -lt 0 && echo \"$name $installed -> $version\" >&2 && echo x; "
            "done | wc -l; else cat /tmp/tryomarchy-downgrades.log >&2; echo failed; fi"
        )
        EXPECTED_FACTS["downgrades"] = "0"
        # Omarchy's own refresh completes, keeps the local repository and the
        # kernel hold, and downgrades nothing. From revision 85 the guest is on
        # Omarchy's stable snapshot, so the refresh keeps that mirrorlist;
        # before, it put the image's Arch mirrors back.
        mirrors = ("cmp -s /etc/pacman.d/mirrorlist /usr/share/omarchy/default/pacman/mirrorlist-stable"
                   if args.compat_revision >= 85 else "! grep -q 'omarchy[.]org' /etc/pacman.d/mirrorlist")
        FACT_CHECKS["refresh-pacman"] = (
            "OMARCHY_PATH=/usr/share/omarchy omarchy-refresh-pacman >/tmp/tryomarchy-refresh-pacman.log 2>&1 "
            "&& grep -qx '\\[try-omarchy\\]' /etc/pacman.conf && grep -qx 'IgnorePkg = linux linux-headers' /etc/pacman.conf "
            f"&& {mirrors} && ! grep -q '\\] downgraded ' /var/log/pacman.log "
            "&& echo yes || { cat /tmp/tryomarchy-refresh-pacman.log >&2; echo no; }"
        )
        EXPECTED_FACTS["refresh-pacman"] = "yes"
    if args.package_update:
        FACT_CHECKS["package-update"] = "sudo pacman -Syu --noconfirm >/tmp/tryomarchy-package-update.log 2>&1 && echo yes || { cat /tmp/tryomarchy-package-update.log >&2; echo no; }"
        EXPECTED_FACTS["package-update"] = "yes"

    if args.accel == "kvm" and (not Path("/dev/kvm").exists() or not os.access("/dev/kvm", os.R_OK | os.W_OK)):
        raise SystemExit("release smoke test requires accessible /dev/kvm")

    spec = json.loads((args.artifacts / "build-spec.json").read_text(encoding="utf-8"))
    # The runtime package follows the pinned Omarchy version and the spec's
    # packageRelease, which goes up whenever its dependencies change.
    upstream = spec["upstream"]
    EXPECTED_FACTS["omarchy-version"] = upstream["version"]
    EXPECTED_FACTS["runtime-package"] = f"{upstream['version']}-{upstream.get('packageRelease', 1)}"
    cmdline = spec["runtime"]["kernelCommandLine"]
    cmdline = cmdline.replace("console=tty0 ", "").replace("console=hvc0", "console=ttyS0")
    cmdline += " tryomarchy.instant=1"
    cmdline += " systemd.unit=graphical.target tryomarchy.render=cpu" if args.displays else " systemd.unit=multi-user.target"
    if args.displays:
        FACT_CHECKS["guest-displays"] = ("export XDG_RUNTIME_DIR=/run/user/$(id -u); "
            "for attempt in $(seq 1 60); do instance=$(hyprctl -j instances 2>/dev/null | jq -r '.[0].instance // empty' 2>/dev/null); "
            "count=$(hyprctl -i \"$instance\" monitors -j 2>/dev/null | jq length 2>/dev/null); "
            f"test \"$count\" = {args.displays} && break; sleep 1; done; echo ${{count:-0}}")
        EXPECTED_FACTS["guest-displays"] = str(args.displays)
        if args.compat_revision >= 19 and not args.file_transfer_round_trip:
            FACT_CHECKS["transfer-window-visible"] = """export XDG_RUNTIME_DIR=/run/user/$(id -u);
instance=$(hyprctl -j instances | jq -r '.[0].instance // empty');
export HYPRLAND_INSTANCE_SIGNATURE="$instance";
export WAYLAND_DISPLAY=$(hyprctl -j instances | jq -r '.[0].wl_socket // empty');
export DBUS_SESSION_BUS_ADDRESS=unix:path=$XDG_RUNTIME_DIR/bus;
file-transfer-window >/tmp/tryomarchy-transfer-window.log 2>&1 & transfer_pid=$!;
result=no;
for attempt in $(seq 1 15); do
  if hyprctl clients -j 2>/dev/null | jq -e 'any(.[]; .class == "org.omarchy.FileTransfers")' >/dev/null 2>&1; then result=yes; break; fi;
  sleep 1;
done;
kill "$transfer_pid" 2>/dev/null || true;
wait "$transfer_pid" 2>/dev/null || true;
test "$result" = yes || cat /tmp/tryomarchy-transfer-window.log >&2;
echo "$result"
"""
            EXPECTED_FACTS["transfer-window-visible"] = "yes"


    if args.file_transfer_round_trip:
        transfer_check = r"""import hashlib, json, os, shutil, subprocess, sys, tempfile, time
from pathlib import Path
instance = json.loads(subprocess.check_output(['hyprctl', '-j', 'instances']))[0]
os.environ['HYPRLAND_INSTANCE_SIGNATURE'] = instance['instance']
os.environ['WAYLAND_DISPLAY'] = instance['wl_socket']
os.environ['DBUS_SESSION_BUS_ADDRESS'] = 'unix:path=' + os.environ['XDG_RUNTIME_DIR'] + '/bus'
expected = b'Try Omarchy verified file drop\n' * (1 << 20)
digest = hashlib.sha256(expected).hexdigest()
background = BACKGROUND_DROP
cache = Path(subprocess.check_output(['xdg-user-dir', 'DOWNLOAD'], text=True).strip()) if background else Path.home() / '.cache/try-omarchy-transfers'
assert shutil.disk_usage(Path.home()).free >= len(expected) * 2 + (1 << 30), 'Transfer smoke needs an expanded test disk with at least 1 GiB reserve'
deadline = time.monotonic() + 180
received = None
while time.monotonic() < deadline:
    for path in cache.glob('from-windows-世界*.txt' if background else 'received-*/from-windows-世界.txt'):
        if hashlib.sha256(path.read_bytes()).hexdigest() == digest:
            received = path
            break
    if received:
        break
    time.sleep(.25)
if not received:
    print(subprocess.getoutput('df -h ~'), file=sys.stderr, flush=True)
    print(subprocess.getoutput('journalctl --user -b --no-pager -n 100'), file=sys.stderr, flush=True)
    print(subprocess.getoutput('find ~/.cache/try-omarchy-transfers /run/user/$(id -u)/try-omarchy-clipboard -maxdepth 2 -type f'), file=sys.stderr, flush=True)
assert received, 'Windows file did not arrive intact'
clients = json.loads(subprocess.check_output(['hyprctl', 'clients', '-j']))
visible = any(client['class'] == 'org.omarchy.FileTransfers' for client in clients)
assert visible != background, 'unexpected guest transfer window state: ' + repr(clients)
assert subprocess.check_output(['wl-paste', '--no-newline']) == b'clipboard stays here', 'file drop replaced the guest clipboard'
with tempfile.TemporaryDirectory(prefix='tryomarchy-drag-') as temporary:
    source = Path(temporary) / 'from-omarchy-世界.txt'
    source.write_bytes(expected)
    subprocess.run(['file-transfer', 'drop-send', '--state', os.environ['XDG_RUNTIME_DIR'] + '/try-omarchy-clipboard'], input=(source.as_uri() + '\n').encode(), stdout=subprocess.PIPE, check=True, timeout=180)
    assert source.read_bytes() == expected, 'guest original changed'
assert received.read_bytes() == expected, 'received file changed'
print('yes')
"""
        transfer_check = transfer_check.replace("BACKGROUND_DROP", repr(args.compat_revision >= 28))
        encoded_transfer = base64.b64encode(transfer_check.encode()).decode()
        FACT_CHECKS["file-transfer-round-trip"] = ("export XDG_RUNTIME_DIR=/run/user/$(id -u); "
            f"printf %s {encoded_transfer} | base64 -d >/tmp/tryomarchy-transfer-check.py; "
            "python /tmp/tryomarchy-transfer-check.py")
        EXPECTED_FACTS["file-transfer-round-trip"] = "yes"


    command = [
        "qemu-system-x86_64",
        "-nodefaults",
        "-no-reboot",
        "-snapshot",
        "-accel",
        args.accel,
        "-machine",
        "q35",
        "-cpu",
        "host" if args.accel == "kvm" else "max",
        "-smp",
        "4",
        "-m",
        "4096",
        "-display",
        "none",
        "-monitor",
        "none",
        "-serial",
        "stdio",
        "-drive",
        f"file={args.disk_image or args.artifacts / 'rootfs.ext4'},format={args.disk_format},if=virtio",
        "-kernel",
        str(args.artifacts / "vmlinuz-linux"),
        "-initrd",
        str(args.artifacts / "initramfs-linux.img"),
        "-append",
        cmdline,
        "-device",
        "virtio-rng-pci",
        "-netdev",
        "user,id=net0" + (f",hostfwd=tcp:{args.network_address}:{network_ports[0]}-:18080,hostfwd=udp:{args.network_address}:{network_ports[1]}-:18081" if args.network_address else ""),
        "-device",
        "virtio-net-pci,netdev=net0",
    ]

    if args.displays:
        device = {"driver": "virtio-gpu-pci", "max_outputs": args.displays,
                  "outputs": [{"name": f"Omarchy {index + 1}", "xres": 1280, "yres": 720} for index in range(args.displays)]}
        command.extend(["-device", json.dumps(device)])

    process = subprocess.Popen(
        command,
        stdin=subprocess.PIPE,
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
        bufsize=0,
    )
    assert process.stdin is not None and process.stdout is not None
    selector = selectors.DefaultSelector()
    selector.register(process.stdout, selectors.EVENT_READ)
    deadline = time.monotonic() + args.timeout
    transcript = bytearray()
    login_attempts = 0
    sent_command = False
    network_checked = False
    password_sent_at: float | None = None
    password_offset = 0
    last_login_prompt = -1
    pending_login_at = None
    last_password_prompt = -1

    try:
        while time.monotonic() < deadline:
            if process.poll() is not None:
                break
            events = selector.select(timeout=1)
            for key, _ in events:
                data = os.read(key.fileobj.fileno(), 65536)
                if not data:
                    continue
                sys.stdout.buffer.write(data)
                sys.stdout.buffer.flush()
                transcript.extend(data)
                if len(transcript) > 1_000_000:
                    del transcript[:-500_000]

                if args.network_address and not network_checked and b"TRYOMARCHY_NETWORK_READY\r\n" in transcript:
                    for kind, port in zip((socket.SOCK_STREAM, socket.SOCK_DGRAM), network_ports):
                        with socket.socket(socket.AF_INET, kind) as client:
                            client.settimeout(10)
                            client.connect((args.network_address, port))
                            payload = b"try-omarchy-forward-" + os.urandom(16)
                            client.sendall(payload)
                            if client.recv(4096) != payload:
                                raise RuntimeError("forwarded service returned different data")
                    network_checked = True
                    process.stdin.write(b"network-complete\n")
                    process.stdin.flush()
                    print("ok - guest TCP and UDP forwarding through " + args.network_address)

                if SUCCESS in transcript:
                    process.wait(timeout=90)
                    facts = parse_facts(bytes(transcript))
                    wrong = {name: (facts.get(name), want) for name, want in EXPECTED_FACTS.items() if facts.get(name) != want}
                    if wrong:
                        raise SystemExit(f"instant guest booted but the image facts are wrong: {wrong}")
                    if args.network_address and not network_checked:
                        raise SystemExit("network forwarding was not exercised")
                    print("ok - instant guest reached a usable trial account")
                    print("ok - image facts: " + ", ".join(f"{k}={facts[k]}" for k in sorted(facts)))
                    return

                login_prompt = transcript.rfind(b"login:")
                if login_prompt > last_login_prompt and login_attempts < 3:
                    pending_login_at = time.monotonic() + (login_delay if login_attempts == 0 else 30)
                    last_login_prompt = login_prompt

                password_prompt = transcript.rfind(b"Password:")
                if password_prompt > last_password_prompt:
                    process.stdin.write(b"omarchy\n")
                    process.stdin.flush()
                    password_sent_at = time.monotonic()
                    password_offset = len(transcript)
                    last_password_prompt = password_prompt

                if password_sent_at is not None and b"Login incorrect" in transcript[password_offset:]:
                    password_sent_at = None

            if pending_login_at is not None and time.monotonic() >= pending_login_at:
                process.stdin.write(b"omarchy\n")
                process.stdin.flush()
                login_attempts += 1
                pending_login_at = None

            if (
                password_sent_at is not None
                and b"targetuser=omarchy;" in transcript[password_offset:]
                and not sent_command
                and time.monotonic() - password_sent_at >= 3
            ):
                checks = "; ".join(
                    f"printf 'TRYOMARCHY_FACT:{name}:%s\\n' \"$({command})\"" for name, command in FACT_CHECKS.items()
                )
                if args.network_address:
                    server = """import socket, threading, time
ready = []
def echo(kind, port):
    s = socket.socket(socket.AF_INET, kind)
    s.bind(('0.0.0.0', port))
    if kind == socket.SOCK_STREAM:
        s.listen(1)
    ready.append(port)
    if kind == socket.SOCK_STREAM:
        c, _ = s.accept()
        with c:
            c.sendall(c.recv(4096))
    else:
        data, peer = s.recvfrom(4096)
        s.sendto(data, peer)
    s.close()
for kind, port in ((socket.SOCK_STREAM, 18080), (socket.SOCK_DGRAM, 18081)):
    threading.Thread(target=echo, args=(kind, port), daemon=True).start()
while len(ready) != 2:
    time.sleep(.05)
print('TRYOMARCHY_NETWORK_READY', flush=True)
time.sleep(60)
"""
                    encoded = base64.b64encode(server.encode()).decode()
                    checks = f"printf %s {encoded} | base64 -d >/tmp/network-smoke.py; python /tmp/network-smoke.py & read -r network_result; " + checks
                process.stdin.write(
                    (checks + "; ").encode()
                    + b"printf 'TRYOMARCHY_SMOKE:%s:%s\\n' \"$(id -un)\" "
                    b"\"$(cat /var/lib/try-omarchy/provision-mode 2>/dev/null)\"; "
                    b"sudo systemctl poweroff\n"
                )
                process.stdin.flush()
                sent_command = True
    finally:
        if process.poll() is None:
            process.terminate()
            try:
                process.wait(timeout=10)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait()

    tail = bytes(transcript[-8000:]).decode("utf-8", errors="replace")
    raise SystemExit(f"instant guest smoke test failed\n\n{tail}")


if __name__ == "__main__":
    main()
