import importlib.util
import os
from pathlib import Path
import signal
import subprocess
import sys
import tempfile
import time
import unittest


SCRIPT = Path(__file__).with_name("run-guest-tests.py")
SPEC = importlib.util.spec_from_file_location("run_guest_tests", SCRIPT)
MODULE = importlib.util.module_from_spec(SPEC)
assert SPEC.loader is not None
SPEC.loader.exec_module(MODULE)


SUPPORTED_GUEST_TEST = """#!/bin/bash

set -euo pipefail

guest_dir=$(cd "$(dirname "$0")" && pwd)
source_dir=""

while (($#)); do
  case "$1" in
    --source)
      source_dir=${2:-}
      shift 2
      ;;
    -h|--help)
      echo "Usage: guest/test [--source PINNED_OMARCHY_CHECKOUT]"
      exit 0
      ;;
    *)
      echo "Unknown option: $1" >&2
      exit 2
      ;;
  esac
done

args=()
if [[ -n $source_dir ]]; then
  args+=(--source "$source_dir")
elif [[ -d /private/tmp/omarchy-source-inspected/.git ]]; then
  args+=(--source /private/tmp/omarchy-source-inspected)
fi

PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover \\
  -s "$guest_dir/tests" \\
  -p 'test_*.py' || (( $? == 5 ))

if ((${#args[@]})); then
  exec python3 "$guest_dir/tests/verify.py" "${args[@]}"
fi
exec python3 "$guest_dir/tests/verify.py"
"""


