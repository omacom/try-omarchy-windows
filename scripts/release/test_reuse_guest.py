from __future__ import annotations

import hashlib
import json
import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path


SCRIPT = Path(__file__).with_name("reuse-guest.sh")
TAG = "v1.2.3"
GUEST = (
    "build-spec.json",
    "guest-manifest.json",
    "initramfs-linux.img",
    "LICENSE.omarchy",
    "packages.lock.txt",
    "provenance.json",
    "rootfs.ext4.zst",
    "vmlinuz-linux",
)
REPLACED = ("runtime.zip", "source.zip", "try-omarchy-import.pyz", "try-omarchy-import.sh")


def sha256(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


class ReuseGuestTests(unittest.TestCase):
    def setUp(self) -> None:
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.repo = self.root / "repo"
        self.release = self.root / "release"
        self.output = self.root / "artifacts"
        (self.repo / "scripts/release").mkdir(parents=True)
        (self.repo / "guest-build").mkdir()
        (self.repo / "app/testdata").mkdir(parents=True)
        self.release.mkdir()
        shutil.copy(SCRIPT, self.repo / "scripts/release/reuse-guest.sh")

        self.image = b"unpacked guest image " * 64
        files = {name: f"{name} of {TAG}".encode() for name in GUEST}
        files["rootfs.ext4.zst"] = subprocess.run(
            ["zstd", "--quiet", "--stdout"], input=self.image, capture_output=True, check=True
        ).stdout
        for name, data in files.items():
            (self.release / name).write_bytes(data)
        self.lines = [f"{sha256(data)}  {name}" for name, data in files.items()]
        self.lines.insert(3, f"{sha256(self.image)}  rootfs.ext4")
        self.lines += [f"{sha256(name.encode())}  {name}" for name in REPLACED]
        self.write_fixture(self.lines)

        (self.repo / "guest-build/0001-guest.patch").write_text("guest\n", encoding="utf-8")
        self.write_lock("r1")
        self.git("init", "--quiet", "--initial-branch=master")
        self.commit("release")
        self.git("tag", TAG)

    def git(self, *args: str) -> None:
        subprocess.run(
            ["git", "-C", str(self.repo), "-c", "user.name=test", "-c", "user.email=test@example.invalid", *args],
            check=True,
            capture_output=True,
        )

    def commit(self, message: str) -> None:
        self.git("add", "--all")
        self.git("commit", "--quiet", "--message", message)

    def write_fixture(self, lines: list[str]) -> None:
        (self.repo / f"app/testdata/SHA256SUMS.{TAG}").write_text(
            "".join(f"{line}\n" for line in lines), encoding="utf-8", newline="\n"
        )

    def write_lock(self, release: str) -> None:
        lock = {
            role: {"url": f"https://example.invalid/{release}/{name}", "filename": name, "sha256": "0" * 64}
            for role, name in (("runtime", "runtime.zip"), ("source", "source.zip"))
        }
        (self.repo / "guest-build/runtime.lock.json").write_text(json.dumps(lock), encoding="utf-8")

    def run_script(self, tag: str = TAG) -> subprocess.CompletedProcess[str]:
        env = os.environ.copy()
        env["TRYOMARCHY_REUSE_GUEST_DIR"] = str(self.release)
        return subprocess.run(
            ["bash", str(self.repo / "scripts/release/reuse-guest.sh"), tag, str(self.output)],
            text=True,
            capture_output=True,
            check=False,
            env=env,
        )

    def test_takes_the_guest_and_leaves_out_the_runtime_and_importer(self) -> None:
        # A new runtime pin is the one guest-build change a reuse allows.
        self.write_lock("r2")
        self.commit("pin the next runtime")

        result = self.run_script()

        self.assertEqual(result.returncode, 0, result.stderr)
        sums = (self.output / "SHA256SUMS").read_text(encoding="utf-8").splitlines()
        self.assertEqual(sums, self.lines[: len(GUEST) + 1])
        self.assertEqual((self.output / "rootfs.ext4").read_bytes(), self.image)
        self.assertEqual(
            sorted(path.name for path in self.output.iterdir()),
            sorted([*GUEST, "rootfs.ext4", "SHA256SUMS"]),
        )

    def test_refuses_when_a_guest_input_changed_since_the_release(self) -> None:
        (self.repo / "guest-build/0002-later.patch").write_text("later\n", encoding="utf-8")
        self.commit("change the guest")

        result = self.run_script()

        self.assertNotEqual(result.returncode, 0)
        self.assertIn("guest inputs changed", result.stderr)
        self.assertIn("0002-later.patch", result.stderr)
        self.assertFalse((self.output / "SHA256SUMS").exists())

    def test_refuses_a_file_that_differs_from_the_pinned_manifest(self) -> None:
        (self.release / "vmlinuz-linux").write_bytes(b"another kernel")

        result = self.run_script()

        self.assertNotEqual(result.returncode, 0)
        self.assertIn("vmlinuz-linux: FAILED", result.stdout)

    def test_refuses_an_image_that_does_not_unpack_to_the_pinned_one(self) -> None:
        self.lines[3] = f"{sha256(b'another image')}  rootfs.ext4"
        self.write_fixture(self.lines)
        self.commit("pin another image")
        self.git("tag", "--force", TAG)

        result = self.run_script()

        self.assertNotEqual(result.returncode, 0)
        self.assertIn("rootfs.ext4: FAILED", result.stdout)

    def test_refuses_a_manifest_entry_it_does_not_know(self) -> None:
        self.write_fixture([*self.lines, f"{sha256(b'new')}  new-guest-file.bin"])
        self.commit("pin a new kind of file")
        self.git("tag", "--force", TAG)

        result = self.run_script()

        self.assertNotEqual(result.returncode, 0)
        self.assertIn("new-guest-file.bin", result.stderr)

    def test_refuses_a_manifest_without_a_guest_file(self) -> None:
        self.write_fixture([line for line in self.lines if not line.endswith("  provenance.json")])
        self.commit("drop a guest file")
        self.git("tag", "--force", TAG)

        result = self.run_script()

        self.assertNotEqual(result.returncode, 0)
        self.assertIn("no provenance.json", result.stderr)

    def test_refuses_a_release_without_a_committed_pin_or_a_used_directory(self) -> None:
        result = self.run_script("v9.9.9")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("No committed manifest pin", result.stderr)

        self.output.mkdir()
        (self.output / "left-over").write_text("x", encoding="utf-8")
        result = self.run_script()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("is not empty", result.stderr)


if __name__ == "__main__":
    unittest.main()
