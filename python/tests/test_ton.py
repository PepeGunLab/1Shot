"""A wallet with its own key against what @ton/ton makes of the same words (sdk/vectors/wallets.json): addresses, signed messages, to the last bit."""

import asyncio
import base64
import hashlib
import json
import sys
import time
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "src"))
sys.path.insert(0, str(ROOT / "tests"))

from pepegun_oneshot import OneShotError  # noqa: E402
from pepegun_oneshot._flow import Answer  # noqa: E402
from pepegun_oneshot.ton import KeyWallet, key_of, to_boc  # noqa: E402
from pepegun_oneshot.verify.cell import any_bag, bytes_of, parse_boc, raw_address  # noqa: E402

AT = ROOT.parent / "vectors" / "wallets.json"
W = json.loads(AT.read_text()) if AT.exists() else {}


# RFC 8032 in a few lines: slow and not for real keys, good for a comparison without anything installed
P, L = 2**255 - 19, 2**252 + 27742317777372353535851937790883648493
D = -121665 * pow(121666, P - 2, P) % P


def _add(a, b):
    x = (a[1] - a[0]) * (b[1] - b[0]) % P, (a[1] + a[0]) * (b[1] + b[0]) % P, 2 * a[3] * b[3] * D % P, 2 * a[2] * b[2] % P
    e, f, g, h = x[1] - x[0], x[3] - x[2], x[3] + x[2], x[1] + x[0]
    return e * f % P, g * h % P, f * g % P, e * h % P


def _mul(s, p):
    q = (0, 1, 1, 0)
    while s:
        if s & 1:
            q = _add(q, p)
        p, s = _add(p, p), s >> 1
    return q


_Y = 4 * pow(5, P - 2, P) % P
_X = 15112221349535400772501151409588531511454012693041857206046113283949847762202
B = (_X, _Y, 1, _X * _Y % P)


def _pack(p):
    z = pow(p[2], P - 2, P)
    x, y = p[0] * z % P, p[1] * z % P
    return (y | ((x & 1) << 255)).to_bytes(32, "little")


def signer(seed):
    h = hashlib.sha512(seed).digest()
    a = (int.from_bytes(h[:32], "little") & ((1 << 254) - 8)) | (1 << 254)
    public = _pack(_mul(a, B))

    def sign(m):
        r = int.from_bytes(hashlib.sha512(h[32:] + m).digest(), "little") % L
        big = _pack(_mul(r, B))
        k = int.from_bytes(hashlib.sha512(big + public + m).digest(), "little") % L
        return big + ((r + k * a) % L).to_bytes(32, "little")

    return public, sign


