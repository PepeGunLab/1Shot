"""The client, the whole way of a swap and waiting, against a made-up server: no network. Every story runs through OneShot and AsyncOneShot alike.

    python3 -m unittest discover -s tests
"""

import asyncio
import json
import subprocess
import sys
import time
import unittest
from decimal import Decimal
from pathlib import Path
from unittest import mock
from urllib.parse import parse_qs, urlsplit

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "src"))
sys.path.insert(0, str(ROOT / "tests"))

from test_verify import V, Reads  # noqa: E402

from pepegun_oneshot import GRAM, AsyncOneShot, OneShot, OneShotError, explain, format_gram, format_units, is_rejection, parse_gram, parse_units  # noqa: E402
from pepegun_oneshot._core import Core  # noqa: E402
from pepegun_oneshot._flow import Answer  # noqa: E402
from pepegun_oneshot.verify import Unread  # noqa: E402
from pepegun_oneshot.verify.cell import raw_address  # noqa: E402

KEY, COIN, ME = "p1s_sk_" + "S" * 43, "EQBlqsm144Dq6SjbPI4jjZvA1hqTIP3CvHovbIfW_t-SCALE", "0:" + "11" * 32
NOW = int(time.time())
ONE = next((c for c in V["cases"] if c["ask"]["side"] == "buy" and len(c["ask"]["fees"]) == 1 and not c["ask"].get("cutBps")), None)
ASK = ONE["ask"] if ONE else {"wallet": ME, "master": raw_address(COIN), "amountIn": "1000", "minOut": "900", "slippageBps": 100, "fees": [{"nano": "10000000"}], "maxMessages": 4, "now": NOW}
REQUEST = ONE["request"] if ONE else {"validUntil": NOW + 100, "messages": []}
ROUTE = {"kind": "single", "legs": []}
FEES = {"platformFeeNano": ASK["fees"][0]["nano"], "partnerFeeNano": "0", "how": "separate-message"}


def quote(**o):
    return {"quoteId": "q1", "expiresAt": NOW + 30, "side": "buy", "wallet": ASK["wallet"], "from": {"asset": GRAM, "symbol": "GRAM", "decimals": 9}, "to": {"asset": ASK["master"], "symbol": "X", "decimals": 9}, "amountIn": ASK["amountIn"],
            "amountOut": ASK["minOut"], "minAmountOut": ASK["minOut"], "slippageBps": ASK["slippageBps"], "priceImpactBps": 1, "route": ROUTE, "defaultPool": None, "savedNano": None, "gramUsd": None, "mustAccept": [], "warnings": [],
            "transaction": {"messageCount": 2, "attachedNano": "1", "requiredBalanceNano": "1", "networkFeeNano": "1"}, "fees": FEES, **o}  # fmt: skip


def build(**o):
    return {"quoteId": "q1", "buildId": "b1", "trackId": "t1", "wallet": {"address": ASK["wallet"], "friendly": "UQ"}, "side": "buy", "amountIn": ASK["amountIn"], "amountOut": ASK["minOut"], "minAmountOut": ASK["minOut"], "priceImpactBps": 1,
            "route": ROUTE, "queryIds": ["1"], "fees": FEES, "attachedNano": "1", "networkFeeNano": "1", "requiredBalanceNano": "1", "transaction": REQUEST, "warnings": [], **o}  # fmt: skip


def track(status, **o):
    got = [{"asset": ASK["master"], "symbol": "X", "decimals": 9, "amount": "7", "exact": True}] if status == "success" else []
    return {"status": status, "final": status != "pending", "received": got, "returned": [], "legs": [{"queryId": "1", "dex": "dedust", "status": status, "reason": None, "received": None}], "txHash": None if status == "pending" else "aa", "validUntil": NOW + 100, "updatedAt": NOW, **o}


def refuse(status, code, details=None, headers=None):
    return status, {"error": {"code": code, "message": code, "requestId": "r_1", **({"details": details} if details else {})}}, headers or {}


class Server:
    """answers by a function or, as a door, by scripts: the last answer of each again and again"""

    def __init__(self, f=None, **scripts):
        self.f, self.scripts, self.asked, self.n = f, scripts, [], {}

    def __call__(self, q):
        u = urlsplit(q.url)
        self.asked.append((q.method, u.path, {k: v[0] for k, v in parse_qs(u.query).items()}, json.loads(q.body) if q.body else None, q.headers))
        if self.f:
            a = self.f(self.asked[-1], len(self.asked))
        else:
            kind = u.path.rsplit("/", 1)[1]
            script = self.scripts.get(kind) or [{"quote": quote(), "build": build(), "track": track("success")}[kind]]
            i = self.n[kind] = self.n.get(kind, -1) + 1
            a = script[min(i, len(script) - 1)]
        if isinstance(a, Exception):
            raise a
        status, body, headers = a if isinstance(a, tuple) else (200, a, {})
        return Answer(status, {k.lower(): v for k, v in headers.items()}, body if isinstance(body, str) else json.dumps(body))

    @property
    def paths(self):
        return ",".join(a[1].rsplit("/", 1)[1] for a in self.asked)


SWAP = dict(from_=GRAM, to=ASK["master"], amount=int(ASK["amountIn"]), wallet=ASK["wallet"], slippage_bps=ASK["slippageBps"], max_messages=ASK["maxMessages"])


class Both(unittest.TestCase):
    """runs a story with both clients"""

    asynchronous = False

    def shot(self, server, **o):
        o = {"max_wait": 0.001, **o}
        if self.asynchronous:

            async def send(q):
                return server(q)

            return AsyncOneShot(o.pop("api_key", None), transport=send, **o)
        return OneShot(o.pop("api_key", None), transport=server, **o)

    def do(self, x):
        return asyncio.run(x) if self.asynchronous else x

    def fails(self, f):
        with self.assertRaises(OneShotError) as c:
            self.do(f())
        return c.exception

    def swap(self, server, **o):
        signed = []

        def sign(tx):
            signed.append(tx)
            return {"boc": "te6signed"}

        shot = self.shot(server)
        try:
            return self.do(shot.swap(**{**SWAP, "verify": False, "sign": sign, "every": 0.001, **o})), signed
        except Exception as e:  # noqa: BLE001
            return e, signed


