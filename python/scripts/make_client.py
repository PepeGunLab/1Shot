"""src/pepegun_oneshot/client.py: ``OneShot`` and ``AsyncOneShot``, method for method the same, made from one template so that they cannot drift apart.

    python3 scripts/make_client.py            writes it
    python3 scripts/make_client.py --check    says whether it is up to date (a test runs it)
"""

import sys
from pathlib import Path

HEAD = '''"""The 1Shot API: ``OneShot`` for plain programs, ``AsyncOneShot`` for asyncio (Telegram bots).

Made by scripts/make_client.py: do not edit.
"""

from __future__ import annotations

from decimal import Decimal
from typing import Any, AsyncIterator, Awaitable, Callable, Iterable, Iterator, Optional, Union

from ._core import BASE_URL, Core, Limits, ResponseInfo, _signed
from ._flow import AsyncTransport, Driver, OwnWallet, Transport
from .models import Build, CoinPage, Coins, Health, LatestSwaps, Me, Pool, PoolPage, Quote, Stats, SwapResult, Token, TokenPage, Track, Unlock, Venues
from .transports import thread_transport, urllib_transport
'''

CLASS = '''

class {name}:
    """{doc}

    Every method may be called at any time{many}; asking again is always safe, nothing here moves a coin without the wallet's signature.
    """

    def __init__(
        self,
        api_key: Optional[str] = None,
        *,
        base_url: str = BASE_URL,
        timeout: float = 10.0,
        retries: int = 2,
        max_wait: float = 5.0,
        patience: float = 30.0,
        transport: Optional[{transport}] = None,
        on_response: Optional[Callable[[ResponseInfo], None]] = None,
    ) -> None:
        """``api_key``: ``p1s_sk_…``, on your server alone. ``timeout``: for one attempt. ``retries``: how many times a request is asked again after a lost connection, or when the service cannot answer now (503);
        ``max_wait``: the longest wait before that, whatever the server says. ``patience``: many at once wait for each other instead of failing; so long, in seconds, one request may stand in the line of its kind when
        the key's limit is used up. A turn that would come later is not waited for: ``rate_limited``, at once. ``transport``: a session you already have (transports.py). ``on_response``: hears every answer, for
        your own metrics."""
        self._core = Core(api_key, base_url, timeout, retries, max_wait, patience, on_response)
        self._driver = Driver(transport or {default})

    def __repr__(self) -> str:
        return f"{name}{{self._core!r}}"

    @property
    def limits(self) -> "dict[str, Limits]":
        """the allowance as the last answer of each kind told it: ``limits["quote"].remaining``"""
        return self._core.limits

    {a}def health(self) -> Health:
        return {w}self._driver.{run}(self._core.health())

    {a}def tokens(self, search: Optional[str] = None, *, limit: Optional[int] = None, cursor: Optional[str] = None) -> TokenPage:
        """coins with a market, the deepest first; ``search`` takes a ticker, a name, an address or a link with one"""
        return {w}self._driver.{run}(self._core.tokens(search, limit, cursor))

    {a}def all_tokens(self, search: Optional[str] = None, *, limit: int = 100) -> {Iter}[Token]:
        """all of them, page after page"""
        cursor: Optional[str] = None
        while True:
            page = {w}self.tokens(search, limit=limit, cursor=cursor)
            for x in page.tokens:
                yield x
            if not page.next_cursor:
                return
            cursor = page.next_cursor

    {a}def tokens_by_address(self, addresses: Iterable[str]) -> TokenPage:
        """The coins at these addresses: a wallet's coins with their prices in one question (``worth_gram`` says what a balance is worth). Find each by its ``address``: they come in the service's own order, and one
        that is not among them has no market that a swap could use. As many as you like: they are asked by the hundred. No addresses, no coins."""
        return {w}self._driver.{run}(self._core.tokens_by_address(addresses))

    {a}def token(self, address: str) -> Token:
        return {w}self._driver.{run}(self._core.token(address))

    {a}def find(self, text: str) -> Token:
        """The one coin a person means: with exactly this ticker (any case, ``₮`` = ``T``), the deepest of them; or the one at this address. Nobody has it: ``unknown_token``, with the close ones in
        ``details["close"]``. ``GRAM`` and ``TON`` are the network's own coin, ``address`` ``"native"``, and never a token that calls itself so. Show the address all the same: anybody may give a coin any ticker
        (``symbol_count``, ``imitates``)."""
        return {w}self._driver.{run}(self._core.find(text))

    {a}def pools(self, token: Optional[str] = None, *, dex: Optional[str] = None, limit: Optional[int] = None, cursor: Optional[str] = None) -> PoolPage:
        """pools with their reserves and fees, the deepest first"""
        return {w}self._driver.{run}(self._core.pools(token, dex, limit, cursor))

    {a}def all_pools(self, token: Optional[str] = None, *, dex: Optional[str] = None, limit: int = 100) -> {Iter}[Pool]:
        cursor: Optional[str] = None
        while True:
            page = {w}self.pools(token, dex=dex, limit=limit, cursor=cursor)
            for x in page.pools:
                yield x
            if not page.next_cursor:
                return
            cursor = page.next_cursor

    {a}def quote(
        self,
        from_: str,
        to: str,
        amount: Union[int, str],
        *,
        wallet: Optional[str] = None,
        slippage_bps: Optional[int] = None,
        max_messages: Optional[int] = None,
        exclude: Optional[Iterable[str]] = None,
        direct: bool = False,
    ) -> Quote:
        """The best route for this very amount, over all exchanges at once: ``quote(GRAM, coin, parse_gram("10"))``. Exactly one of the two sides is GRAM. With ``wallet`` it can be built from for about half a
        minute. ``slippage_bps``: 100 = 1 % (the default). ``max_messages``: how many messages the wallet signs at once, 4 (v4, the default) or 255 (W5). ``exclude``: exchanges the route must not use.
        ``direct``: no way through another coin."""
        return {w}self._driver.{run}(self._core.quote(from_, to, amount, slippage_bps, wallet, exclude, direct, max_messages))

    {a}def venues(self, from_: str, to: str, amount: Union[int, str], *, max_messages: Optional[int] = None) -> Venues:
        """what each exchange's best single pool gives for the same trade, beside the route"""
        return {w}self._driver.{run}(self._core.venues(from_, to, amount, max_messages))

    {a}def build(self, quote: Union[Quote, str], *, wallet: Optional[str] = None, valid_for_seconds: Optional[int] = None, accept: Optional[Iterable[str]] = None) -> Build:
        """The transaction for a quote: ``transaction`` is what TonConnect's ``sendTransaction`` takes. It never promises less than the quote did. ``accept``: the quote's ``must_accept``, once a person has accepted
        it."""
        return {w}self._driver.{run}(self._core.build(quote, wallet, valid_for_seconds, accept))

    {a}def track(self, swap: Union[Build, str], *, boc: Optional[str] = None, hash: Optional[str] = None) -> Track:
        """what became of a swap, as the chain tells it now. ``boc`` or ``hash``: what the wallet gave back, if it did; a swap is found without it"""
        return {w}self._driver.{run}(self._core.track(swap, _signed({{"boc": boc, "hash": hash}})))

    {a}def wait(self, swap: Union[Build, str], *, boc: Optional[str] = None, hash: Optional[str] = None, on_status: Optional[Callable[[Track], {Any}]] = None, every: float = 2.0) -> Track:
        """Asks until the end; ``on_status`` hears every change once. Also for a swap signed before your program was started anew: ``wait(track_id)``."""
        return {w}self._driver.{run}(self._core.wait(swap, _signed({{"boc": boc, "hash": hash}}), on_status, every))

    {a}def swap(
        self,
        from_: str,
        to: str,
        amount: Union[int, str],
        *,
        wallet: Union[str, OwnWallet],
        sign: Optional[Callable[[dict[str, Any]], {Any}]] = None,
        slippage_bps: Optional[int] = None,
        max_messages: Optional[int] = None,
        confirm: Optional[Callable[[Quote, Optional[Quote]], {Any}]] = None,
        min_amount_out: Optional[Union[int, str]] = None,
        max_impact_bps: Optional[int] = None,
        accept: Optional[Iterable[str]] = None,
        verify: Any = None,
        partner_fee_to: Optional[str] = None,
        before_sign: Optional[Callable[[Quote, Build], {Any}]] = None,
        on_status: Optional[Callable[[Track], {Any}]] = None,
        on_sign_error: Optional[Callable[[Exception], {Any}]] = None,
        exclude: Optional[Iterable[str]] = None,
        direct: bool = False,
        valid_for_seconds: Optional[int] = None,
        every: float = 2.0,
    ) -> SwapResult:
        """The whole way: quote, your confirmation, build, a check of every message against the chain, the wallet's signature, the end.

        ``wallet``: the person's address, with ``sign(transaction)``, which hands the transaction to their wallet and gives back what it gave (a BoC, a hash, ``{{"boc": …}}`` or nothing). Or a wallet that signs by
        itself: ``ton.KeyWallet(words)``. ``confirm(quote, before)`` sees every quote before it is built and says yes: ``True``, or the list of risks a person has accepted (``quote.must_accept``); anything else is a
        no. ``before`` is the quote it saw last, when the price has got worse since, None the first time: say what is different, ``explain(quote, lang, before)`` has the words. Without ``confirm`` the first quote is
        taken as agreed, and a worse one is never taken silently (``price_moved``).
        The person says no in ``sign``: raise ``OneShotError("rejected", …)``. After any other error the swap may have gone out, so the chain is asked; that error is not raised, ``on_sign_error`` hears it at once and
        the result has it as ``sign_error``; {silent}
        ``max_impact_bps``: how far the swap may move the price (``quote.price_impact_bps``); further: ``high_impact``. 1500 (15 %) without ``confirm``, no limit with it unless you name one.
        ``before_sign(quote, build)``: the transaction is ready and nothing is signed yet: the place to keep ``build.track_id``, with which ``wait(track_id)`` goes on after your program was started anew; what it raises
        stops the swap. ``on_status(track)`` hears every change once: a swap is on its way when there is a ``tx_hash``, and not before. ``verify``: ``toncenter_reads(key)`` or ``tonapi_reads(token)`` instead of the public servers; ``False``: no check, nothing is proven. An end that is not a success is a result, not an error; an error with a ``track_id`` came after the signature."""
        p = {{k: v for k, v in locals().items() if k != "self"}}
        return {w}self._driver.{run}(self._core.swap(p, "{sign}"))

    {a}def unlock(
        self,
        token: str,
        *,
        wallet: Union[str, OwnWallet],
        sign: Optional[Callable[[dict[str, Any]], {Any}]] = None,
        verify: Any = None,
        on_status: Optional[Callable[[Track], {Any}]] = None,
        on_sign_error: Optional[Callable[[Exception], {Any}]] = None,
        every: float = 2.0,
    ) -> Optional[Track]:
        """Coins bought on Blum's launchpad are locked in the wallet that bought them: a sale of them answers ``wallet_locked`` until their owner has said once that they may leave it. This is that one word, the whole
        way: asked for, checked against the chain, signed, followed to its end. None: nothing was locked. ``wallet``, ``sign``, ``verify`` as in ``swap``; so is ``sign_error``, on the track it gives back."""
        p = {{k: v for k, v in locals().items() if k != "self"}}
        return {w}self._driver.{run}(self._core.unlock(p, "{sign}"))

    {a}def unlock_transaction(self, wallet: str, token: str) -> Unlock:
        """… and only the transaction for it"""
        return {w}self._driver.{run}(self._core.unlock_transaction(wallet, token))

    {a}def me(self) -> Me:
        """about your own key: how often it may ask, which fees its swaps carry, how much it asked today"""
        return {w}self._driver.{run}(self._core.me())

    {a}def balances(self, wallet: str, assets: Iterable[str]) -> "dict[str, Optional[int]]":
        """up to five balances of a wallet, read from the chain now, under the very text they were asked with; None: it could not be read (never told as 0)"""
        return {w}self._driver.{run}(self._core.balances(wallet, assets))

    {a}def latest_swaps(self) -> LatestSwaps:
        """a few of the latest swaps, rounded, without a wallet or a transaction"""
        return {w}self._driver.{run}(self._core.latest_swaps())

    {a}def stats(self) -> Stats:
        """how much people trade through PepeGun: by day, by exchange, by the way of trading (what pepegun.app/stats shows). Needs no key"""
        return {w}self._driver.{run}(self._core.stats())

    {a}def coins(self) -> Coins:
        """every coin with a page of its own on pepegun.app, the deepest first. Needs no key"""
        return {w}self._driver.{run}(self._core.coins())

    {a}def coin(self, name: str) -> CoinPage:
        """What stands on the page of a coin: its price, its highest, a chart, its pools, its links. By its name there (``pepegun.app/token/<name>``) or by its address; a coin without a page
        is ``not_found``. Needs no key"""
        return {w}self._driver.{run}(self._core.coin(name))

    {a}def decimals(self, asset: str) -> int:
        """how many decimals a coin has; asked once"""
        return {w}self._driver.{run}(self._core.decimals(asset))

    {a}def amount(self, asset: str, text: Union[str, int, Decimal]) -> int:
        """``"12.5"`` of a coin in its smallest unit: ``amount(coin, "12.5")``"""
        return {w}self._driver.{run}(self._core.amount(asset, text))
'''

