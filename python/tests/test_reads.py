"""Who is asked about the chain, and what is believed: three made-up servers that speak like the real ones. No network."""

import base64
import json
import sys
import time
import unittest
from pathlib import Path
from unittest import mock

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "src"))
sys.path.insert(0, str(ROOT / "tests"))

from test_verify import V  # noqa: E402

from pepegun_oneshot._flow import Answer, Driver  # noqa: E402
from pepegun_oneshot.verify import Unread, tonapi_reads, toncenter_reads  # noqa: E402
from pepegun_oneshot.verify import reads as r  # noqa: E402
from pepegun_oneshot.verify.cell import parse_boc  # noqa: E402

READS = next((c["reads"] for c in V["cases"] if any(c["reads"]["accounts"].values()) and any(c["reads"]["wallets"].values())), None)


class Net:
    """how each of the three behaves: yes, none, fail, far"""

    def __init__(self, height=90_000_000, **say):
        self.say, self.height, self.asked = {"orbs": "yes", "center": "yes", "api": "yes", **say}, height, []

    def __call__(self, q):
        who = "orbs" if "orbs" in q.url else "center" if "toncenter" in q.url else "api"
        if q.body and " " in q.body:  # (Orbs' gateway cuts a question at its first space)
            return Answer(422, {}, '{"detail": "Expecting value: line 1 column 7 (char 6)"}')
        b, how = json.loads(q.body) if q.body else None, self.say[who]
        what = (b["params"]["method"] if b["method"] == "runGetMethod" else b["method"]) if b else next((x for x in ("masterchain-head", "get_wallet_address", "get_wallet_data") if x in q.url), "account")
        self.asked.append(f"{who} {what}")
        ok = lambda j: Answer(200, {}, json.dumps(j))  # noqa: E731
        if what == "getMasterchainInfo":
            return ok({"result": {"last": {"seqno": self.height}}})
        if what == "masterchain-head":
            return ok({"seqno": self.height})
        if how == "fail":
            return Answer(500, {}, '{"error": "out of order"}')
        block, none = {"block_id": {"seqno": self.height - (500_000 if how == "far" else 0)}}, how == "none"
        cell, x = r.address_bag(JW), ACCOUNT
        code, data = V["codes"][x["code"]], x["data"]
        to_hex = lambda s: base64.b64decode(s).hex()  # noqa: E731
        if who == "api":
            if what == "account":
                return ok({"status": "nonexist"} if none else {"status": "active", "code": to_hex(code), "data": to_hex(data), "balance": 5})
            return ok({"exit_code": 11, "stack": []} if none else {"exit_code": 0, "stack": [{"cell": to_hex(cell)} if what == "get_wallet_address" else {"num": "0x7"}]})
        if what == "getAddressInformation":
            return ok({"result": {"state": "uninitialized", **block} if none else {"state": "active", "code": code, "data": data, "balance": "5", **block}})
        return ok({"result": {**block, "exit_code": 11 if none else 0, "stack": [] if none else [["cell", {"bytes": cell}] if what == "get_wallet_address" else ["num", "0x7"]]}})


if READS:
    AT, ACCOUNT = next((a, x) for a, x in READS["accounts"].items() if x)
    (COIN, OWNER), JW = next((k.split("|"), w) for k, w in READS["wallets"].items() if w)


def three():
    with mock.patch.object(r, "_shared", None):
        return r.public_reads()


@unittest.skipUnless(READS, "the vectors are not here")
class WhoIsBelieved(unittest.TestCase):
    def setUp(self):
        r._free.clear()

    def ask(self, reads, net, what, *args):
        return Driver(net, sleep=lambda s: None).run(reads.flow(what, *args))

    def test_each_servers_own_words(self):
        for reads in (toncenter_reads("k"), tonapi_reads("t"), three()):
            a = self.ask(reads, Net(), "account", AT)
            self.assertEqual((parse_boc(V["codes"][ACCOUNT["code"]]).hash, parse_boc(ACCOUNT["data"]).hash, 5), (a.code.hash, a.data.hash, a.balance))
            self.assertEqual((JW, 7), (self.ask(reads, Net(), "wallet_of", COIN, OWNER), self.ask(reads, Net(), "held", JW)))

    def test_one_that_fails_and_one_that_says_nothing(self):
        self.assertIsNotNone(self.ask(three(), Net(orbs="fail"), "account", AT))
        self.assertIsNotNone(self.ask(three(), Net(orbs="none"), "account", AT))
        self.assertIsNone(self.ask(three(), Net(orbs="none", center="none", api="none"), "account", AT))
        net = Net(orbs="none", center="fail", api="fail")
        with self.assertRaisesRegex(Unread, "only one server"):
            self.ask(three(), net, "account", AT)
        self.assertEqual(2, net.asked.count("orbs getAddressInformation"))
        with self.assertRaisesRegex(Unread, "nobody could be asked .*out of order"):
            self.ask(three(), Net(orbs="fail", center="fail", api="fail"), "account", AT)

    def test_a_gateway_far_behind(self):
        net = Net(orbs="far")
        self.assertIsNotNone(self.ask(three(), net, "account", AT))
        self.assertTrue({"center getAddressInformation", "api account"} & set(net.asked))

    def test_the_height_is_asked_anew(self):
        net, reads, t0 = Net(), three(), time.monotonic()
        self.ask(reads, net, "account", AT)
        net.asked.clear()
        self.ask(reads, net, "account", AT)
        self.assertEqual(["orbs getAddressInformation"], net.asked)
        with mock.patch.object(r.time, "monotonic", lambda: t0 + 301):
            self.ask(reads, net, "account", AT)
        self.assertTrue(any("head" in x or "getMasterchainInfo" in x for x in net.asked), net.asked)

    def test_whose_wallet_is_asked_once(self):
        net, reads = Net(), toncenter_reads("k")
        t0 = time.monotonic()
        for later, asked in ((0, 1), (1, 1), (599, 1), (605, 2), (1100, 2), (1300, 3)):  # (and anew after ten minutes)
            with mock.patch.object(r.time, "monotonic", lambda at=t0 + later: at):
                self.assertEqual(JW, self.ask(reads, net, "wallet_of", COIN, OWNER))
            self.assertEqual(asked, len(net.asked), later)

    def test_a_number_as_servers_write_it(self):
        """hex after 0x, else ten figures (010 is ten); anything else is no answer"""
        self.assertEqual([31, 31, 10, 0], [r.number(x) for x in ("0x1F", "31", "010", "0x0")])
        for bad in ("", "0x", "-0x1", "-5", " 5", "5 ", "1e3", "0b11", "0o17", "1_000", "5.0", "x", "٣", 5, None, [], "0x" + "f" * 65):
            with self.assertRaises(ValueError):
                r.number(bad)

    def test_one_line_without_a_key(self):
        slept = []
        for _ in range(3):
            Driver(Net(), sleep=slept.append).run(toncenter_reads().flow("held", JW))
        self.assertEqual([1, 2], [round(x / 1.1) for x in slept])


if __name__ == "__main__":
    unittest.main()
