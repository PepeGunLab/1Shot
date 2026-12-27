"""Every recorded answer of the service (fixtures/answers.json) becomes its dataclass, and no field of it is one the library does not know."""

import dataclasses
import json
import sys
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "src"))

from pepegun_oneshot import models as m  # noqa: E402

AT = ROOT.parent / "fixtures" / "answers.json"
A = json.loads(AT.read_text("utf-8")) if AT.exists() else {}
KIND = {"quote": m.Quote, "build": m.Build, "track": m.Track, "tokens": m.TokenPage, "token": m.Token, "pools": m.PoolPage, "health": m.Health, "venues": m.Venues, "latest": m.LatestSwaps, "unlock": m.Unlock, "me": m.Me, "stats": m.Stats, "coins": m.Coins, "coin": m.CoinPage}


def strange(x, at=""):
    """the fields of an answer that its dataclass has no name for"""
    if isinstance(x, list):
        return [y for i, v in enumerate(x) for y in strange(v, f"{at}[{i}]")]
    if not dataclasses.is_dataclass(x):
        return []
    known = {f.metadata.get("wire", m._camel(f.name)): f.name for f in dataclasses.fields(x) if f.name != "raw"}
    return [f"{at}.{k}" for k in x.raw if k not in known] + [y for wire, name in known.items() if wire in x.raw for y in strange(getattr(x, name), f"{at}.{wire}")]


@unittest.skipUnless(A, "fixtures/answers.json is not here")
class Answers(unittest.TestCase):
    def test_all_of_them(self):
        n = 0
        for name, x in A.items():
            cls = KIND.get(name.split("_")[0])
            if x["status"] != 200 or not cls:
                continue
            with self.subTest(name):
                got = m.from_wire(cls, x["answer"])
                self.assertEqual([], strange(got, name))
                n += 1
        self.assertGreaterEqual(n, 40)


if __name__ == "__main__":
    unittest.main()