PLAIN = dict(name="OneShot", doc='The 1Shot API.\n\n        shot = OneShot(os.environ["ONESHOT_KEY"])\n        quote = shot.quote(GRAM, coin, parse_gram("10"))\n        result = shot.swap(GRAM, coin, parse_gram("10"), wallet=wallet, sign=send)',
             many=" and from many threads at once", transport="Transport", default="urllib_transport", silent="a ``sign`` that waits for a phone needs a\n        time limit of its own (``AsyncOneShot`` asks the chain beside a silent one).", a="", w="", run="run", sign="sign", Iter="Iterator", Any="Any")  # fmt: skip
ASYNC = dict(name="AsyncOneShot", doc='The 1Shot API under asyncio.\n\n        shot = AsyncOneShot(os.environ["ONESHOT_KEY"])\n        quote = await shot.quote(GRAM, coin, parse_gram("10"))\n        result = await shot.swap(GRAM, coin, parse_gram("10"), wallet=wallet, sign=send)',
             many=" and many at once", transport="AsyncTransport", default="thread_transport", silent="a wallet that says nothing for ten seconds does not hold the\n        swap up either: the chain is asked beside it. To stop earlier cancel the task: what was signed goes on.", a="async ", w="await ", run="arun", sign="asign", Iter="AsyncIterator", Any="Union[Any, Awaitable[Any]]")  # fmt: skip

text = HEAD + CLASS.format(**PLAIN) + CLASS.format(**ASYNC)
at = Path(__file__).parent.parent / "src/pepegun_oneshot/client.py"
if "--check" in sys.argv:
    sys.exit(0 if at.exists() and at.read_text("utf-8") == text else "client.py is not what scripts/make_client.py makes")
at.write_text(text, "utf-8")
