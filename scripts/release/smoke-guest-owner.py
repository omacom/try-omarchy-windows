#!/usr/bin/env python3
"""Boot the factory image and prove the first-boot account form works.

This is the "My own username and password" first boot: no quick start. The
test waits for Omarchy's setup form to draw, answers it through the keyboard,
then signs in on the serial console as the new account and checks that setup
finished and the desktop session started without another login.
"""

from __future__ import annotations

import argparse
import importlib.util
import json
import os
import selectors
import socket
import subprocess
import sys
import tempfile
import time
from collections import Counter
from pathlib import Path

USERNAME = "tester"
PASSWORD = "hunter22"
SHELL_MARKER = b"TRYOMARCHY_OWNER_SHELL_READY"
DONE_MARKER = b"TRYOMARCHY_OWNER_DONE"

# The form on a first boot with no answers supplied: the greeter, language,
# keyboard layout and time zone (each accepted as offered), then the account,
# its password twice, and the summary. A change upstream fails the facts below.
FORM_STEPS: list[tuple[str, list[str]]] = [
    ("start setup", ["ret"]),
    ("language", ["ret"]),
    ("keyboard layout", ["ret"]),
    ("time zone", ["ret"]),
    ("username", [*USERNAME, "ret"]),
    ("password", [*PASSWORD, "ret"]),
    ("password again", [*PASSWORD, "ret"]),
    ("summary", ["ret"]),
]

FACT_CHECKS = {
    "user": "id -un",
    "setup-finished": "test ! -e /var/lib/omarchy/provisioning/pending && echo yes || echo no",
    "kmscon": "pacman -Q kmscon >/dev/null 2>&1 && echo present || echo missing",
    "sddm-autologin": f"grep -qx User={USERNAME} /etc/sddm.conf.d/autologin.conf && echo yes || echo no",
    # A session on the seat belongs to the display manager's autologin; the
    # serial login this check runs in has no seat.
    "desktop-session": (
        "for attempt in $(seq 90); do "
        f"loginctl list-sessions --no-legend | awk '$3 == \"{USERNAME}\" && $4 == \"seat0\" {{ found = 1 }} END {{ exit !found }}' && break; "
        "sleep 2; done; "
        f"loginctl list-sessions --no-legend | awk '$3 == \"{USERNAME}\" && $4 == \"seat0\" {{ found = 1 }} END {{ print found ? \"yes\" : \"no\" }}'"
    ),
    # The desktop itself: Hyprland answers and the shell has mapped its
    # wallpaper and bar layers, the same layers the launcher waits for.
    "desktop-shell": (
        "for attempt in $(seq 60); do "
        "layers=$(hyprctl -i 0 layers 2>/dev/null); "
        "echo \"$layers\" | grep -q omarchy-background && echo \"$layers\" | grep -q omarchy-bar && break; "
        "sleep 2; done; "
        "echo \"$layers\" | grep -q omarchy-background && echo \"$layers\" | grep -q omarchy-bar && echo yes || echo no"
    ),
}
EXPECTED_FACTS = {
    "user": USERNAME,
    "setup-finished": "yes",
    "kmscon": "present",
    "sddm-autologin": "yes",
    "desktop-session": "yes",
    "desktop-shell": "yes",
}


def load_parse_facts():
    spec = importlib.util.spec_from_file_location("smoke_guest", Path(__file__).with_name("smoke-guest.py"))
    assert spec is not None and spec.loader is not None
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module.parse_facts


def drawn_fraction(ppm: bytes) -> float:
    """How much of a screen dump differs from its most common colour.

    An empty console is one colour; the form's logo alone covers a few percent.
    """
    fields: list[bytes] = []
    offset = 0
    while len(fields) < 4:
        end = offset
        while ppm[end:end + 1] not in (b" ", b"\n", b"\t", b""):
            end += 1
        if end == offset:
            raise ValueError("truncated screen dump")
        fields.append(ppm[offset:end])
        offset = end + 1
    if fields[0] != b"P6" or fields[3] != b"255":
        raise ValueError("unexpected screen dump format")
    width, height = int(fields[1]), int(fields[2])
    pixels = ppm[offset:offset + width * height * 3]
    if len(pixels) != width * height * 3:
        raise ValueError("truncated screen dump")
    # Every fourth pixel of every fourth row is plenty and keeps this quick.
    samples = Counter(
        pixels[index:index + 3]
        for row in range(0, height, 4)
        for index in range(row * width * 3, (row + 1) * width * 3, 12)
    )
    total = sum(samples.values())
    return 1 - samples.most_common(1)[0][1] / total if total else 0.0


def key_events(keys: list[str]) -> list[list[dict[str, str]]]:
    """QMP key chords for form input; a capital letter is typed with Shift."""
    chords = []
    for key in keys:
        names = ["shift", key.lower()] if len(key) == 1 and key.isupper() else [key]
        chords.append([{"type": "qcode", "data": name} for name in names])
    return chords