class RunGuestTestsTest(unittest.TestCase):
    def make_guest(self, root: Path, test_script: str = SUPPORTED_GUEST_TEST) -> Path:
        guest = root / "guest"
        tests = guest / "tests"
        tests.mkdir(parents=True)
        script = guest / "test"
        script.write_text(test_script, encoding="utf-8")
        script.chmod(0o755)
        (tests / "verify.py").write_text("print('ok - verify ran')\n", encoding="utf-8")
        return guest

    def test_runs_top_level_and_nested_packages_and_verify(self):
        with tempfile.TemporaryDirectory() as td:
            guest = self.make_guest(Path(td))
            tests = guest / "tests"
            (tests / "test_alpha.py").write_text(
                "import unittest\nclass A(unittest.TestCase):\n"
                "    def test_one(self): self.assertEqual(1 + 1, 2)\n",
                encoding="utf-8",
            )
            nested = tests / "nested"
            nested.mkdir()
            (nested / "__init__.py").write_text("", encoding="utf-8")
            (nested / "test_beta.py").write_text(
                "import unittest\nclass B(unittest.TestCase):\n"
                "    def test_two(self): self.assertTrue(True)\n",
                encoding="utf-8",
            )
            # Directories without __init__.py must be ignored just like unittest discover.
            non_pkg = tests / "fixtures"
            non_pkg.mkdir()
            (non_pkg / "test_ignored.py").write_text("raise RuntimeError('should not run')\n", encoding="utf-8")

            self.assertTrue(MODULE.can_parallelize_guest_test(guest / "test", tests))
            result = subprocess.run(
                [sys.executable, str(SCRIPT), str(guest), "--jobs", "2"],
                capture_output=True,
                text=True,
            )
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertIn("ok - verify ran", result.stdout)
            self.assertIn("Ran 2 tests across 2 modules plus verify.py", result.stdout)

    def test_parse_counts_extracts_ran_and_skipped(self):
        self.assertEqual(MODULE.parse_counts("Ran 12 tests in 0.04s\n\nOK (skipped=3)\n"), (12, 3))
        self.assertEqual(MODULE.parse_counts("Ran 1 test in 0.00s\n\nOK\n"), (1, 0))

    def test_propagates_unittest_failure(self):
        with tempfile.TemporaryDirectory() as td:
            guest = self.make_guest(Path(td))
            (guest / "tests" / "test_broken.py").write_text(
                "import unittest\nclass F(unittest.TestCase):\n"
                "    def test_fail(self): self.fail('boom')\n",
                encoding="utf-8",
            )
            result = subprocess.run(
                [sys.executable, str(SCRIPT), str(guest), "--jobs", "2"],
                capture_output=True,
                text=True,
            )
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("FAIL test_broken.py", result.stderr)
            self.assertIn("boom", result.stderr)

    def test_propagates_verify_failure(self):
        with tempfile.TemporaryDirectory() as td:
            guest = self.make_guest(Path(td))
            (guest / "tests" / "test_ok.py").write_text(
                "import unittest\nclass O(unittest.TestCase):\n"
                "    def test_ok(self): pass\n",
                encoding="utf-8",
            )
            (guest / "tests" / "verify.py").write_text(
                "import sys\nsys.stderr.write('verify broken\\n')\nsys.exit(2)\n",
                encoding="utf-8",
            )
            result = subprocess.run(
                [sys.executable, str(SCRIPT), str(guest), "--jobs", "2"],
                capture_output=True,
                text=True,
            )
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("FAIL verify.py", result.stderr)
            self.assertIn("verify broken", result.stderr)

    def test_falls_back_when_guest_test_adds_python_command(self):
        with tempfile.TemporaryDirectory() as td:
            custom = SUPPORTED_GUEST_TEST.replace(
                "PYTHONDONTWRITEBYTECODE=1",
                "python3 -c 'raise SystemExit(73)'\nPYTHONDONTWRITEBYTECODE=1",
            )
            guest = self.make_guest(Path(td), test_script=custom)
            self.assertFalse(MODULE.can_parallelize_guest_test(guest / "test", guest / "tests"))
            result = subprocess.run(
                [sys.executable, str(SCRIPT), str(guest), "--jobs", "2"],
                capture_output=True,
                text=True,
            )
            self.assertEqual(result.returncode, 73)

    def test_falls_back_when_discovery_pattern_changes(self):
        with tempfile.TemporaryDirectory() as td:
            custom = SUPPORTED_GUEST_TEST.replace("-p 'test_*.py'", "-p '*_test.py'")
            guest = self.make_guest(Path(td), test_script=custom)
            self.assertFalse(MODULE.can_parallelize_guest_test(guest / "test", guest / "tests"))

    def test_falls_back_when_package_defines_load_tests(self):
        with tempfile.TemporaryDirectory() as td:
            guest = self.make_guest(Path(td))
            pkg = guest / "tests" / "pkg"
            pkg.mkdir()
            (pkg / "__init__.py").write_text(
                "import unittest\n"
                "class PkgCase(unittest.TestCase):\n"
                "    def test_pkg_fail(self): self.fail('load_tests ran')\n"
                "def load_tests(loader, tests, pattern):\n"
                "    if pattern == 'test_*.py':\n"
                "        tests.addTests(loader.loadTestsFromTestCase(PkgCase))\n"
                "    return tests\n",
                encoding="utf-8",
            )
            (pkg / "test_pass.py").write_text(
                "import unittest\nclass P(unittest.TestCase):\n"
                "    def test_ok(self): pass\n",
                encoding="utf-8",
            )
            self.assertFalse(MODULE.can_parallelize_guest_test(guest / "test", guest / "tests"))
            result = subprocess.run(
                [sys.executable, str(SCRIPT), str(guest), "--jobs", "2"],
                capture_output=True,
                text=True,
            )
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("load_tests ran", result.stderr)

    def test_falls_back_on_broken_backslash_continuation(self):
        with tempfile.TemporaryDirectory() as td:
            broken = SUPPORTED_GUEST_TEST.replace("discover \\\n", "discover \\ \n")
            guest = self.make_guest(Path(td), test_script=broken)
            self.assertFalse(MODULE.can_parallelize_guest_test(guest / "test", guest / "tests"))
            result = subprocess.run(
                [sys.executable, str(SCRIPT), str(guest), "--jobs", "2"],
                capture_output=True,
                text=True,
            )
            self.assertNotEqual(result.returncode, 0)

    def test_falls_back_on_crlf_line_endings(self):
        with tempfile.TemporaryDirectory() as td:
            guest = self.make_guest(Path(td))
            (guest / "test").write_bytes(SUPPORTED_GUEST_TEST.replace("\n", "\r\n").encode("utf-8"))
            self.assertFalse(MODULE.can_parallelize_guest_test(guest / "test", guest / "tests"))

    def test_runs_module_load_tests_with_discover_pattern_even_via_star_import(self):
        with tempfile.TemporaryDirectory() as td:
            guest = self.make_guest(Path(td))
            (guest / "tests" / "hook_helper.py").write_text(
                "import unittest\n"
                "class ModCase(unittest.TestCase):\n"
                "    def test_mod_fail(self): self.fail('star load_tests ran')\n"
                "def load_tests(loader, tests, pattern):\n"
                "    suite = unittest.TestSuite()\n"
                "    if pattern == 'test_*.py':\n"
                "        suite.addTests(loader.loadTestsFromTestCase(ModCase))\n"
                "    return suite\n",
                encoding="utf-8",
            )
            (guest / "tests" / "test_hook.py").write_text(
                "from hook_helper import *\n",
                encoding="utf-8",
            )
            self.assertTrue(MODULE.can_parallelize_guest_test(guest / "test", guest / "tests"))
            result = subprocess.run(
                [sys.executable, str(SCRIPT), str(guest), "--jobs", "2"],
                capture_output=True,
                text=True,
            )
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("star load_tests ran", result.stderr)

    def test_module_system_exit_5_during_import_fails(self):
        with tempfile.TemporaryDirectory() as td:
            guest = self.make_guest(Path(td))
            (guest / "tests" / "test_exit5.py").write_text("raise SystemExit(5)\n", encoding="utf-8")
            result = subprocess.run(
                [sys.executable, str(SCRIPT), str(guest), "--jobs", "2"],
                capture_output=True,
                text=True,
            )
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("FAIL test_exit5.py (exit 5)", result.stderr)

    def test_module_level_skip_test_counts_as_skipped(self):
        with tempfile.TemporaryDirectory() as td:
            guest = self.make_guest(Path(td))
            (guest / "tests" / "test_mod_skip.py").write_text(
                "import unittest\nraise unittest.SkipTest('optional tool missing')\n",
                encoding="utf-8",
            )
            result = subprocess.run(
                [sys.executable, str(SCRIPT), str(guest), "--jobs", "2"],
                capture_output=True,
                text=True,
            )
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertIn("Ran 1 tests across 1 modules plus verify.py", result.stdout)
            self.assertIn("(skipped=1)", result.stdout)

    def test_sigint_terminates_active_workers_promptly(self):
        with tempfile.TemporaryDirectory() as td:
            guest = self.make_guest(Path(td))
            pid_file = Path(td) / "worker.pid"
            (guest / "tests" / "test_slow.py").write_text(
                "import os, pathlib, time, unittest\n"
                "class Slow(unittest.TestCase):\n"
                f"    def test_sleep(self):\n"
                f"        pathlib.Path({str(pid_file)!r}).write_text(str(os.getpid()))\n"
                "        time.sleep(30)\n",
                encoding="utf-8",
            )
            proc = subprocess.Popen(
                [sys.executable, str(SCRIPT), str(guest), "--jobs", "2"],
                stdout=subprocess.PIPE,
                stderr=subprocess.PIPE,
                text=True,
            )
            deadline = time.monotonic() + 5.0
            while not pid_file.is_file() and time.monotonic() < deadline:
                time.sleep(0.05)
            self.assertTrue(pid_file.is_file(), "slow worker did not start")
            worker_pid = int(pid_file.read_text().strip())
            proc.send_signal(signal.SIGINT)
            proc.communicate(timeout=5.0)
            self.assertEqual(proc.returncode, 130)
            with self.assertRaises(ProcessLookupError):
                os.kill(worker_pid, 0)


if __name__ == "__main__":
    unittest.main()