class TestClient(Both):
    def test_every_call_as_the_contract_has_it(self):
        def f(a, _n):
            if a[1] == "/v1/quote":
                p = a[2]
                return 200, quote(side="buy", to={"asset": raw_address(p["to"]), "symbol": "X", "decimals": 9}, wallet=raw_address(p["wallet"]) if "wallet" in p else None, slippageBps=int(p.get("slippageBps", 100)), amountIn=p["amount"]), {"RateLimit-Limit": "20", "RateLimit-Remaining": "19", "RateLimit-Reset": "1", "X-Request-Id": "r_9"}
            if a[1].endswith("build"):
                return build(wallet={"address": a[3]["wallet"], "friendly": "UQ"})
            if a[1].endswith("track"):
                return track("pending")
            if a[1].endswith("balances"):
                return {GRAM: "12500000000", COIN: None}
            return {"status": "ok", "time": 1, "tokens": [], "pools": [], "swaps": []}

        s, seen = Server(f), []
        shot = self.shot(s, api_key=KEY, on_response=seen.append, base_url="https://x.test/")
        self.do(shot.health())
        self.do(shot.tokens("$PEPE & co", limit=5))
        self.do(shot.pools(COIN, dex="dedust"))
        self.do(shot.quote(GRAM, COIN, 10**10, slippage_bps=50, wallet=ME, exclude=["moon", "tonco"], direct=True, max_messages=255))
        self.do(shot.quote(GRAM, COIN, "1"))
        self.do(shot.build("q2.x", wallet=ME, valid_for_seconds=60, accept=["honeypot"]))
        self.do(shot.track("t1.x"))
        self.do(shot.track("t1.x", boc="te6="))
        self.do(shot.track("t1.x", hash="ab"))
        self.assertEqual({GRAM: 12500000000, COIN: None}, self.do(shot.balances(ME, [GRAM, COIN])))
        self.do(shot.latest_swaps())
        self.assertEqual([
            ("GET", "/v1/health", {}, None), ("GET", "/v1/tokens", {"search": "$PEPE & co", "limit": "5"}, None), ("GET", "/v1/pools", {"token": COIN, "dex": "dedust"}, None),
            ("GET", "/v1/quote", {"from": GRAM, "to": COIN, "amount": "10000000000", "slippageBps": "50", "wallet": ME, "exclude": "moon,tonco", "direct": "true", "maxMessages": "255"}, None), ("GET", "/v1/quote", {"from": GRAM, "to": COIN, "amount": "1"}, None),
            ("POST", "/v1/swap/build", {}, {"quoteId": "q2.x", "wallet": ME, "validForSeconds": 60, "accept": ["honeypot"]}),
            ("POST", "/v1/swap/track", {}, {"trackId": "t1.x"}), ("POST", "/v1/swap/track", {}, {"trackId": "t1.x", "externalBoc": "te6="}), ("POST", "/v1/swap/track", {}, {"trackId": "t1.x", "messageHash": "ab"}),
            ("GET", f"/v1/wallets/{ME.replace(':', '%3A')}/balances", {"assets": f"{GRAM},{COIN}"}, None), ("GET", "/v1/swaps/latest", {}, None),
        ], [a[:4] for a in s.asked])  # fmt: skip
        self.assertNotIn("authorization", s.asked[0][4])
        self.assertTrue(all(a[4]["authorization"] == f"Bearer {KEY}" for a in s.asked[1:]))
        self.assertEqual((19, "quote", "r_9", "/v1/wallets/{address}/balances"), (shot.limits["quote"].remaining, seen[3].kind, seen[3].request_id, seen[9].path))
        self.assertNotIn(ME[2:20], repr(seen))  # (longer than what the digits of a time can show by chance)

    def test_what_is_open_to_everybody(self):
        at = ROOT.parent / "fixtures" / "answers.json"
        if not at.exists():
            self.skipTest("fixtures/answers.json is not here")
        answers, seen = json.loads(at.read_text("utf-8")), []
        s = Server(lambda a, _n: (200, answers[{"/v1/stats": "stats", "/v1/coins": "coins"}.get(a[1], "coin")]["answer"], {"RateLimit-Limit": "10", "RateLimit-Remaining": "9", "RateLimit-Reset": "1"}))
        shot = self.shot(s, api_key=KEY, on_response=seen.append)
        stats, coins, coin = self.do(shot.stats()), self.do(shot.coins()), self.do(shot.coin(" jury "))
        self.assertEqual([("GET", "/v1/stats"), ("GET", "/v1/coins"), ("GET", "/v1/coins/jury")], [a[:2] for a in s.asked])
        self.assertTrue(all("authorization" not in a[4] for a in s.asked))
        self.assertEqual([("stats", "/v1/stats"), ("coins", "/v1/coins"), ("coins", "/v1/coins/{name}")], [(r.kind, r.path) for r in seen])
        day, venues = next(iter(stats.views.all.days.values())), stats.views.all.venues
        self.assertTrue(stats.views.bot.all.swaps > 0 and day.swaps > 0 and day.wallets > 0 and venues[0].name and venues[0].gram >= venues[1].gram)
        self.assertEqual(("gram", ""), (coins.coins[0].name, coins.coins[0].address))
        self.assertEqual(("JURY", 9, "ok", 2 * 10**15), (coin.symbol, coin.decimals, coin.check.verdict, coin.supply))
        self.assertTrue(coin.contract.startswith("-1:") and coin.pools[0].with_ and coin.chart.h[0] > 1_700_000_000 and coin.similar[0].name)
        self.assertEqual("invalid_request", self.fails(lambda: shot.coin(" ")).code)
        for ask, bad in ((lambda o: o.stats(), {"views": {}}), (lambda o: o.coins(), {"updatedAt": 1, "coins": [{"symbol": "X"}]}), (lambda o: o.coin("x"), {"name": "x"})):
            self.assertEqual("bad_response", self.fails(lambda ask=ask, bad=bad: ask(self.shot(Server(lambda *_: bad)))).code)

    def test_the_key_is_in_no_text(self):
        shot = self.shot(Server(lambda *_: OSError("x")), api_key=KEY, retries=0)
        e = self.fails(lambda: shot.tokens())
        self.assertNotIn("SSSS", "\n".join((repr(shot), str(e), repr(e), repr(e.__cause__), str(vars(e)))))

    def test_amounts(self):
        s = Server(lambda *_: quote())
        for x in (1.5, 0, True, "1.5", "-1", None):
            self.assertEqual("invalid_request", self.fails(lambda x=x: self.shot(s).quote(GRAM, COIN, x)).code)
        self.assertEqual([], s.asked)
        self.assertEqual((12_500_000_000, 1, 1_500_000, 5, 7 * 10**9), (parse_gram("12.5"), parse_gram("0.000000001"), parse_units(Decimal("1.50"), 6), parse_units("5", 0), parse_gram(7)))
        self.assertEqual(("12.5", "0.000000001", "-1.5", "0.12", "0", "5"), (format_gram(12_500_000_000), format_gram("1"), format_units(-1_500_000, 6), format_units(123_456_789, 9, 2), format_units(-1, 9, 2), format_units(5, 0)))
        for f in (lambda: parse_gram("1.0000000001"), lambda: parse_gram("1e9"), lambda: parse_gram(0.1), lambda: parse_gram(-1), lambda: format_gram(1.5), lambda: parse_units("1", -1)):
            with self.assertRaises(OneShotError):
                f()

    def test_pages_and_decimals(self):
        t = lambda s: {"address": "0:1", "friendly": "EQ", "symbol": s, "name": None, "decimals": 6, "gramLiquidityNano": "1", "poolCount": 1, "check": {"verdict": "ok"}, "symbolRank": 1, "symbolCount": 1}  # noqa: E731

        def f(a, _n):
            n = int(a[2].get("cursor", 0))
            return t("T") if a[1] != "/v1/tokens" else {"tokens": [t(f"T{n}"), t(f"U{n}")], "nextCursor": str(n + 1) if n < 2 else None}

        s = Server(f)
        shot = self.shot(s)
        if self.asynchronous:

            async def go():
                return [x.symbol async for x in shot.all_tokens("x")]

            got = asyncio.run(go())
        else:
            got = [x.symbol for x in shot.all_tokens("x")]
        self.assertEqual("T0 U0 T1 U1 T2 U2", " ".join(got))
        n = len(s.asked)
        self.assertEqual((1_500_000, 2_000_000, 2 * 10**9), (self.do(shot.amount(COIN, "1.5")), self.do(shot.amount(COIN, 2)), self.do(shot.amount(GRAM, "2"))))
        self.assertEqual(n + 1, len(s.asked))

    def test_coins_by_their_addresses(self):
        t = lambda a: {"address": a, "friendly": "EQ", "symbol": "T", "name": None, "decimals": 9, "gramLiquidityNano": "1", "poolCount": 1, "check": {"verdict": "ok"}, "symbolRank": 1, "symbolCount": 1}  # noqa: E731

        def f(a, _n):
            asked = a[2]["addresses"].split(",")
            return {"tokens": [t(x) for x in asked if x != "a7"], "nextCursor": None, "gramUsd": len(asked)}

        s = Server(f)
        shot = self.shot(s)
        self.assertEqual(([], None, 0), (lambda p: (p.tokens, p.next_cursor, len(s.asked)))(self.do(shot.tokens_by_address([]))))
        few = self.do(shot.tokens_by_address(x for x in ("a1", "a7", "a3")))
        self.assertEqual(("a1 a3", 3, 2), (" ".join(x.address for x in few.tokens), few.gram_usd, len(few.raw["tokens"])))
        self.assertEqual(["EQone"], [x.address for x in self.do(shot.tokens_by_address("EQone")).tokens])
        lot = self.do(shot.tokens_by_address([f"a{i}" for i in range(250)]))
        self.assertEqual((249, "a249", 50), (len(lot.tokens), lot.tokens[-1].address, lot.gram_usd))
        self.assertEqual([3, 1, 100, 100, 50], [len(a[2]["addresses"].split(",")) for a in s.asked])
        self.assertEqual({("addresses",)}, {tuple(a[2]) for a in s.asked})

    def test_a_coin_by_its_ticker(self):
        t = lambda n, s: {"address": "0:" + n * 32, "friendly": "EQ", "symbol": s, "name": None, "decimals": 9, "gramLiquidityNano": "1", "poolCount": 1, "check": {"verdict": "ok"}, "symbolRank": 1, "symbolCount": 1}  # noqa: E731
        coins = [t("a1", "JURY"), t("a2", "USD₮"), t("a3", "jury")]

        def f(a, _n):
            return {"tokens": coins, "nextCursor": None} if a[1] == "/v1/tokens" else refuse(404, "not_found") if ME.replace(":", "%3A") in a[1] else t("a4", "X")

        s = Server(f)
        shot = self.shot(s)
        self.assertEqual([coins[0]["address"], coins[1]["address"], "0:" + "a4" * 32], [self.do(shot.find(x)).address for x in ("$Jury", " usdt", COIN)])
        self.assertEqual("Jury", s.asked[0][2]["search"])
        # (GRAM's names are GRAM itself, never a token that calls itself so, and nobody is asked)
        self.assertEqual(([GRAM] * 3, 3), ([self.do(shot.find(x)).address for x in ("GRAM", "ton ", "Toncoin")], len(s.asked)))
        no, none = self.fails(lambda: shot.find("JUR")), self.fails(lambda: shot.find(ME))
        self.assertEqual(("unknown_token", ["JURY", "USD₮", "jury"], "there is no token JUR; close ones: JURY, USD₮, jury"), (no.code, no.details["close"], no.message))
        self.assertEqual((["Токена JUR нет. Похожие: JURY, USD₮, jury."], "unknown_token", "invalid_request"), (explain(no, "ru"), none.code, self.fails(lambda: shot.find("  ")).code))

    def test_grams_names(self):
        s = Server(lambda a, _n: quote(to={"asset": ASK["master"], "symbol": "X", "decimals": 9}, wallet=None, slippageBps=100, amountIn=a[2]["amount"]) if a[1] == "/v1/quote" else {GRAM: "5", COIN: "7"} if "balances" in a[1] else {"tokens": []})
        shot = self.shot(s)
        self.do(shot.quote("Gram", ASK["master"], 1))
        self.fails(lambda: shot.venues(COIN, " ton ", 1))
        b = self.do(shot.balances(ME, ["GRAM", COIN]))
        self.assertEqual((GRAM, GRAM, f"{GRAM},{COIN}", {"GRAM": 5, COIN: 7}, 9), (s.asked[0][2]["from"], s.asked[1][2]["to"], s.asked[2][2]["assets"], b, self.do(shot.decimals("TON"))))

    def test_one_place_after_another(self):
        """nothing left of the allowance: the next request waits for one place, and the one after it for another"""
        left, at = [1], []

        def f(a, _n):
            left[0] -= 1
            at.append(time.monotonic())
            return 200, quote(wallet=None, slippageBps=100, to={"asset": ASK["master"], "symbol": "X", "decimals": 9}, amountIn=a[2]["amount"]), {"RateLimit-Limit": "5", "RateLimit-Remaining": str(max(0, left[0])), "RateLimit-Reset": "1"}

        shot, t0 = self.shot(Server(f)), time.time()
        for _ in range(4):
            self.do(shot.quote(GRAM, ASK["master"], 1))
        self.assertTrue(all(b - a >= 0.19 for a, b in zip(at, at[1:])), at)
        self.assertTrue(shot.limits["quote"].remaining == 0 and shot.limits["quote"].at >= t0)

    def test_what_is_asked_for_is_looked_through_first(self):
        s = Server()
        shot, sign, words = self.shot(s), lambda tx: None, []
        for wallet in ("", "x", COIN[:-1] + "F", "kQBlqsm144Dq6SjbPI4jjZvA1hqTIP3CvHovbIfW_t-SCLlO"):
            for ask in (lambda w=wallet: shot.quote(GRAM, COIN, 1, wallet=w), lambda w=wallet: shot.swap(**{**SWAP, "wallet": w, "sign": sign}), lambda w=wallet: shot.build("q", wallet=w), lambda w=wallet: shot.unlock(COIN, wallet=w, sign=sign), lambda w=wallet: shot.unlock_transaction(w, COIN), lambda w=wallet: shot.balances(w, [GRAM])):
                words.append(self.fails(ask))
        words += [self.fails(lambda: shot.swap(**{**SWAP, "wallet": None, "sign": sign})), self.fails(lambda: shot.build("q"))]
        self.assertEqual({("invalid_request", "wallet")}, {(e.code, e.details.get("field")) for e in words})
        self.assertFalse(any("SCALF" in str(e) or "shown yet" in str(e) for e in words))
        rest = [lambda: shot.swap(**{**SWAP, "sign": None}), lambda: shot.swap(**{**SWAP, "sign": sign, "min_amount_out": "1.5"}), lambda: shot.quote(GRAM, COIN, "0")]
        self.assertEqual(["sign", "min_amount_out", "amount"], [self.fails(f).details["field"] for f in rest])
        with self.assertRaises(TypeError):
            self.do(shot.swap(**{**SWAP, "sign": sign, "min_out": 5}))
        self.assertEqual([], s.asked)

    def test_asking_again(self):
        s = Server(lambda _a, n: refuse(429, "rate_limited", None, {"Retry-After": "0"}) if n == 1 else ConnectionError("reset") if n == 2 else {"tokens": []})
        self.do(self.shot(s).tokens())
        self.assertEqual(3, len(s.asked))
        s = Server(lambda *_: refuse(503, "unavailable", {"reason": "later"}, {"Retry-After": "1"}))
        e = self.fails(lambda: self.shot(s, retries=1).tokens())
        self.assertEqual(("unavailable", "later", 503, 1, "r_1", True, False, 2), (e.code, e.reason, e.status, e.retry_after, e.request_id, e.retryable, e.requote, len(s.asked)))
        # (the service's own last check did not pass: another quote helps, the same request does not)
        s = Server(lambda *_: refuse(503, "unavailable", {"reason": "build-check"}))
        e = self.fails(lambda: self.shot(s).build("q", wallet=ME))
        self.assertEqual((False, True, 1), (e.retryable, e.requote, len(s.asked)))
        s = Server(lambda *_: refuse(409, "quote_moved", {"amountOut": "5"}))
        e = self.fails(lambda: self.shot(s).build("q", wallet=ME))
        self.assertEqual(("quote_moved", True, False, 1, "5"), (e.code, e.requote, e.retryable, len(s.asked), e.details["amountOut"]))
        codes = [self.fails(lambda a=a: self.shot(Server(lambda *_: a), retries=0).tokens()).code for a in ((502, "<html>", {}), (200, "null", {}), (200, "[]", {}), TimeoutError("x"), (200, {"nothing": 1}, {}))]
        self.assertEqual(["unavailable", "bad_response", "bad_response", "network_error", "bad_response"], codes)

    def test_an_answer_has_to_fit_its_question(self):
        other = "0:" + "77" * 32
        lies = [dict(to={"asset": other}), dict(side="sell"), {"from": {"asset": other}}, dict(wallet=other), dict(wallet=None), dict(slippageBps=301), dict(amountIn=str(int(ASK["amountIn"]) + 1)), dict(amountIn="900")]
        ask = lambda s: self.shot(s).quote(GRAM, SWAP["to"], SWAP["amount"], wallet=ASK["wallet"], slippage_bps=ASK["slippageBps"])  # noqa: E731
        said = [self.fails(lambda x=x: ask(Server(quote=[quote(**x)]))) for x in lies]
        self.assertEqual(["bad_response"] * len(lies), [e.code for e in said])
        self.assertEqual(["another coin"] * 3 + ["another wallet"] * 2 + ["another slippage", "more than the amount asked", "another amount"], [e.message.split(": ")[1] for e in said])
        self.assertEqual(900, self.do(ask(Server(quote=[quote(amountIn="900", warnings=["amount_clamped"])]))).amount_in)
        for o in (dict(to=other), dict(amount=int(ASK["amountIn"]) // 100), dict(slippage_bps=1), dict(wallet=ME)):
            r, signed = self.swap(Server(), **o)
            self.assertEqual(("bad_response", []), (getattr(r, "code", r), signed), o)
        for o in (dict(wallet={"address": ME, "friendly": "UQ"}), dict(side="sell"), dict(amountIn="1"), dict(minAmountOut="1")):
            r, signed = self.swap(Server(build=[build(**o)]))
            self.assertEqual(("bad_response", []), (getattr(r, "code", r), signed), o)


class TestSwap(Both):
    def test_the_whole_way(self):
        seen, s = [], Server(track=[track("pending"), track("success")])
        r, signed = self.swap(s, on_status=lambda t: seen.append(t.status))
        self.assertEqual((True, "success", "aa", 7, 1, "quote,build,track,track", ["pending", "success"]), (r.ok, r.status, r.tx_hash, r.received[0].amount, len(signed), s.paths, seen))
        self.assertEqual("te6signed", s.asked[2][3]["externalBoc"])

    @unittest.skipUnless(ONE, "sdk/vectors is not here")
    def test_proven_before_it_is_signed(self):
        with mock.patch("pepegun_oneshot.verify.time.time", lambda: ASK["now"]):
            r, signed = self.swap(Server(), verify=Reads(ONE))
            self.assertTrue(getattr(r, "ok", False), r)
            self.assertEqual(REQUEST["messages"], signed[0]["messages"])
            for t in ONE["altered"][:40]:
                r, signed = self.swap(Server(build=[build(transaction=t["request"])]), verify=Reads(ONE))
                self.assertEqual(("unverified", []), (getattr(r, "code", r), signed), t["name"])

            class Deaf:
                account = wallet_of = held = lambda self, *a: (_ for _ in ()).throw(Unread("nobody"))

            r, signed = self.swap(Server(), verify=Deaf())
            self.assertEqual(("unverified", True, []), (r.code, r.details["unread"], signed))

    @unittest.skipUnless(ONE and ONE.get("also"), "sdk/vectors is not here")
    def test_what_a_renewed_quote_says_of_the_price(self):
        # (it promises no less, but moves the price a per cent further: shown again, for the check lets the parts of a split stand as far apart as the quote says; with nobody to ask it goes on)
        also, asked = ONE["also"][0], []
        n, yes, first = also["impactBps"], lambda q, _b: asked.append(q.quote_id) or True, lambda q, _b: asked.append(q.quote_id) or q.quote_id == "q1"
        with mock.patch("pepegun_oneshot.verify.time.time", lambda: ASK["now"]):
            for seen, named, confirm, story in ((100, 9000, yes, ("", 1, ["q1", "q2"])), (100, 9000, first, ("declined", 0, ["q1", "q2"])), (n - 100, n, yes, ("", 1, ["q1"])), (100, n, None, ("", 1, [])), (n - 100, n - 1, yes, ("unverified", 0, ["q1"]))):
                asked.clear()
                s = Server(quote=[quote(priceImpactBps=seen), quote(quoteId="q2", priceImpactBps=named)], build=[refuse(409, "quote_moved"), build(transaction=also["request"])])
                r, signed = self.swap(s, verify=Reads(ONE), confirm=confirm)
                self.assertEqual(story, (getattr(r, "code", ""), len(signed), asked), r)

    def test_confirm_and_risks(self):
        for f in (lambda q, b: False, lambda q, b: None, lambda q, b: "yes"):
            r, signed = self.swap(Server(), confirm=f)
            self.assertEqual(("declined", []), (r.code, signed))
        self.assertEqual("not_buildable", self.swap(Server(quote=[quote(quoteId=None)]))[0].code)
        trap = lambda: Server(quote=[quote(mustAccept=["honeypot"])])  # noqa: E731
        s = trap()
        r, _ = self.swap(s)
        self.assertEqual(("risk_not_accepted", ["honeypot"], "quote"), (r.code, r.details["must_accept"], s.paths))
        s = trap()
        self.assertTrue(self.swap(s, accept=["honeypot"])[0].ok)
        self.assertEqual(["honeypot"], s.asked[1][3]["accept"])
        self.assertTrue(self.swap(trap(), confirm=lambda q, b: q.must_accept)[0].ok)
        self.assertEqual("risk_not_accepted", self.swap(trap(), confirm=lambda q, b: True)[0].code)

    def test_a_price_that_moves(self):
        less, same, moved = quote(quoteId="q2", minAmountOut=str(int(ASK["minOut"]) - 1)), quote(quoteId="q3"), refuse(409, "quote_moved")
        s = Server(quote=[quote(), same], build=[refuse(410, "quote_expired"), build()])
        self.assertTrue(self.swap(s)[0].ok)
        self.assertEqual(("quote,build,quote,build,track", "q3"), (s.paths, s.asked[3][3]["quoteId"]))
        r, signed = self.swap(Server(quote=[quote(), less], build=[moved, build()]))
        self.assertEqual(("price_moved", "q2", []), (r.code, r.details["quote"].quote_id, signed))
        # (whoever is asked again is told of the quote he saw last: the second screen must not look like the first)
        asked, said = [], []
        first, second, third = quote(amountOut="200000000000", minAmountOut="194000000000"), quote(quoteId="q2", amountOut="160000000000", minAmountOut="155200000000"), quote(quoteId="q3", amountOut="150000000000", minAmountOut="145500000000")
        r, _ = self.swap(Server(quote=[first, second, third], build=[moved, moved, build(minAmountOut="145500000000")]), confirm=lambda q, b: asked.append((b and b.quote_id, q.quote_id)) or said.append(explain(q, "en", b)) or True)
        self.assertEqual((True, [(None, "q1"), ("q1", "q2"), ("q2", "q3")]), (getattr(r, "ok", r), asked))
        self.assertEqual([[], "The price has changed: 160 X instead of 200 X.", "The price has changed: 150 X instead of 160 X."], [said[0]] + [x[0].replace("\u00a0", " ") for x in said[1:]])
        self.assertEqual("price_moved", self.swap(Server(), min_amount_out=int(ASK["minOut"]) + 1)[0].code)
        s = Server(build=[moved])
        self.assertEqual(("quote_moved", "quote,build,quote,build,quote,build,quote,build"), (self.swap(s)[0].code, s.paths))

    def test_a_swap_that_moves_the_price_far(self):
        far = lambda bps, **o: Server(quote=[quote(priceImpactBps=bps, **o)])  # noqa: E731
        s = far(1501)
        r, signed = self.swap(s)
        self.assertEqual(("high_impact", "q1", "quote", []), (r.code, r.details["quote"].quote_id, s.paths, signed))
        self.assertIn("15.01 %, more than 15 %", str(r))
        self.assertTrue(self.swap(far(1500))[0].ok)
        self.assertTrue(self.swap(far(4000), max_impact_bps=4000)[0].ok)
        self.assertEqual("high_impact", self.swap(far(301), max_impact_bps=300, confirm=lambda q, b: True)[0].code)
        self.assertTrue(self.swap(far(6000), confirm=lambda q, b: True)[0].ok)
        # (a renewed quote is looked at as well)
        r, _ = self.swap(Server(quote=[quote(), quote(quoteId="q3", priceImpactBps=5000)], build=[refuse(409, "quote_moved"), build()]))
        self.assertEqual(("high_impact", "q3"), (r.code, r.details["quote"].quote_id))
        for odd in (-1, float("nan")):
            s = Server()
            self.assertEqual(("invalid_request", []), (self.swap(s, max_impact_bps=odd)[0].code, s.asked))

    def test_the_wallets_answers(self):
        class UserRejectsError(Exception):
            pass

        def no(tx):
            raise UserRejectsError("Reject request")

        s = Server()
        self.assertEqual(("rejected", "quote,build"), (self.swap(s, sign=no)[0].code, s.paths))
        lost, heard = ConnectionError("bridge closed"), []

        def drop(tx):
            raise lost

        r, _ = self.swap(Server(), sign=drop, on_sign_error=heard.append)
        self.assertEqual((True, lost, [lost]), (r.ok, r.sign_error, heard))
        r, _ = self.swap(Server(track=[track("expired")]), sign=drop)
        self.assertEqual(("expired", lost, "The wallet did not confirm the swap, and nothing was sent."), (getattr(r, "status", r), r.sign_error, explain(r)[0]))

        def tired(tx):
            raise TimeoutError("nobody pressed anything")

        def unsent(tx):
            raise OneShotError("send_failed", "no server took it", details={"boc": "te6mine"})

        s = Server(track=[track("expired")])
        self.assertEqual(("expired", "TimeoutError"), (lambda x: (x.status, type(x.sign_error).__name__))(self.swap(Server(track=[track("expired")]), sign=tired)[0]))
        r, _ = self.swap(s, sign=unsent)
        self.assertEqual(("expired", "send_failed", "te6mine"), (r.status, r.sign_error.code, s.asked[2][3]["externalBoc"]))
        self.assertIn("The network did not take the message", explain(r)[0])
        self.assertIsNone(self.swap(Server())[0].sign_error)
        kinds = []
        for x in ("te6abc", "ab" * 32, {"boc": "x"}, {"hash": "y"}, None, b"\x01"):
            s = Server()
            self.swap(s, sign=lambda tx, x=x: x)
            kinds.append({k: v for k, v in s.asked[2][3].items() if k != "trackId"})
        self.assertEqual([{"externalBoc": "te6abc"}, {"messageHash": "ab" * 32}, {"externalBoc": "x"}, {"messageHash": "y"}, {}, {"externalBoc": "AQ=="}], kinds)
        r, _ = self.swap(Server(track=[track("refunded", returned=[{"asset": GRAM, "symbol": "GRAM", "decimals": 9, "amount": "9", "exact": False}])]))
        self.assertEqual((False, "refunded", 9), (r.ok, r.status, r.returned[0].amount))

    def test_after_the_signature_every_error_names_the_swap(self):
        def broken(t):
            raise ValueError("my bug")

        key = self.swap(Server(track=[refuse(403, "forbidden", {"reason": "scope"})]))[0]
        mine = self.swap(Server(track=[track("pending")]), on_status=broken)[0]

        def lost(tx):
            raise ConnectionError("bridge closed")

        other = self.swap(Server(), sign=lost, on_sign_error=broken)[0]
        self.assertEqual([("forbidden", "t1"), ("aborted", "t1"), ("aborted", "t1")], [(e.code, e.track_id) for e in (key, mine, other)])
        self.assertIn("on_status: ValueError: my bug", str(mine))
        self.assertIn("on_sign_error: ValueError: my bug", str(other))
        self.assertTrue(all("Look in the wallet" in explain(e)[0] for e in (key, mine)))

        def no(tx):
            raise OneShotError("rejected", "no")

        s = Server()
        e = self.swap(s, sign=no)[0]
        self.assertEqual(("rejected", None, "quote,build", ["Отменено в кошельке. Ничего не отправлено."]), (e.code, e.track_id, s.paths, explain(e, "ru")))

    def test_what_the_wallet_has_more_of(self):
        gram, fees = {"asset": GRAM, "symbol": "GRAM", "decimals": 9, "amount": "20000000000", "exact": True}, {"platformFeeNano": "20000000", "partnerFeeNano": "100000000", "how": "separate-message"}
        coin, native = {"asset": ASK["master"], "symbol": "X", "decimals": 9}, {"asset": GRAM, "symbol": "GRAM", "decimals": 9}
        sale = self.swap(Server(quote=[quote(side="sell", to=native, fees=fees, **{"from": coin})], build=[build(side="sell")], track=[track("success", received=[gram])]), from_=ASK["master"], to=GRAM)[0]
        buy = self.swap(Server(quote=[quote(fees=fees)]))[0]
        self.assertEqual((19_880_000_000, 20_000_000_000, 7, "Готово: 19.88 GRAM. Комиссии уже вычтены, расходы сети нет."), (sale.net[0].amount, sale.received[0].amount, buy.net[0].amount, explain(sale, "ru")[0].replace("\u00a0", " ")))
        self.assertEqual("Done: 20 GRAM. Neither the fees nor the network's cost is taken off.", explain(sale.track)[0].replace("\u00a0", " "))

    def test_the_services_last_check_did_not_pass(self):
        s = Server(build=[refuse(503, "unavailable", {"reason": "build-check"}), build()])
        self.assertEqual((True, "quote,build,quote,build,track"), (getattr(self.swap(s)[0], "ok", None), s.paths))

    def test_before_the_signature(self):
        kept, s = [], Server()

        def full(q, b):
            raise OSError("the disk is full")

        self.assertTrue(self.swap(Server(), before_sign=lambda q, b: kept.append((q.quote_id, b.track_id)))[0].ok)
        r, signed = self.swap(s, before_sign=full)
        self.assertEqual(([("q1", "t1")], "the disk is full", [], "quote,build"), (kept, str(r), signed, s.paths))

    def test_blums_coins_are_opened_first(self):
        import pepegun_oneshot.verify as v

        c = V["unlocks"][0]
        soon = {**c["request"], "validUntil": NOW + 100}
        for sale in ("t1", None):
            s = Server(unlock=[{"locked": True, "transaction": soon, "trackId": "u1"} if sale else {"locked": False, "transaction": None, "trackId": None}], track=[track("pending"), track("success", received=[])])
            signed, shot = [], self.shot(s)
            r = self.do(shot.unlock(c["ask"]["master"], wallet=c["ask"]["wallet"], sign=lambda tx, k=signed: k.append(tx) or "te6signed", verify=False, every=0.001))
            self.assertEqual(("success", 1, "unlock,track,track") if sale else (None, 0, "unlock"), (r and r.status, len(signed), s.paths))
        self.assertEqual({"wallet": c["ask"]["wallet"], "token": c["ask"]["master"]}, s.asked[0][3])
        with mock.patch.object(v.time, "time", lambda: c["ask"]["now"]):
            for reads, code in ((Reads(c), None), (Reads(c, wallets=c["altered"][-1]["wallets"]), "unverified")):
                s, signed = Server(unlock=[{"locked": True, "transaction": c["request"], "trackId": "u1"}]), []
                f = lambda s=s, reads=reads, k=signed: self.shot(s).unlock(c["ask"]["master"], wallet=c["ask"]["wallet"], sign=lambda tx: k.append(tx), verify=reads, every=0.001)  # noqa: E731
                self.assertEqual(code, self.fails(f).code if code else self.do(f()) and None)
                self.assertEqual(0 if code else 1, len(signed))

    def test_about_ones_own_key(self):
        a = {"limit": 5, "windowSeconds": 2.5}
        m = self.do(self.shot(Server(lambda *_: {"kind": "free", "scopes": ["catalog", "quote"], "limits": {**dict.fromkeys(("quote", "venues", "build", "track", "balances", "catalog", "newCoin"), a), "atOnce": 1}, "fee": {"platformBps": 10, "platformMinNano": "10000000", "partnerBps": 0, "partnerFeeTo": None}, "used": {"today": 3}})).me())
        self.assertEqual(("free", ["catalog", "quote"], 5, 2.5, 10_000_000, 3), (m.kind, m.scopes, m.limits.quote.limit, m.limits.new_coin.window_seconds, m.fee.platform_min_nano, m.used.today))

    def test_whose_no_is_a_no(self):
        def err(name, text, code=None):
            e = type(name, (Exception,), {})(text)
            if code:
                e.code = code
            return e

        no = [err("UserRejectsError", "x"), err("Error", "Reject request"), err("WalletError", "Wallet declined the request"), err("Error", "Canceled by the user"), err("X", "", 300)]
        unsure = [asyncio.TimeoutError(), ConnectionError("rejected by peer"), err("ClientError", "Request canceled"), err("Error", "inbound external message rejected by transaction: exitcode=33"), err("ReadTimeout", "user rejects? no: time out"), OSError("x"), err("Error", "bridge closed")]
        self.assertEqual(([True] * len(no), [False] * len(unsure)), ([is_rejection(e) for e in no], [is_rejection(e) for e in unsure]))
        r, _ = self.swap(Server(quote=[quote(), quote(quoteId=None)], build=[refuse(409, "quote_moved")]))
        self.assertEqual("not_buildable", r.code)

    def test_waiting(self):
        s = Server(lambda a, n: refuse(500, "internal") if n == 1 else refuse(400, "invalid_request", {"field": "externalBoc"}) if "externalBoc" in a[3] else track("pending" if n < 5 else "success"))
        self.assertEqual("success", self.do(self.shot(s).wait("t9", boc="te6", every=0.001)).status)
        self.assertEqual("boc bare boc bare bare", " ".join("boc" if "externalBoc" in a[3] else "bare" for a in s.asked))
        self.assertEqual("invalid_request", self.fails(lambda: self.shot(Server(track=[refuse(400, "invalid_request")])).wait("x", every=0.001)).code)
        self.assertEqual("unauthorized", self.fails(lambda: self.shot(Server(track=[refuse(401, "unauthorized")])).wait("x", every=0.001)).code)
        t = [time.time()]

        def f(_a, n):
            t[0] += 3_600 if n > 2 else 0
            return refuse(500, "internal")

        with mock.patch("pepegun_oneshot._core.time.time", lambda: t[0]):
            e = self.fails(lambda: self.shot(Server(f)).wait("t8", every=0.001))
        self.assertEqual(("track_lost", "t8"), (e.code, e.details["track_id"]))


class TestClientAsync(TestClient):
    asynchronous = True


class TestSwapAsync(TestSwap):
    asynchronous = True

    def test_the_users_functions_may_be_coroutines(self):
        async def sign(tx):
            await asyncio.sleep(0)
            return "te6"

        async def confirm(q, before):
            return True

        self.assertTrue(self.swap(Server(), sign=sign, confirm=confirm)[0].ok)

    def test_a_wallet_that_says_nothing(self):
        def story(tracks, sign=None):
            seen, s = [], Server(track=tracks)

            async def never(tx):
                await asyncio.sleep(3600)

            r, _ = self.swap(s, sign=sign or never, on_status=lambda t: seen.append(t.status + ("+" if t.tx_hash else "")))
            return r, seen, s

        with mock.patch.object(Core, "SILENT_S", 0.015), mock.patch.object(Core, "BESIDE_S", 0.004):
            # (found on the chain → the end; its time over → «expired»; nobody is told «pending» while the person may still be reading)
            r, seen, s = story([track("pending"), track("pending"), track("pending", txHash="bb"), track("success")])
            self.assertEqual((True, ["pending+", "success+"]), (getattr(r, "ok", r), seen))
            self.assertTrue(all("externalBoc" not in a[3] for a in s.asked[2:]))
            r, seen, _ = story([track("pending"), track("expired")])
            self.assertEqual(("expired", ["expired+"]), (getattr(r, "status", r), seen))
            r, _, _ = story([refuse(503, "unavailable"), track("success")])
            self.assertTrue(getattr(r, "ok", False), r)

            # (the wallet answers once the chain has been asked twice beside it, and the chain knows of the swap only from that answer on: whichever of the two is quicker on the day, the story is the same)
            for answer in ({"boc": "te6late"}, OneShotError("rejected", "no")):
                beside, twice = [], []

                def chain(a, _n, beside=beside, twice=twice):
                    kind = a[1].rsplit("/", 1)[1]
                    if kind != "track":
                        return quote() if kind == "quote" else build()
                    if a[3].get("externalBoc") == "te6late":
                        return track("success")
                    beside.append(1)
                    if len(beside) == 2:
                        twice[0].set()
                    return track("pending")

                async def late(tx, answer=answer, twice=twice):
                    twice.append(asyncio.Event())
                    await twice[0].wait()
                    if isinstance(answer, Exception):
                        raise answer
                    return answer

                s = Server(chain)
                r, _ = self.swap(s, sign=late)
                self.assertGreaterEqual(len(beside), 2)
                if isinstance(answer, Exception):
                    self.assertEqual(("rejected", None), (r.code, r.track_id))
                else:
                    self.assertTrue(getattr(r, "ok", False), r)
                    self.assertEqual("te6late", s.asked[-1][3].get("externalBoc"))

            async def go():
                n = []

                async def send(q):
                    n.append(q.url)
                    return Server(track=[track("pending")])(q)

                async def never(tx):
                    try:
                        await asyncio.sleep(3600)
                    finally:
                        n.append("told")

                t = asyncio.ensure_future(AsyncOneShot(transport=send).swap(**SWAP, verify=False, sign=never))
                await asyncio.sleep(0.05)
                t.cancel()
                with self.assertRaises(asyncio.CancelledError):
                    await t
                await asyncio.sleep(0)
                k = len(n)
                self.assertEqual("told", n[-1])
                await asyncio.sleep(0.03)
                self.assertEqual(k, len(n))  # (nothing goes on behind it)

            asyncio.run(go())

    def test_cancelled(self):
        async def go():
            async def send(q):
                return Server(track=[track("pending")])(q)

            t = asyncio.ensure_future(AsyncOneShot(transport=send).swap(**SWAP, verify=False, sign=lambda tx: None, every=0.01))
            await asyncio.sleep(0.05)
            t.cancel()
            with self.assertRaises(asyncio.CancelledError):
                await t

        asyncio.run(go())


class TestPlainRefusesCoroutines(Both):
    def test_an_async_function_in_the_plain_client(self):
        async def sign(tx):
            return None

        r, _ = self.swap(Server(track=[track("expired")]), sign=sign)
        self.assertIsInstance(r, TypeError)


class Generated(unittest.TestCase):
    def test_client_py_is_what_its_maker_makes(self):
        self.assertEqual(0, subprocess.run([sys.executable, str(ROOT / "scripts/make_client.py"), "--check"], check=False).returncode)


if __name__ == "__main__":
    unittest.main()