class Qmp:
    def __init__(self, path: Path, deadline: float) -> None:
        while True:
            try:
                self.socket = socket.socket(socket.AF_UNIX)
                self.socket.connect(str(path))
                break
            except OSError:
                self.socket.close()
                if time.monotonic() > deadline:
                    raise SystemExit("QEMU did not open its control socket")
                time.sleep(0.2)
        self.stream = self.socket.makefile("rw")
        self.stream.readline()
        self.command("qmp_capabilities")

    def command(self, name: str, **arguments: object) -> dict:
        request: dict[str, object] = {"execute": name}
        if arguments:
            request["arguments"] = arguments
        self.stream.write(json.dumps(request) + "\n")
        self.stream.flush()
        while True:
            line = self.stream.readline()
            if not line:
                raise SystemExit("QEMU closed its control socket")
            reply = json.loads(line)
            if "return" in reply or "error" in reply:
                return reply

    def screen(self, path: Path) -> bytes | None:
        reply = self.command("screendump", filename=str(path))
        if "error" in reply:
            return None
        return path.read_bytes()

    def press(self, keys: list[str]) -> None:
        for chord in key_events(keys):
            self.command("send-key", keys=chord)
            time.sleep(0.12)


def wait_for_next_screen(capture, pump, before: bytes | None, timeout: float) -> bytes | None:
    """Wait until the screen differs from `before`, then until it stops changing.

    Returns the settled screen, or None when the screen never changed. A screen
    that keeps animating counts as settled once `timeout` runs out.
    """
    end = time.monotonic() + timeout
    current = before
    while current == before:
        if time.monotonic() >= end:
            return None
        pump(0.5)
        current = capture() or before
    while time.monotonic() < end:
        pump(0.5)
        later = capture() or current
        if later == current:
            break
        current = later
    return current


