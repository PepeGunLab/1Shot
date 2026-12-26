"""The check against sdk/vectors: every real build passes with the very same legs, every altered one is refused; the same of the word that opens a wallet with Blum's coins. And verify_build around it: what it takes from a quote.

    python3 -m unittest discover -s tests        (from sdk/python; needs nothing installed)
"""

import asyncio
import gzip
import json
import random
import sys
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "src"))

from pepegun_oneshot.models import Quote, from_wire  # noqa: E402
from pepegun_oneshot.verify import Unread, averify_build, verify_build  # noqa: E402
from pepegun_oneshot.verify.cell import CellError, any_bag, bytes_of, friendly, parse_boc  # noqa: E402
from pepegun_oneshot.verify.check import Account, No, Terms, check, check_unlock  # noqa: E402

VECTORS = ROOT.parent / "vectors" / "verify.json.gz"
V = json.loads(gzip.decompress(VECTORS.read_bytes())) if VECTORS.exists() else {"codes": {}, "cases": [], "quotes": [], "unlocks": []}


class Reads:
    """the answers written down with a case; a question that is not there is a mistake of this library"""

    def __init__(self, case, bag=parse_boc, wallets=None):
        self.r, self.bag, self.missing = {**case["reads"], "wallets": {**case["reads"]["wallets"], **(wallets or {})}}, bag, []

    def account(self, a):
        if a not in self.r["accounts"]:
            self.missing.append(a)
            raise LookupError(a)
        x = self.r["accounts"][a]
        return x and Account(self.bag(V["codes"][x["code"]]), self.bag(x["data"]), int(x["balance"]))

    def wallet_of(self, m, o):
        k = f"{m}|{o}"
        if k not in self.r["wallets"]:
            self.missing.append(k)
            raise LookupError(k)
        return self.r["wallets"][k]

    def held(self, w):
        if w not in self.r["held"]:
            self.missing.append(w)
            raise LookupError(w)
        return int(self.r["held"][w])


def judge(case, request, reads, impact=0):
    """→ (Checked, "") or (None, why)"""
    a = case["ask"]
    return drive(check(request, Terms(a["side"], a["wallet"], a["master"], int(a["amountIn"]), int(a["minOut"]), a["slippageBps"], [(f["to"], int(f["nano"])) for f in a["fees"]], a["maxMessages"], a["now"], a.get("cutBps") or 0, impact)), reads)


def drive(flow, reads):
    answer = error = None
    try:
        while True:
            ask = flow.throw(error) if error else flow.send(answer)
            answer = error = None
            try:
                answer = getattr(reads, ask.what)(*ask.args)
            except Exception as e:  # noqa: BLE001
                error = e
    except StopIteration as end:
        return end.value, ""
    except (No, CellError, LookupError, ValueError, TypeError, KeyError) as e:
        return None, f"{type(e).__name__}: {e}"


def quote_of(case, **over):
    a = case["ask"]
    fees, sell = [f["nano"] for f in a["fees"]], a["side"] == "sell"
    coin = {"asset": a["master"], "symbol": "X", "decimals": 9, "check": {"verdict": "ok", "buyTaxBps": a.get("cutBps") or 0, "sellTaxBps": 0}}
    gram = {"asset": "native", "symbol": "GRAM", "decimals": 9}
    j = {"quoteId": "q", "expiresAt": 0, "side": a["side"], "wallet": a["wallet"], "from": coin if sell else gram, "to": gram if sell else coin, "amountIn": a["amountIn"], **case["quote"],
         "slippageBps": a["slippageBps"], "priceImpactBps": 0, "route": {"kind": "single", "legs": []}, "defaultPool": None, "savedNano": None,
         "transaction": {"messageCount": 1, "attachedNano": "1", "requiredBalanceNano": "1", "networkFeeNano": "1"}, "fees": {"platformFeeNano": fees[0] if fees else "0", "partnerFeeNano": fees[1] if len(fees) > 1 else "0", "how": "separate-message"},
         "gramUsd": None, "mustAccept": [], "warnings": []}  # fmt: skip
    return from_wire(Quote, {**j, **over})


