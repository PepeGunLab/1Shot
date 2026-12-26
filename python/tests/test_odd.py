"""Answers that are not what the contract says, in every place of them: told as ``bad_response`` (or as another error of this library), never as a mistake of the language; and once a wallet has signed, nothing hides
which swap it was, or how it ended. No network."""

import asyncio
import json
import sys
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "src"))
sys.path.insert(0, str(ROOT / "tests"))

import test_client as T  # noqa: E402
from test_client import ASK, COIN, KEY, ME, NOW, SWAP  # noqa: E402

from pepegun_oneshot import GRAM, AsyncOneShot, OneShot, OneShotError, explain, parse_gram  # noqa: E402
from pepegun_oneshot._flow import Answer  # noqa: E402
from pepegun_oneshot.stream import watch  # noqa: E402

GONE = object()
ODD = [GONE, None, 0, -1, 1.5, "", "x", "-1", "1e3", True, [], {}, [None], [5], {"a": None}, float("inf")]
TX = {"validUntil": NOW + 100, "from": ME, "network": "-239", "messages": [{"address": "EQ", "amount": "5", "payload": "te6"}, {"address": "EQ", "amount": "6"}]}
LEG = {"dex": "stonfi", "venue": "stonfi-v2", "pool": COIN, "amountIn": "3", "amountOut": "4", "minAmountOut": "3", "priceImpactBps": 5, "feeBps": None}
QUOTE = T.quote(mustAccept=["honeypot"], warnings=["taxed", "high_price_impact"], savedNano="7", gramUsd=1.2, blockTime=NOW, defaultPool={"dex": "dedust", "venue": "dedust-v2", "pool": COIN, "amountOut": "5"},
                route={"kind": "split", "legs": [{**LEG, "stop": {"asset": ME, "symbol": "USD₮", "decimals": 6, "minAmount": "3", "expectedAmount": "4"}}, LEG]})  # fmt: skip
BUILD = T.build(transaction=TX)
TRACK = T.track("refunded", received=[{"asset": GRAM, "symbol": "GRAM", "decimals": 9, "amount": "7000000000", "exact": True}], returned=[{"asset": ME, "symbol": "X", "decimals": 9, "amount": "9", "exact": True}],
                legs=[{"queryId": "1", "dex": "moon", "status": "refunded", "reason": "graduated", "received": {"asset": GRAM, "symbol": "GRAM", "decimals": 9, "amount": "7", "exact": True}}, {"queryId": "2", "dex": "stonfi", "status": "success", "reason": None, "received": None}])  # fmt: skip


def mutants(x, path=()):
    """the same answer with one place of it changed, every place in its turn"""
    if path:
        for o in ODD:
            yield ".".join(map(str, path)), o, o
    inside = x.items() if isinstance(x, dict) else enumerate(x) if isinstance(x, list) else ()
    for k, v in inside:
        for at, now, new in mutants(v, (*path, k)):
            copy = x.copy()
            if new is GONE:
                del copy[k]
            else:
                copy[k] = new
            yield at, now, copy


def called(f):
    """what came of it: an error that is none of this library's is a mistake here"""
    try:
        return f()
    except OneShotError as e:
        return e


