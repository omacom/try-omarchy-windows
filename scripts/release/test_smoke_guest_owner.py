from __future__ import annotations

import importlib.util
import unittest
from pathlib import Path


MODULE_PATH = Path(__file__).with_name("smoke-guest-owner.py")
SPEC = importlib.util.spec_from_file_location("smoke_guest_owner", MODULE_PATH)
assert SPEC is not None and SPEC.loader is not None
owner = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(owner)


def screen(width: int, height: int, background: bytes, drawn: dict[tuple[int, int], bytes] | None = None) -> bytes:
    rows = [[background] * width for _ in range(height)]
    for (x, y), colour in (drawn or {}).items():
        rows[y][x] = colour
    return b"P6\n%d %d\n255\n" % (width, height) + b"".join(b"".join(row) for row in rows)


class DrawnFractionTests(unittest.TestCase):
    BACKGROUND = bytes((26, 27, 38))

    def test_an_empty_console_counts_as_nothing_drawn(self) -> None:
        self.assertEqual(owner.drawn_fraction(screen(64, 32, self.BACKGROUND)), 0.0)

    def test_measures_the_share_that_differs_from_the_background(self) -> None:
        # Only every fourth pixel of every fourth row is sampled: fill two of
        # the eight sampled rows completely.
        drawn = {(x, y): b"\x9e\xce\x6a" for y in (0, 4) for x in range(64)}
        self.assertAlmostEqual(owner.drawn_fraction(screen(64, 32, self.BACKGROUND, drawn)), 0.25)

    def test_a_full_desktop_is_mostly_drawn(self) -> None:
        drawn = {(x, y): bytes((x, y, 7)) for y in range(32) for x in range(64)}
        self.assertGreater(owner.drawn_fraction(screen(64, 32, self.BACKGROUND, drawn)), 0.9)

    def test_rejects_truncated_and_foreign_dumps(self) -> None:
        with self.assertRaises(ValueError):
            owner.drawn_fraction(screen(64, 32, self.BACKGROUND)[:-3])
        with self.assertRaises(ValueError):
            owner.drawn_fraction(b"P5\n2 2\n255\n\0\0\0\0")


class KeyEventTests(unittest.TestCase):
    def test_types_letters_digits_and_named_keys(self) -> None:
        self.assertEqual(
            owner.key_events(["a", "2", "ret"]),
            [[{"type": "qcode", "data": "a"}], [{"type": "qcode", "data": "2"}], [{"type": "qcode", "data": "ret"}]],
        )

    def test_types_a_capital_with_shift(self) -> None:
        self.assertEqual(owner.key_events(["T"]), [[{"type": "qcode", "data": "shift"}, {"type": "qcode", "data": "t"}]])

    def test_the_form_answers_use_the_test_account(self) -> None:
        answers = {step: keys for step, keys in owner.FORM_STEPS}
        self.assertEqual(answers["username"], [*owner.USERNAME, "ret"])
        self.assertEqual(answers["password"], answers["password again"])
        self.assertEqual(owner.EXPECTED_FACTS["user"], owner.USERNAME)
        self.assertEqual(set(owner.EXPECTED_FACTS), set(owner.FACT_CHECKS))


class NextScreenTests(unittest.TestCase):
    def wait(self, frames: list[bytes | None], before: bytes, timeout: float = 5.0) -> bytes | None:
        clock = [0.0]
        original = owner.time.monotonic
        owner.time.monotonic = lambda: clock[0]
        self.addCleanup(setattr, owner.time, "monotonic", original)
        remaining = list(frames)

        def capture() -> bytes | None:
            return remaining.pop(0) if len(remaining) > 1 else remaining[0]

        def pump(seconds: float) -> None:
            clock[0] += seconds

        return owner.wait_for_next_screen(capture, pump, before, timeout)

    def test_returns_the_new_screen_once_it_stops_changing(self) -> None:
        self.assertEqual(self.wait([b"old", b"old", b"drawing", b"new", b"new"], b"old"), b"new")

    def test_reports_a_screen_that_never_changes(self) -> None:
        self.assertIsNone(self.wait([b"old"], b"old"))

    def test_a_failed_capture_is_not_a_change(self) -> None:
        self.assertIsNone(self.wait([None], b"old"))

    def test_an_animated_screen_settles_when_time_runs_out(self) -> None:
        frames = [bytes([value]) for value in range(1, 60)]
        self.assertIsNotNone(self.wait(frames, b"old", timeout=3.0))


if __name__ == "__main__":
    unittest.main()
