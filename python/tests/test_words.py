"""What ``explain`` and ``format_amount`` say, sentence by sentence, as every library says it (sdk/fixtures/words.json)."""

import json
import sys
import unittest
from pathlib import Path
from types import SimpleNamespace

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "src"))

from pepegun_oneshot import OneShotError, explain, format_amount, format_gram, format_units, name_of, parse_units, worth_gram  # noqa: E402
from pepegun_oneshot._core import _net  # noqa: E402
from pepegun_oneshot.models import Quote, SwapResult, Token, Track, from_wire  # noqa: E402
from pepegun_oneshot.units import fit  # noqa: E402

AT = ROOT.parent / "fixtures" / "words.json"
CASES = json.loads(AT.read_text("utf-8")) if AT.exists() else None


def given(x):
    if x["what"] == "quote":
        return from_wire(Quote, x["in"])
    if x["what"] == "error":
        d = dict(x["in"]["details"])
        if "quote" in d:
            d["quote"] = from_wire(Quote, d["quote"])
        return OneShotError(x["in"]["code"], x["in"]["message"], status=x["in"]["status"], details={"track_id" if k == "trackId" else k: v for k, v in d.items()})
    if x["what"] == "code":
        return x["in"]
    t = from_wire(Track, x["in"])
    late = None if "signError" not in x else OneShotError(x["signError"], "") if x["signError"] else ValueError("x")
    return t if x["what"] == "track" else SwapResult(t.status, t.received, t.returned, _net(from_wire(Quote, x["quote"]), t.received), t.tx_hash, from_wire(Quote, x["quote"]), None, t, late)


class Words(unittest.TestCase):
    maxDiff = None

    @unittest.skipUnless(CASES, "sdk/fixtures is not here")
    def test_what_a_holding_is_worth(self):
        self.assertGreaterEqual(len(CASES["worth"]), 12)
        for x in CASES["worth"]:
            with self.subTest(x["why"]):
                got = worth_gram(x["units"], x["coin"])
                self.assertIsNone(got) if x["gram"] is None else self.assertAlmostEqual(x["gram"], got, delta=1e-12 * abs(x["gram"]))
        coin = from_wire(Token, {"address": "0:1", "friendly": "EQ", "symbol": "T", "name": None, "decimals": 9, "gramLiquidityNano": "5000000000000", "poolCount": 1, "check": {"verdict": "taxed", "sellTaxBps": 1000}, "symbolRank": 1, "symbolCount": 1, "priceGram": 0.005})
        self.assertAlmostEqual(90 / (1 + 90 / 5000), worth_gram(20_000 * 10**9, coin))  # (a Token itself, and an int)

    @unittest.skipUnless(CASES, "sdk/fixtures is not here")
    def test_every_sentence(self):
        self.assertGreaterEqual(len(CASES["explain"]), 70)
        for x in CASES["explain"]:
            for lang in ("en", "ru"):
                with self.subTest(x["name"], lang=lang):
                    self.assertEqual(x[lang], explain(given(x), lang, from_wire(Quote, x["before"]) if "before" in x else None))

    @unittest.skipUnless(CASES, "sdk/fixtures is not here")
    def test_names_strangers_give(self):
        """one line, nothing hidden, 24 characters at the most"""
        self.assertGreaterEqual(len(CASES["names"]), 24)
        for x in CASES["names"]:
            with self.subTest(x["why"]):
                self.assertEqual(x["out"], fit(x["in"]))
                self.assertLessEqual(len(fit(x["in"])), 24)
        raw = "0:65aac9b5e380eae928db3c8e238d9bc0d61a9320fdc2bc7a2f6c87d6fedf9208"
        self.assertEqual(["EQBl…CALE", "xy", "GRAM"], [name_of(SimpleNamespace(symbol="\u202e", asset=raw)), name_of({"symbol": "x\ud800y"}), name_of({"symbol": "GRAM\n", "asset": "native"})])

    @unittest.skipUnless(CASES, "sdk/fixtures is not here")
    def test_every_amount(self):
        self.assertGreaterEqual(len(CASES["amounts"]), 20)
        for x in CASES["amounts"]:
            of = x["of"]
            for y in (of, SimpleNamespace(**of)) if isinstance(of, dict) else (of,):
                for units in (x["units"], int(x["units"])):
                    with self.subTest(x["text"]):
                        self.assertEqual(x["text"], format_amount(units, y, x.get("digits")))

    def test_the_language(self):
        self.assertEqual(["Done."] * 2 + ["Готово."] * 2, [explain("success", x)[0] for x in ("en", "de", "ru", "ru-RU")])
        self.assertEqual((["It did not work."], ["constructor"], ["__class__"]), (explain(ValueError("x")), explain("constructor"), explain("__class__")))

    def test_decimals_have_to_be_named(self):
        for f in (lambda: parse_units("5"), lambda: format_units(5)):
            with self.assertRaises(TypeError):
                f()
        self.assertEqual(("-1.5\u00a0USD₮", "1.23"), (format_amount(-1_500_000, SimpleNamespace(symbol="USD₮", decimals=6)), format_gram(1_239_999_999, 2)))
        for bad in (1.5, "1.5", True, None):
            with self.assertRaises(OneShotError):
                format_amount(bad, "GRAM")


if __name__ == "__main__":
    unittest.main()