@unittest.skipUnless(V["cases"], "sdk/vectors is not here")
class TheVectors(unittest.TestCase):
    def test_real_builds_pass_with_the_same_legs(self):
        apart = 0
        for c in V["cases"]:
            with self.subTest(c["name"]):
                reads = Reads(c)
                got, why = judge(c, c["request"], reads)
                self.assertEqual("", why)
                e = c["expect"]
                self.assertEqual([(x["exchange"], x["venue"], x["pool"], x["hub"], int(x["amountIn"]), int(x["min"]), int(x["gasNano"]), int(x["queryId"]), x["deadline"]) for x in e["legs"]],
                                 [(x.exchange, x.venue, x.pool, x.hub, x.amount_in, x.min, x.gas_nano, x.query_id, x.deadline) for x in got.legs])  # fmt: skip
                self.assertEqual((int(e["gasNano"]), e["accounts"], []), (got.gas_nano, sorted(got.accounts), reads.missing))
                self.assertEqual(c["request"]["messages"], got.request["messages"])
                for t in c.get("also", ()):
                    got, why = judge(c, t["request"], reads, t["impactBps"])
                    self.assertEqual("", why, t["name"])
                    apart += 1
        self.assertGreaterEqual(len(V["cases"]), 101)
        self.assertGreaterEqual(apart, 12)

    def test_altered_builds_are_refused(self):
        n, passed, missing = 0, [], []
        for c in V["cases"]:
            for t in c["altered"]:
                reads = Reads(c)
                got, _ = judge(c, t["request"], reads, t.get("impactBps", 0))
                missing += reads.missing
                n += 1
                if got:
                    passed.append(f"{c['name']}: {t['name']}")
        self.assertEqual(([], []), (passed, missing))
        self.assertGreaterEqual(n, 3653)

    def test_the_unlock_of_blums_coins(self):
        n = 0
        for c in V["unlocks"]:
            go = lambda q, ask, reads: drive(check_unlock(q, ask["wallet"], ask["master"], ask["now"]), reads)  # noqa: E731
            reads = Reads(c)
            got, why = go(c["request"], c["ask"], reads)
            self.assertEqual("", why, c["name"])
            self.assertEqual((c["expect"]["at"], int(c["expect"]["gasNano"]), int(c["expect"]["queryId"]), c["request"]["messages"], []), (got.at, got.gas_nano, got.query_id, got.request["messages"], reads.missing))
            for x in c["altered"]:
                reads = Reads(c, wallets=x.get("wallets"))
                self.assertIsNone(go(x["request"], {**c["ask"], **x.get("ask", {})}, reads)[0], f"{c['name']}: {x['name']}")
                self.assertEqual([], reads.missing, x["name"])
                n += 1
        self.assertGreaterEqual(n, 50)

    def test_accounts_as_servers_write_them(self):
        c = V["cases"][0]
        self.assertEqual("", judge(c, c["request"], Reads(c, lambda s: any_bag(bytes_of(s))))[1])

    def test_noise_never_passes_and_never_escapes(self):
        rnd, c = random.Random(7), next(x for x in V["cases"] if x["ask"]["side"] == "buy")
        good = c["request"]["messages"][0]["payload"]
        for _ in range(3_000):
            b = bytearray(bytes_of(good))
            for _ in range(rnd.randint(1, 4)):
                b[rnd.randrange(len(b))] = rnd.randrange(256)
            import base64

            m = [{**c["request"]["messages"][0], "payload": base64.b64encode(bytes(b)).decode()}, *c["request"]["messages"][1:]]
            if m[0]["payload"] != good:
                self.assertIsNone(judge(c, {**c["request"], "messages": m}, Reads(c))[0])
        for odd in (None, [], {}, {"messages": 5}, {"messages": [None]}, {"messages": [{}], "network": "-239", "validUntil": 1}, {"messages": [{"address": 1, "amount": 1}] * 2, "network": "-239", "validUntil": c["ask"]["now"] + 60}):
            proof = verify_build(quote_of(c), odd, Reads(c), now=c["ask"]["now"])  # type: ignore[arg-type]
            self.assertFalse(proof.ok)


