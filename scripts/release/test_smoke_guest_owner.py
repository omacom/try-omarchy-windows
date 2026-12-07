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


if __name__ == "__main__":
    unittest.main()