class Serial:
    def __init__(self, process: subprocess.Popen) -> None:
        assert process.stdin is not None and process.stdout is not None
        self.process = process
        self.selector = selectors.DefaultSelector()
        self.selector.register(process.stdout, selectors.EVENT_READ)
        self.transcript = bytearray()

    def pump(self, seconds: float) -> None:
        end = time.monotonic() + seconds
        while True:
            remaining = end - time.monotonic()
            for key, _ in self.selector.select(timeout=max(remaining, 0)):
                data = os.read(key.fileobj.fileno(), 65536)
                sys.stdout.buffer.write(data)
                sys.stdout.buffer.flush()
                self.transcript.extend(data)
            if remaining <= 0:
                return

    def send(self, text: bytes) -> None:
        self.process.stdin.write(text)
        self.process.stdin.flush()

    def wait_for(self, marker: bytes, start: int, seconds: float) -> bool:
        end = time.monotonic() + seconds
        while time.monotonic() < end:
            if marker in self.transcript[start:]:
                return True
            if self.process.poll() is not None:
                return False
            self.pump(0.5)
        return marker in self.transcript[start:]


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("artifacts", type=Path)
    parser.add_argument("--timeout", type=int, default=900)
    parser.add_argument("--accel", choices=("kvm", "tcg"), default="kvm")
    parser.add_argument("--disk-image", type=Path, help="disposable test disk instead of the factory image")
    parser.add_argument("--disk-format", choices=("raw", "qcow2"), default="raw")
    parser.add_argument("--step-timeout", type=float, default=30.0, help="seconds each form screen may take to change and settle")
    parser.add_argument("--expect-offline-kmscon", action="store_true",
                        help="the disk was created without kmscon: require the first boot to have installed the delivered copies")
    parser.add_argument("--failure-screen", type=Path, help="keep the last screen here when the test fails")
    args = parser.parse_args()
    parse_facts = load_parse_facts()
    if args.expect_offline_kmscon:
        # The setup log belongs to root; the new account may use sudo.
        FACT_CHECKS["offline-kmscon"] = (
            f"printf '%s\\n' {PASSWORD} | sudo -S -p '' grep -q 'installing kmscon for the setup form' "
            "/var/log/omarchy-provision-owner.log 2>/dev/null && echo yes || echo no"
        )
        EXPECTED_FACTS["offline-kmscon"] = "yes"

    spec = json.loads((args.artifacts / "build-spec.json").read_text(encoding="utf-8"))
    cmdline = spec["runtime"]["kernelCommandLine"]
    cmdline = cmdline.replace("console=tty0 ", "").replace("console=hvc0", "console=ttyS0")
    cmdline += " vt.global_cursor_default=0 systemd.unit=graphical.target tryomarchy.render=cpu"

    work = Path(tempfile.mkdtemp(prefix="tryomarchy-owner-smoke."))
    control = work / "qmp.sock"
    dump = work / "screen.ppm"
    command = [
        "qemu-system-x86_64", "-nodefaults", "-no-reboot", "-snapshot",
        "-accel", args.accel, "-machine", "q35", "-cpu", "host" if args.accel == "kvm" else "max",
        "-smp", "4", "-m", "4096", "-display", "none", "-monitor", "none", "-serial", "stdio",
        "-qmp", f"unix:{control},server=on,wait=off",
        "-vga", "none", "-device", "virtio-gpu-pci,xres=1280,yres=800", "-device", "virtio-keyboard-pci",
        "-drive", f"file={args.disk_image or args.artifacts / 'rootfs.ext4'},format={args.disk_format},if=virtio",
        "-kernel", str(args.artifacts / "vmlinuz-linux"),
        "-initrd", str(args.artifacts / "initramfs-linux.img"),
        "-append", cmdline,
        "-device", "virtio-rng-pci", "-netdev", "user,id=net0", "-device", "virtio-net-pci,netdev=net0",
    ]
    process = subprocess.Popen(command, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, bufsize=0)
    serial = Serial(process)
    deadline = time.monotonic() + args.timeout
    failure = "the first-boot form test did not finish in time"
    last_screen: bytes | None = None

    try:
        qmp = Qmp(control, time.monotonic() + 30)

        # The form is up once the console is no longer a single colour.
        form_deadline = min(deadline, time.monotonic() + args.timeout / 2)
        drawn = False
        while time.monotonic() < form_deadline and process.poll() is None:
            serial.pump(2)
            last_screen = qmp.screen(dump)
            if last_screen is not None and drawn_fraction(last_screen) >= 0.01:
                drawn = True
                break
        if not drawn:
            failure = "the first-boot form never appeared: the screen stayed empty"
            raise TimeoutError

        # Answer each screen only once the one before it has been replaced.
        serial.pump(2)
        for step, keys in FORM_STEPS:
            print(f"\nform: {step}", flush=True)
            before = qmp.screen(dump) or last_screen
            qmp.press(keys)
            settled = wait_for_next_screen(lambda: qmp.screen(dump), serial.pump, before, args.step_timeout)
            if settled is None:
                last_screen = before
                failure = f"the first-boot form did not react at the {step} step"
                raise TimeoutError
            last_screen = settled

        # Setup hands off to the display manager, and the desktop fills the
        # screen where the form left most of it empty. The account exists by then.
        handed_off = False
        while time.monotonic() < deadline and process.poll() is None:
            serial.pump(3)
            last_screen = qmp.screen(dump) or last_screen
            if last_screen is not None and drawn_fraction(last_screen) >= 0.5:
                handed_off = True
                break
        if not handed_off:
            failure = "the first-boot form did not hand off to a login or desktop"
            raise TimeoutError

        signed_in = False
        for _ in range(2):
            start = len(serial.transcript)
            serial.send(b"\n")
            if serial.wait_for(b"login:", start, 30):
                serial.send(USERNAME.encode() + b"\n")
                if serial.wait_for(b"Password:", start, 30):
                    serial.send(PASSWORD.encode() + b"\n")
                    serial.pump(3)
            serial.send(b"echo TRYOMARCHY_OWNER_SHELL''_READY\n")
            if serial.wait_for(SHELL_MARKER, start, 60):
                signed_in = True
                break
        if not signed_in:
            failure = "the account from the first-boot form could not sign in on the serial console"
            raise TimeoutError

        checks = "; ".join(f"printf 'TRYOMARCHY_FACT:{name}:%s\\n' \"$({check})\"" for name, check in FACT_CHECKS.items())
        start = len(serial.transcript)
        serial.send((checks + "; echo TRYOMARCHY_OWNER''_DONE\n").encode())
        finished = serial.wait_for(DONE_MARKER, start, max(deadline - time.monotonic(), 1))
        last_screen = qmp.screen(dump) or last_screen
        if not finished:
            failure = "the guest did not report its facts after the first-boot form"
            raise TimeoutError
        facts = parse_facts(bytes(serial.transcript[start:]))
        wrong = {name: (facts.get(name), want) for name, want in EXPECTED_FACTS.items() if facts.get(name) != want}
        if wrong:
            failure = f"the first-boot form finished but the guest facts are wrong: {wrong}"
            raise TimeoutError
        print("\nok - the first-boot form created the account and signed it in to the desktop")
        print("ok - guest facts: " + ", ".join(f"{name}={facts[name]}" for name in sorted(EXPECTED_FACTS)))
        last_screen = None
        return
    except TimeoutError:
        pass
    finally:
        if process.poll() is None:
            process.terminate()
            try:
                process.wait(timeout=10)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait()
        if args.failure_screen and last_screen is not None:
            args.failure_screen.write_bytes(last_screen)

    tail = bytes(serial.transcript[-4000:]).decode("utf-8", errors="replace")
    raise SystemExit(f"{failure}\n\n{tail}")


if __name__ == "__main__":
    main()