@unittest.skipUnless(V["cases"], "sdk/vectors is not here")
class VerifyBuild(unittest.TestCase):
    def setUp(self):
        self.case = next(x for x in V["cases"] if x["ask"]["side"] == "buy" and len(x["ask"]["fees"]) == 1 and not x["ask"].get("cutBps"))
        self.tx, self.now = self.case["request"], self.case["ask"]["now"]

    def test_every_case_through_the_quotes_own_numbers(self):
        for c in V["cases"]:
            a = c["ask"]
            proof = verify_build(quote_of(c), c["request"], Reads(c), now=a["now"], max_messages=a["maxMessages"], partner_fee_to=a["fees"][1]["to"] if len(a["fees"]) > 1 else None)
            self.assertTrue(proof.ok, f"{c['name']}: {proof.why}")

    def test_the_numbers_of_a_quote_alone(self):
        """messages that do just what these numbers say are refused all the same when the numbers do not hold together, or when a fee is more than its part of what the person is shown"""
        by, bad, sound, refused, fees = {c["name"]: c for c in V["cases"]}, [], 0, 0, 0
        for q in V["quotes"]:
            c = by[q["case"]]
            a, why = c["ask"], None
            try:
                proof = verify_build(quote_of(c, **q["quote"]), q["request"], Reads(c), now=a["now"], max_messages=a["maxMessages"], partner_fee_to=a["fees"][1]["to"] if len(a["fees"]) > 1 else None)
                why = proof.why if not proof.ok else None
            except ValueError as e:  # (numbers that are none do not even become a Quote)
                why = f"the quote does not hold together: {e}"
            if (why is None) == ("why" in q) or why and not why.startswith(q["why"]):
                bad.append(f"{c['name']}: {q['name']}: {why or 'passes'}")
            sound, refused, fees = sound + (why is None), refused + (why is not None), fees + ("fee" in (why or "") and "hold" not in why)
        self.assertEqual([], bad[:6])
        self.assertTrue(refused >= 800 and fees >= 288 and sound >= 659, (refused, fees, sound))

    def test_what_is_not_agreed(self):
        q, a = quote_of(self.case), self.case["ask"]
        go = lambda quote, **kw: verify_build(quote, self.tx, Reads(self.case), **{"now": self.now, **kw})  # noqa: E731
        bad = {
            "twice the least amount": go(quote_of(self.case, minAmountOut=str(2 * q.min_amount_out))),
            "a fee of a tenth": go(quote_of(self.case, fees={"platformFeeNano": str(q.amount_in // 10), "partnerFeeNano": "0", "how": "x"})),
            "another wallet": go(q, wallet="0:" + "11" * 32),
            "after its time": go(q, now=self.tx["validUntil"] + 1),
            "a unit less agreed": go(quote_of(self.case, amountIn=str(int(a["amountIn"]) - 1))),
        }
        for name, proof in bad.items():
            self.assertFalse(proof.ok or proof.unread or not proof.why, name)

    def test_a_partners_fee_only_to_the_address_named(self):
        c = next(x for x in V["cases"] if len(x["ask"]["fees"]) == 2)
        go = lambda to: verify_build(quote_of(c), c["request"], Reads(c), now=c["ask"]["now"], partner_fee_to=to)  # noqa: E731
        self.assertEqual([False, True, False], [go(None).ok, go(c["ask"]["fees"][1]["to"]).ok, go("0:" + "e5" * 32).ok])

    def test_nobody_answers(self):
        class Deaf:
            def account(self, a):
                raise Unread("nobody")

            wallet_of = held = lambda self, *a: (_ for _ in ()).throw(Unread("nobody"))

        proof = verify_build(quote_of(self.case), self.tx, Deaf(), now=self.now)
        self.assertEqual((False, True), (proof.ok, proof.unread))

    def test_asyncio_with_coroutines(self):
        inner = Reads(self.case)

        class Later:
            async def account(self, a):
                await asyncio.sleep(0)
                return inner.account(a)

            async def wallet_of(self, m, o):
                return inner.wallet_of(m, o)

            async def held(self, w):
                return inner.held(w)

        self.assertTrue(asyncio.run(averify_build(quote_of(self.case), self.tx, Later(), now=self.now)).ok)


class Addresses(unittest.TestCase):
    def test_friendly(self):
        self.assertEqual(("0:b113a994b5024a16719f69139328eb759596c38a25f59028b146fecdc3621dfe", True), friendly("EQCxE6mUtQJKFnGfaROTKOt1lZbDiiX1kCixRv7Nw2Id_sDs"))
        for x in ("EQCxE6mUtQJKFnGfaROTKOt1lZbDiiX1kCixRv7Nw2Id_sDt", "kQCxE6mUtQJKFnGfaROTKOt1lZbDiiX1kCixRv7Nw2Id_nhm", "", "x" * 48, None):
            with self.assertRaises(ValueError):
                friendly(x)  # type: ignore[arg-type]


class TheConstants(unittest.TestCase):
    @unittest.skipUnless((ROOT.parent / "vectors" / "constants.json").exists(), "sdk/vectors is not here")
    def test_they_are_the_engines(self):
        self.assertEqual((ROOT.parent / "vectors" / "constants.json").read_bytes(), (ROOT / "src/pepegun_oneshot/verify/constants.json").read_bytes())


if __name__ == "__main__":
    unittest.main()
