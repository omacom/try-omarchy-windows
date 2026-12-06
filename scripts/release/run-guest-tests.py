#!/usr/bin/env python3
"""Run the guest contract test suite across parallel workers."""
import argparse
from concurrent.futures import ThreadPoolExecutor, as_completed
import os
from pathlib import Path
import re
import signal
import subprocess
import sys
import threading
import time


RAN_RE = re.compile(r"^Ran (\d+) tests? in ", re.MULTILINE)
SKIPPED_RE = re.compile(r"^OK \(skipped=(\d+)\)$", re.MULTILINE)
SUPPORTED_GUEST_TEST_TEXT = """#!/bin/bash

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


SUPPORTED_GUEST_TEST_BYTES = SUPPORTED_GUEST_TEST_TEXT.encode("utf-8")

WORKER_SCRIPT = """import importlib, sys, unittest
sys.path.insert(0, sys.argv[1])
loader = unittest.TestLoader()
try:
    module = importlib.import_module(sys.argv[2])
except unittest.SkipTest:
    sys.stderr.write("Ran 1 test in 0.000s\\n\\nOK (skipped=1)\\n")
    sys.exit(0)
suite = loader.loadTestsFromModule(module, pattern="test_*.py")
result = unittest.TextTestRunner().run(suite)
sys.exit(0 if result.wasSuccessful() else 1)
"""


def has_custom_package_init(tests_dir: Path) -> bool:
    """Return True if any package under tests_dir has a non-empty __init__.py."""
    def walk(directory: Path) -> bool:
        for entry in sorted(directory.iterdir()):
            if not entry.is_dir():
                continue
            init_file = entry / "__init__.py"
            if not init_file.is_file():
                continue
            if init_file.read_bytes().strip():
                return True
            if walk(entry):
                return True
        return False

    return tests_dir.is_dir() and walk(tests_dir)


def can_parallelize_guest_test(test_script: Path, tests_dir: Path) -> bool:
    """Parallelize only when guest/test matches the exact supported bytes and no package customizes loading."""
    if not test_script.is_file() or not tests_dir.is_dir():
        return False
    if test_script.read_bytes() != SUPPORTED_GUEST_TEST_BYTES:
        return False
    return not has_custom_package_init(tests_dir)


def discover_test_files(tests_dir: Path) -> list[Path]:
    """Match unittest discover's test_*.py search, ordered largest-first."""
    discovered: list[Path] = []

    def walk(directory: Path) -> None:
        for entry in sorted(directory.iterdir()):
            if entry.is_file() and entry.name.startswith("test_") and entry.suffix == ".py":
                discovered.append(entry)
            elif entry.is_dir() and (entry / "__init__.py").is_file():
                walk(entry)

    walk(tests_dir)
    # Schedule larger test modules first so the slowest files do not form a tail.
    discovered.sort(key=lambda path: (-path.stat().st_size, str(path)))
    return discovered


def module_name_for(tests_dir: Path, test_file: Path) -> str:
    rel = test_file.relative_to(tests_dir).with_suffix("")
    return ".".join(rel.parts)


def run_subprocess(
    cmd: list[str],
    env: dict[str, str],
    active: set[subprocess.Popen[str]],
    lock: threading.Lock,
    cancelled: threading.Event,
) -> tuple[int, str, str, float]:
    start = time.monotonic()
    with lock:
        if cancelled.is_set():
            return 130, "", "cancelled\n", 0.0
        proc = subprocess.Popen(
            cmd,
            env=env,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            text=True,
            start_new_session=True,
        )
        active.add(proc)
    try:
        stdout, stderr = proc.communicate()
    finally:
        with lock:
            active.discard(proc)
    elapsed = time.monotonic() - start
    return proc.returncode, stdout, stderr, elapsed


def terminate_active(active: set[subprocess.Popen[str]], lock: threading.Lock, cancelled: threading.Event) -> None:
    cancelled.set()
    with lock:
        procs = list(active)
    for proc in procs:
        try:
            os.killpg(proc.pid, signal.SIGTERM)
        except ProcessLookupError:
            pass
    deadline = time.monotonic() + 2.0
    for proc in procs:
        remaining = max(0.0, deadline - time.monotonic())
        try:
            proc.wait(timeout=remaining)
        except subprocess.TimeoutExpired:
            try:
                os.killpg(proc.pid, signal.SIGKILL)
            except ProcessLookupError:
                pass


def run_unittest_file(
    tests_dir: Path,
    test_file: Path,
    active: set[subprocess.Popen[str]],
    lock: threading.Lock,
    cancelled: threading.Event,
) -> tuple[str, int, str, str, float]:
    env = dict(os.environ, PYTHONDONTWRITEBYTECODE="1")
    cmd = [
        sys.executable,
        "-c",
        WORKER_SCRIPT,
        str(tests_dir),
        module_name_for(tests_dir, test_file),
    ]
    rc, stdout, stderr, elapsed = run_subprocess(cmd, env, active, lock, cancelled)
    rel = str(test_file.relative_to(tests_dir))
    return rel, rc, stdout, stderr, elapsed