@unittest.skipUnless(W, "sdk/vectors is not here")
class TheKey(unittest.TestCase):
    def setUp(self):
        self.signer = signer(bytes.fromhex(W["seed"]))

    def test_words(self):
        self.assertEqual(W["seed"], key_of(W["words"]).hex())
        self.assertEqual(W["publicKey"], self.signer[0].hex())
        words = W["words"].split()
        self.assertEqual(W["seed"], key_of("  " + "  ".join(words).upper() + "\n").hex())  # (whatever stands between them)
        self.assertEqual([W["seed"]] * len(W["taken"]), [key_of(x).hex() for x in W["taken"]])
        for x in W["refused"]:  # (the very words of all three libraries: a word that is none is named by its number, never by itself. Four of these open another wallet for who does not look the words up)
            for given in (x["words"], x["words"].split(" "), tuple(x["words"].split(" "))):
                with self.assertRaises(OneShotError) as c:
                    KeyWallet(given)
                e = c.exception
                self.assertEqual(("invalid_request", x["why"], {"field": "words"}), (e.code, e.message, e.details), x["name"])
        self.assertGreaterEqual(len(W["refused"]), 19)
        for bad in (5, [None, 5], b"miss demise", {}):
            with self.assertRaises(OneShotError) as c:
                key_of(bad)
            self.assertEqual("words", c.exception.details["field"])

    def test_the_list(self):
        from pepegun_oneshot.ton import _listed

        text = (ROOT / "src" / "pepegun_oneshot" / "ton_words.txt").read_bytes()
        self.assertEqual("2f5eed53a4727b4bf8880d8f3f199efc90e58503646d9ff8eff3a2ed3b24dbda", hashlib.sha256(text).hexdigest())  # (BIP-39's english.txt, and the list of @ton/crypto)
        self.assertEqual((2048, True), (len(_listed()), set(W["words"].split()) <= _listed()))

    def test_a_seed_of_another_length(self):
        for bad in (b"", b"x" * 31, b"x" * 64, "x" * 32):
            with self.assertRaises(OneShotError) as c:
                KeyWallet(seed=bad)
            self.assertEqual("seed", c.exception.details["field"])

    def test_threads_and_asyncio_in_one_line(self):
        """one after another, whoever signs; and the loop goes on while a thread has its turn"""
        t, seqno, inside, most, order, ticks = {**W["signed"][0]["transaction"], "from": KeyWallet(signer=self.signer).address, "validUntil": 4_000_000_000}, [0], [0], [0], [], [0]

        def server(q):
            m = json.loads(q.body)["method"]
            if m == "sendBoc":
                order.append(seqno[0])
                seqno[0] += 1
                inside[0] -= 1
                return Answer(200, {}, '{"ok": true, "result": {}}')
            if m == "getAddressInformation":
                return Answer(200, {}, '{"ok": true, "result": {"state": "active"}}')
            return Answer(200, {}, json.dumps({"ok": True, "result": {"exit_code": 0, "stack": [["num", hex(seqno[0])]]}}))

        def slow(q):
            if json.loads(q.body)["method"] == "getAddressInformation" and inside[0] == 0:
                inside[0] += 1
                most[0] = max(most[0], inside[0])
            time.sleep(0.01)
            return server(q)

        async def aslow(q):
            return await asyncio.get_running_loop().run_in_executor(None, slow, q)

        w = KeyWallet(signer=self.signer, endpoint="https://x.test/jsonRPC", transport=slow, async_transport=aslow)
        bodies, make = [], w.external
        w.external = lambda tx, n: bodies.append(n) or make(tx, n)

        async def all_of_them():
            async def tick():
                while True:
                    ticks[0] += 1
                    await asyncio.sleep(0.001)

            ticking = asyncio.ensure_future(tick())
            gone = asyncio.ensure_future(w.asign(t))
            threads = [asyncio.get_running_loop().run_in_executor(None, w.sign, t) for _ in range(3)]
            mine = [asyncio.ensure_future(w.asign(t)) for _ in range(3)]
            await asyncio.sleep(0)
            mine.pop().cancel()  # (one that waits is stopped: nobody behind it stands still)
            await asyncio.gather(gone, *threads, *mine)
            ticking.cancel()

        for _ in range(2):  # (a second loop with the same wallet)
            seqno[0], w._last = 0, None
            bodies.clear()
            asyncio.run(asyncio.wait_for(all_of_them(), 30))
            self.assertEqual(list(range(6)), bodies)
        self.assertEqual((1, []), (most[0], w._turn._line))
        self.assertGreater(ticks[0], 50)

    def test_a_transaction_that_is_none(self):
        t = {**W["signed"][0]["transaction"], "validUntil": 4_000_000_000}
        w = self.wallet(lambda q: Answer(200, {}, '{"ok": true, "result": {"state": "uninitialized"}}'))
        for bad in ({}, None, {**t, "messages": []}, {**t, "messages": None}, {**t, "validUntil": "5"}, {**t, "messages": [{"address": "x", "amount": "1"}]}, {**t, "messages": [{**t["messages"][0], "amount": "-1"}]}, {**t, "messages": [{**t["messages"][0], "payload": "no bag"}]}, {**t, "messages": [{**t["messages"][0], "amount": "9" * 40}]}):
            with self.assertRaises(OneShotError) as c:
                w.sign(bad)
            self.assertEqual("invalid_request", c.exception.code, bad)

    def test_addresses_and_signed_messages(self):
        for x in W["signed"]:
            w = KeyWallet(signer=self.signer, version=x["version"])
            self.assertEqual(x["address"], w.raw_address)
            self.assertEqual((48, "UQ", x["address"]), (len(w.address), w.address[:2], raw_address(w.address)))
            self.assertIn(w.address, repr(w))
            got = w.external(x["transaction"], x["seqno"])
            self.assertEqual(parse_boc(x["body"]).hash.hex(), w.body(x["transaction"], x["seqno"]).hash.hex(), f"{x['version']} {x['seqno']}")
            self.assertEqual(parse_boc(x["external"]).hash.hex(), got.hash.hex(), f"{x['version']} {x['seqno']}")
            self.assertEqual(got.hash, parse_boc(base64.b64encode(to_boc(got)).decode()).hash)

    def test_too_many_messages(self):
        w, t = KeyWallet(signer=self.signer, version="v4r2"), W["signed"][0]["transaction"]
        with self.assertRaises(OneShotError) as c:
            w.body({**t, "messages": t["messages"] * 2}, 1)
        self.assertEqual("wallet_message_limit", c.exception.code)

    def test_sent_one_after_another(self):
        for asynchronous in (False, True):
            state, asked = {"seqno": 0, "active": False, "polls": 0}, []

            def server(q, state=state, asked=asked):
                m = json.loads(q.body)
                asked.append(m["method"])
                if m["method"] == "sendBoc":
                    asked[-1] = any_bag(bytes_of(m["params"]["boc"])).hash
                    state["polls"] = 0
                    return Answer(200, {}, '{"ok": true, "result": {"@type": "ok"}}')
                state["polls"] += 1
                if state["polls"] > 3:
                    state.update(active=True, seqno=state["seqno"] + 1, polls=-99)
                r = {"state": "active" if state["active"] else "uninitialized"} if m["method"] == "getAddressInformation" else {"exit_code": 0, "stack": [["num", hex(state["seqno"])]]}
                return Answer(200, {}, json.dumps({"ok": True, "result": r}))

            async def aserver(q, server=server):
                return server(q)

            t = {**W["signed"][0]["transaction"], "from": KeyWallet(signer=self.signer).address, "validUntil": 4_000_000_000}
            w = KeyWallet(signer=self.signer, endpoint="https://x.test/jsonRPC", transport=server, async_transport=aserver)
            w._plain.sleep = lambda s: None
            w._async.sleep = lambda s: asyncio.sleep(0)
            if asynchronous:

                async def two(w=w, t=t):
                    await asyncio.gather(w.asign(t), w.asign(t))

                asyncio.run(two())
            else:
                w.sign(t)
                w.sign(t)
            sent = [x for x in asked if isinstance(x, bytes)]
            self.assertEqual([w.external(t, 0).hash, w.external(t, 1).hash], sent)

    def wallet(self, server, **o):
        w = KeyWallet(signer=self.signer, endpoint="https://x.test/jsonRPC", transport=server, async_transport=lambda q: asyncio.sleep(0, server(q)), **o)
        w._plain.sleep, w._async.sleep = lambda s: None, lambda s: asyncio.sleep(0)
        return w

    def test_what_is_sure_and_what_is_not(self):
        t, sent = {**W["signed"][0]["transaction"], "from": KeyWallet(signer=self.signer).address, "validUntil": 4_000_000_000}, []

        def server(dead=0, refuses=0):
            left = {"getAddressInformation": dead, "sendBoc": refuses}

            def f(q):
                m = json.loads(q.body)
                if m["method"] == "sendBoc":
                    sent.append(m["params"]["boc"])
                if left.get(m["method"], 0) > 0:
                    left[m["method"]] -= 1
                    return Answer(500, {}, '{"ok": false, "error": "LITE_SERVER_UNKNOWN: inbound external message rejected by transaction: exitcode=33", "code": 500}')
                return Answer(200, {}, json.dumps({"ok": True, "result": {"state": "active"} if m["method"] == "getAddressInformation" else {"exit_code": 0, "stack": [["num", "0x5"]]}}))

            return f

        self.wallet(server(dead=2, refuses=2)).sign(t)  # (asked again; the same bytes again)
        self.assertEqual((3, 1), (len(sent), len(set(sent))))
        with self.assertRaises(OneShotError) as c:
            self.wallet(server(dead=3)).sign(t)
        self.assertEqual(("network_error", 3), (c.exception.code, len(sent)))
        with self.assertRaises(OneShotError) as c:
            self.wallet(server(refuses=3)).sign(t)
        self.assertEqual(("send_failed", sent[-1]), (c.exception.code, c.exception.details["boc"]))
        self.assertIn("exitcode=33", str(c.exception))
        n = len(sent)
        for bad, code in (({"from": "0:" + "77" * 32}, "invalid_request"), ({"validUntil": 1}, "quote_expired"), ({"messages": t["messages"] * 100}, "wallet_message_limit")):
            with self.assertRaises(OneShotError) as c:
                self.wallet(server()).sign({**t, **bad})
            self.assertEqual((code, n), (c.exception.code, len(sent)))

    def test_a_wallet_goes_into_swap_by_itself(self):
        import test_client as T

        for asynchronous in (False, True):
            for left, end, code in ((0, "success", None), (9, "success", None), (9, "expired", "send_failed")):
                heard, tries = [], [left]

                def net(q, tries=tries):
                    m = json.loads(q.body)["method"]
                    if m == "sendBoc" and tries[0] > 0:
                        tries[0] -= 1
                        return Answer(500, {}, '{"error": "rejected by transaction: exitcode=33"}')
                    return Answer(200, {}, json.dumps({"ok": True, "result": {"state": "uninitialized"}}))

                own, server = self.wallet(net), T.Server(quote=[T.quote(wallet=KeyWallet(signer=self.signer).address)], build=[T.build(wallet={"address": KeyWallet(signer=self.signer).address, "friendly": "UQ"}, transaction={**W["signed"][0]["transaction"], "from": KeyWallet(signer=self.signer).address, "validUntil": T.NOW + 90})], track=[T.track(end)])
                case = T.TestSwapAsync() if asynchronous else T.TestSwap()
                r, _ = case.swap(server, wallet=own, sign=None, on_sign_error=heard.append, max_messages=None)
                self.assertEqual((end, code), (getattr(r, "status", r), getattr(r.sign_error, "code", None) if end == "expired" else None))
                self.assertEqual(("255", bool(left), bool(left)), (server.asked[0][2]["maxMessages"], bool(heard), r.sign_error is not None))
                self.assertIn("externalBoc", server.asked[2][3])  # (what was signed helps to find it, whether a server said that it took it or not)

    def test_nobody_signs(self):
        import test_client as T

        r, _ = T.TestSwap().swap(T.Server(), sign=None)
        self.assertEqual("invalid_request", r.code)

    def test_the_key_is_in_no_text(self):
        self.assertNotIn(W["seed"][:16], repr(vars(KeyWallet(signer=self.signer))) + repr(KeyWallet(signer=self.signer)))


if __name__ == "__main__":
    unittest.main()