class Odd(unittest.TestCase):
    def shot(self, answer, status=200):
        return OneShot(transport=lambda q: Answer(status, {}, answer if isinstance(answer, str) else json.dumps(answer)), retries=0)

    def test_reading(self):
        coin = {"address": COIN, "friendly": COIN, "symbol": "X", "name": "X", "decimals": 9, "gramLiquidityNano": "5", "poolCount": 1, "check": {"verdict": "ok", "buyTaxBps": 0, "sellTaxBps": 0}, "symbolRank": 1, "symbolCount": 1}
        trade = {k: v for k, v in SWAP.items() if k != "max_messages"}

        def told(s):
            q = s.quote(**trade)
            return [explain(q, x) for x in ("en", "ru", "zh")]

        calls = [
            ("quote", QUOTE, told),
            ("tokens", {"tokens": [coin], "nextCursor": None, "gramUsd": 1}, lambda s: (s.tokens(), s.tokens_by_address([COIN]), s.find("X"))),
            ("token", coin, lambda s: (s.find(COIN), s.amount(COIN, "2"))),
            ("pools", {"pools": [{"address": ME, "dex": "moon", "venue": "moon-clmm", "assets": [None, COIN], "reserves": ["1", "2"]}], "nextCursor": None}, lambda s: s.pools()),
            ("balances", {"native": "5", COIN: None}, lambda s: s.balances(ME, ["GRAM", COIN])),
            ("build", BUILD, lambda s: s.build("q1", wallet=ASK["wallet"])),
            ("unlock", {"locked": True, "trackId": "t1", "transaction": TX}, lambda s: s.unlock_transaction(ME, COIN)),
            ("track", TRACK, lambda s: s.track("t1")),
        ]
        n, codes, other = 0, {}, []
        for what, body, f in calls:
            for at, now, x in [*mutants(body), *(("", o, o) for o in (None, 5, "x", [], [5], True))]:
                with self.subTest(what=what, at=at, now=repr(now)):
                    r = called(lambda x=x, f=f: f(self.shot(x)))
                    n, code = n + 1, r.code if isinstance(r, OneShotError) else "fine"
                    codes[code] = codes.get(code, 0) + 1
                    if code not in ("fine", "bad_response", "unknown_token", "not_found"):
                        other.append((what, at, now, code))
        self.assertEqual([], other[:5])
        self.assertTrue(n > 2000 and codes["bad_response"] > 1000 and codes["fine"] > 200, (n, codes))

    def test_texts_that_are_no_json(self):
        for text in ("", "<html>", "null", "[1]", "NaN", "[" * 100_000, '{"a":' * 100_000, "9" * 10_000, '{"tokens": ' + "9" * 10_000 + "}", "\ufeff{}"):
            self.assertEqual("bad_response", called(lambda text=text: self.shot(text).tokens()).code, text[:20])

    def test_headers_that_are_no_numbers(self):
        for v in ("²", "٣", "-1", "1.5", "", "9" * 5000, "x"):
            shot = OneShot(transport=lambda q, v=v: Answer(429, {"ratelimit-limit": v, "ratelimit-remaining": v, "ratelimit-reset": v, "retry-after": v}, "{}"), retries=0, patience=0.0)
            self.assertEqual("rate_limited", called(shot.tokens).code)

    def test_errors_of_the_service(self):
        n = 0
        for status in (400, 409, 500, 503):
            for at, now, x in mutants({"error": {"code": "quote_moved", "message": "m", "details": {"reason": "later", "field": "x"}, "requestId": "r"}}):
                e = called(lambda x=x, status=status: self.shot(x, status).tokens())
                self.assertIsInstance(e, OneShotError, (at, now))
                self.assertTrue(isinstance(e.message, str) and isinstance(e.code, str) and (e.request_id is None or isinstance(e.request_id, str)) and isinstance(e.details, dict), (at, now, repr(e)))
                n += 1
        self.assertGreater(n, 300)

    def whole(self, m, what, tracks):
        """one swap from its first to its last request, with an odd place in one of the answers"""
        at, now, x = m
        case, signed = self.case, []
        script = {"quote": [QUOTE], "build": [BUILD], "track": [TRACK], what: [x, TRACK] if what == "track" else [x]}
        r, signed = case.swap(T.Server(**script), accept=["honeypot"], max_impact_bps=10_000, every=0.0)
        if not isinstance(r, Exception):
            self.assertTrue(r.status == "refunded" or at == "status", (what, at, now, r.status))
            explain(r, "en")
            explain(r, "ru")
            return True
        self.assertIsInstance(r, OneShotError, (what, at, now, repr(r)))
        if signed:
            self.assertTrue(r.track_id == "t1" or what == "build" and r.track_id, (what, at, now, repr(r)))
        return False

    def test_the_whole_way(self):
        n = ends = 0
        for self.case in (T.TestSwap(), T.TestSwapAsync()):
            for what, body in (("quote", QUOTE), ("build", BUILD), ("track", TRACK)):
                for i, m in enumerate(mutants(body)):
                    if self.case.asynchronous and i % 5:
                        continue
                    ends += self.whole(m, what, None)
                    n += 1
        self.assertTrue(n > 2000 and ends > 500, (n, ends))

    def test_what_cannot_be_read_of_a_track_is_left_out(self):
        for case in (T.TestSwap(), T.TestSwapAsync()):
            r, _ = case.swap(T.Server(track=[{**TRACK, "received": [{"asset": GRAM, "amount": "1.5"}, {"asset": GRAM, "symbol": 5, "decimals": "x", "amount": "2000000000"}, None, 7], "legs": "none", "returned": None, "txHash": 5, "validUntil": "x", "updatedAt": None}]))
            t = r.track
            self.assertEqual(("refunded", [(GRAM, None, None, 2_000_000_000, True)], [], [], None, 0, 0), (r.status, [(x.asset, x.symbol, x.decimals, x.amount, x.exact) for x in r.received], t.returned, t.legs, r.tx_hash, t.valid_until, t.updated_at))

    def test_what_confirm_gives_back(self):
        for case in (T.TestSwap(), T.TestSwapAsync()):
            for said, code in (({}, "invalid_request"), ({"accept": ["honeypot"]}, "invalid_request"), (object(), "invalid_request"), (False, "declined"), (None, "declined"), (0, "declined"), ("yes", "declined"), (1, "declined"), ([["honeypot"]], "risk_not_accepted"), (["honeypot"], "success"), (("honeypot",), "success"), ({"honeypot"}, "success")):
                r, signed = case.swap(T.Server(quote=[QUOTE]), confirm=lambda q, b, said=said: said, max_impact_bps=10_000)
                self.assertEqual((code, 1 if code == "success" else 0), (getattr(r, "code", None) or r.status, len(signed)), repr(said))

    def test_whatever_a_wallet_gives_back_or_throws(self):
        class Mute(Exception):
            def __str__(self):
                raise RuntimeError("not even a word")

        def fail(e):
            def sign(_tx):
                raise e

            return sign

        def mute(_t):
            raise Mute

        for case in (T.TestSwap(), T.TestSwapAsync()):
            for back in ({"boc": 5}, {"hash": {}}, {"boc": None, "hash": "ab"}, {"boc": b"\1\2"}, [], 5, object(), b"\1"):
                self.assertEqual("success", getattr(case.swap(T.Server(), sign=lambda _tx, back=back: back)[0], "status", None), repr(back))
            for e in (Mute(), KeyError(), ValueError(5)):
                self.assertEqual("success", getattr(case.swap(T.Server(), sign=fail(e))[0], "status", None), type(e).__name__)
            r = case.swap(T.Server(), on_status=mute)[0]
            self.assertEqual(("aborted", "t1"), (r.code, r.track_id))
            # (and his own on_response, when it fails after the signature)
            shot = case.shot(T.Server(), on_response=lambda x: mute(x) if x.kind == "track" else None)
            r = called(lambda case=case, shot=shot: case.do(shot.swap(**T.SWAP, verify=False, sign=lambda _tx: None, every=0.0)))
            self.assertEqual(("aborted", "t1"), (r.code, r.track_id))

    def test_quotes_that_do_not_hold_together(self):
        """from a service that lies: nothing is built of them, with ``confirm`` or without"""
        out = int(ASK["minOut"]) * 100 // 97
        fair = {"amountOut": str(out), "slippageBps": 300}
        for case in (T.TestSwap(), T.TestSwapAsync()):
            for o, code, why in (({"minAmountOut": str(out * 9 // 10)}, "bad_response", "less than its slippage allows"), ({"minAmountOut": str(out + 1)}, "bad_response", "more than it expects"), ({"minAmountOut": "0"}, "amount_too_small", "nothing"), ({"slippageBps": 9999}, "bad_response", "another slippage")):
                for confirm in (None, lambda q, b: True):
                    s = T.Server(quote=[T.quote(**{**fair, **o})])
                    r, signed = case.swap(s, confirm=confirm, slippage_bps=300)
                    self.assertEqual((code, "quote", []), (r.code, s.paths, signed))
                    self.assertIn(why, r.message)
            self.assertTrue(getattr(case.swap(T.Server(quote=[T.quote(**fair)]), slippage_bps=300)[0], "ok", False))

    def test_the_stream(self):
        """a message with an odd place is no end of the watch"""
        heard, still = [], []

        async def go():
            async def transport(_q):
                raise OSError("no network")

            w = watch(AsyncOneShot(KEY, transport=transport), GRAM, ASK["master"], int(ASK["amountIn"]), wallet=ASK["wallet"], slippage_bps=ASK["slippageBps"], on_error=lambda e, again: heard.append((e, again)), on_still=still.append)
            n = quotes = 0
            for msg in ({"type": "quote", "id": 0, "quote": QUOTE, "venues": None, "book": None}, {"type": "error", "id": 0, "error": {"code": "no_route", "message": "m", "details": {"reason": "later"}, "requestId": "r"}, "retryAfterMs": 5}, {"type": "still", "id": 0, "blockTime": 5}, {"type": "bye", "reason": "restart"}):
                for _at, _now, x in mutants(msg):
                    self.assertIsInstance(await w._hear(json.dumps(x)), str)
                    n, quotes, w._newest = n + 1, quotes + (w._newest is not None), None
            for text in ("[" * 100_000, "null", "5", "x"):
                self.assertEqual("", await w._hear(text))
            self.assertFalse(w._over)
            return n, quotes

        n, quotes = asyncio.run(go())
        self.assertTrue(n > 1000 and quotes > 50 and len(heard) > 100 and all(isinstance(e, OneShotError) and isinstance(e.code, str) and isinstance(e.message, str) for e, _ in heard), (n, quotes, len(heard)))
        self.assertTrue(all(x is None or isinstance(x, int) for x in still))

    def test_amounts_without_end(self):
        """a Decimal of ten letters may stand for a number of a million figures: an error, at once"""
        from decimal import Decimal

        for bad in (Decimal("1E+1000000"), Decimal("1E-1000000"), Decimal("0E+99999999"), Decimal("Infinity"), Decimal("NaN"), Decimal("sNaN"), "9" * 5000, "0." + "0" * 5000, 10**5000):
            for f in (parse_gram, lambda x: self.shot({}).quote(GRAM, COIN, x), lambda x: __import__("pepegun_oneshot").format_gram(x)):
                e = called(lambda bad=bad, f=f: f(bad))
                self.assertEqual("invalid_request", getattr(e, "code", e))
                self.assertLess(len(e.message), 200)
        self.assertEqual([10**29, 5 * 10**8, 1], [parse_gram(Decimal("1E+20")), parse_gram(Decimal("0.50")), parse_gram(Decimal("1E-9"))])


if __name__ == "__main__":
    unittest.main()