def run_verify(
    tests_dir: Path,
    source_dir: Path | None,
    active: set[subprocess.Popen[str]],
    lock: threading.Lock,
    cancelled: threading.Event,
) -> tuple[str, int, str, str, float]:
    env = dict(os.environ, PYTHONDONTWRITEBYTECODE="1")
    cmd = [sys.executable, str(tests_dir / "verify.py")]
    if source_dir is not None:
        cmd.extend(["--source", str(source_dir)])
    rc, stdout, stderr, elapsed = run_subprocess(cmd, env, active, lock, cancelled)
    return "verify.py", rc, stdout, stderr, elapsed


def parse_counts(stderr: str) -> tuple[int, int]:
    ran = 0
    skipped = 0
    match = RAN_RE.search(stderr)
    if match:
        ran = int(match.group(1))
    skip_match = SKIPPED_RE.search(stderr)
    if skip_match:
        skipped = int(skip_match.group(1))
    return ran, skipped


def default_jobs() -> int:
    if hasattr(os, "sched_getaffinity"):
        try:
            return max(1, len(os.sched_getaffinity(0)))
        except OSError:
            pass
    return max(1, os.cpu_count() or 1)


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("guest_dir", type=Path, help="Patched guest directory containing test and tests/")
    parser.add_argument("--jobs", type=int, default=default_jobs(),
                        help="Maximum parallel test workers")
    parser.add_argument("--source", type=Path, default=None,
                        help="Optional pinned Omarchy checkout forwarded to verify.py")
    args = parser.parse_args(argv)

    guest_dir = args.guest_dir.resolve()
    test_script = guest_dir / "test"
    tests_dir = guest_dir / "tests"
    source_dir = args.source
    if source_dir is None:
        default_source = Path("/private/tmp/omarchy-source-inspected")
        if (default_source / ".git").is_dir():
            source_dir = default_source

    if not can_parallelize_guest_test(test_script, tests_dir):
        cmd = [str(test_script)]
        if source_dir is not None:
            cmd.extend(["--source", str(source_dir)])
        return subprocess.run(cmd).returncode

    test_files = discover_test_files(tests_dir)
    verify_script = tests_dir / "verify.py"
    if not verify_script.is_file():
        return subprocess.run([str(test_script)]).returncode

    workers = max(1, args.jobs)
    started = time.monotonic()
    total_tests = 0
    total_skipped = 0
    failures: list[tuple[str, int, str, str]] = []
    verify_output: tuple[int, str, str] | None = None

    active: set[subprocess.Popen[str]] = set()
    active_lock = threading.Lock()
    cancelled = threading.Event()
    pool = ThreadPoolExecutor(max_workers=workers)
    try:
        future_map = {}
        future_map[pool.submit(run_verify, tests_dir, source_dir, active, active_lock, cancelled)] = "verify.py"
        for test_file in test_files:
            future_map[pool.submit(run_unittest_file, tests_dir, test_file, active, active_lock, cancelled)] = str(
                test_file.relative_to(tests_dir)
            )
        for future in as_completed(future_map):
            name, rc, stdout, stderr, _elapsed = future.result()
            if name == "verify.py":
                verify_output = (rc, stdout, stderr)
                if rc != 0:
                    failures.append((name, rc, stdout, stderr))
                continue
            if rc != 0:
                failures.append((name, rc, stdout, stderr))
                continue
            ran, skipped = parse_counts(stderr)
            total_tests += ran
            total_skipped += skipped
    except KeyboardInterrupt:
        terminate_active(active, active_lock, cancelled)
        pool.shutdown(wait=True, cancel_futures=True)
        return 130
    else:
        pool.shutdown(wait=True)

    wall = time.monotonic() - started
    if verify_output is not None and verify_output[0] == 0:
        if verify_output[1]:
            sys.stdout.write(verify_output[1])
        if verify_output[2]:
            sys.stderr.write(verify_output[2])

    if failures:
        for name, rc, stdout, stderr in sorted(failures):
            sys.stderr.write(f"\n=== FAIL {name} (exit {rc}) ===\n")
            if stdout:
                sys.stderr.write(stdout)
                if not stdout.endswith("\n"):
                    sys.stderr.write("\n")
            if stderr:
                sys.stderr.write(stderr)
                if not stderr.endswith("\n"):
                    sys.stderr.write("\n")
        return 1

    suffix = f" (skipped={total_skipped})" if total_skipped else ""
    print(
        f"Ran {total_tests} tests across {len(test_files)} modules plus verify.py "
        f"in {wall:.2f}s ({workers} workers) OK{suffix}",
        flush=True,
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
