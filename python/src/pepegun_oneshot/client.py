"""The 1Shot API: ``OneShot`` for plain programs, ``AsyncOneShot`` for asyncio (Telegram bots).

Made by scripts/make_client.py: do not edit.
"""

from __future__ import annotations

from decimal import Decimal
from typing import Any, AsyncIterator, Awaitable, Callable, Iterable, Iterator, Optional, Union

from ._core import BASE_URL, Core, Limits, ResponseInfo, _signed
from ._flow import AsyncTransport, Driver, OwnWallet, Transport
from .models import Build, CoinPage, Coins, Health, LatestSwaps, Me, Pool, PoolPage, Quote, Stats, SwapResult, Token, TokenPage, Track, Unlock, Venues
from .transports import thread_transport, urllib_transport


class OneShot:
    """The 1Shot API.

        shot = OneShot(os.environ["ONESHOT_KEY"])
        quote = shot.quote(GRAM, coin, parse_gram("10"))
        result = shot.swap(GRAM, coin, parse_gram("10"), wallet=wallet, sign=send)

    Every method may be called at any time and from many threads at once; asking again is always safe, nothing here moves a coin without the wallet's signature.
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
        transport: Optional[Transport] = None,
        on_response: Optional[Callable[[ResponseInfo], None]] = None,
    ) -> None:
        """``api_key``: ``p1s_sk_…``, on your server alone. ``timeout``: for one attempt. ``retries``: how many times a request is asked again after a lost connection, or when the service cannot answer now (503);
        ``max_wait``: the longest wait before that, whatever the server says. ``patience``: many at once wait for each other instead of failing; so long, in seconds, one request may stand in the line of its kind when
        the key's limit is used up. A turn that would come later is not waited for: ``rate_limited``, at once. ``transport``: a session you already have (transports.py). ``on_response``: hears every answer, for
        your own metrics."""
        self._core = Core(api_key, base_url, timeout, retries, max_wait, patience, on_response)
        self._driver = Driver(transport or urllib_transport)

    def __repr__(self) -> str:
        return f"OneShot{self._core!r}"

    @property
    def limits(self) -> "dict[str, Limits]":
        """the allowance as the last answer of each kind told it: ``limits["quote"].remaining``"""
        return self._core.limits

    def health(self) -> Health:
        return self._driver.run(self._core.health())

    def tokens(self, search: Optional[str] = None, *, limit: Optional[int] = None, cursor: Optional[str] = None) -> TokenPage:
        """coins with a market, the deepest first; ``search`` takes a ticker, a name, an address or a link with one"""
        return self._driver.run(self._core.tokens(search, limit, cursor))

    def all_tokens(self, search: Optional[str] = None, *, limit: int = 100) -> Iterator[Token]:
        """all of them, page after page"""
        cursor: Optional[str] = None
        while True:
            page = self.tokens(search, limit=limit, cursor=cursor)
            for x in page.tokens:
                yield x
            if not page.next_cursor:
                return
            cursor = page.next_cursor

    def tokens_by_address(self, addresses: Iterable[str]) -> TokenPage:
        """The coins at these addresses: a wallet's coins with their prices in one question (``worth_gram`` says what a balance is worth). Find each by its ``address``: they come in the service's own order, and one
        that is not among them has no market that a swap could use. As many as you like: they are asked by the hundred. No addresses, no coins."""
        return self._driver.run(self._core.tokens_by_address(addresses))

    def token(self, address: str) -> Token:
        return self._driver.run(self._core.token(address))

    def find(self, text: str) -> Token:
        """The one coin a person means: with exactly this ticker (any case, ``₮`` = ``T``), the deepest of them; or the one at this address. Nobody has it: ``unknown_token``, with the close ones in
        ``details["close"]``. ``GRAM`` and ``TON`` are the network's own coin, ``address`` ``"native"``, and never a token that calls itself so. Show the address all the same: anybody may give a coin any ticker
        (``symbol_count``, ``imitates``)."""
        return self._driver.run(self._core.find(text))

    def pools(self, token: Optional[str] = None, *, dex: Optional[str] = None, limit: Optional[int] = None, cursor: Optional[str] = None) -> PoolPage:
        """pools with their reserves and fees, the deepest first"""
        return self._driver.run(self._core.pools(token, dex, limit, cursor))

    def all_pools(self, token: Optional[str] = None, *, dex: Optional[str] = None, limit: int = 100) -> Iterator[Pool]:
        cursor: Optional[str] = None
        while True:
            page = self.pools(token, dex=dex, limit=limit, cursor=cursor)
            for x in page.pools:
                yield x
            if not page.next_cursor:
                return
            cursor = page.next_cursor

    def quote(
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
        return self._driver.run(self._core.quote(from_, to, amount, slippage_bps, wallet, exclude, direct, max_messages))

    def venues(self, from_: str, to: str, amount: Union[int, str], *, max_messages: Optional[int] = None) -> Venues:
        """what each exchange's best single pool gives for the same trade, beside the route"""
        return self._driver.run(self._core.venues(from_, to, amount, max_messages))

    def build(self, quote: Union[Quote, str], *, wallet: Optional[str] = None, valid_for_seconds: Optional[int] = None, accept: Optional[Iterable[str]] = None) -> Build:
        """The transaction for a quote: ``transaction`` is what TonConnect's ``sendTransaction`` takes. It never promises less than the quote did. ``accept``: the quote's ``must_accept``, once a person has accepted
        it."""
        return self._driver.run(self._core.build(quote, wallet, valid_for_seconds, accept))

    def track(self, swap: Union[Build, str], *, boc: Optional[str] = None, hash: Optional[str] = None) -> Track:
        """what became of a swap, as the chain tells it now. ``boc`` or ``hash``: what the wallet gave back, if it did; a swap is found without it"""
        return self._driver.run(self._core.track(swap, _signed({"boc": boc, "hash": hash})))

    def wait(self, swap: Union[Build, str], *, boc: Optional[str] = None, hash: Optional[str] = None, on_status: Optional[Callable[[Track], Any]] = None, every: float = 2.0) -> Track:
        """Asks until the end; ``on_status`` hears every change once. Also for a swap signed before your program was started anew: ``wait(track_id)``."""
        return self._driver.run(self._core.wait(swap, _signed({"boc": boc, "hash": hash}), on_status, every))

    def swap(
        self,
        from_: str,
        to: str,
        amount: Union[int, str],
        *,
        wallet: Union[str, OwnWallet],
        sign: Optional[Callable[[dict[str, Any]], Any]] = None,
        slippage_bps: Optional[int] = None,
        max_messages: Optional[int] = None,
        confirm: Optional[Callable[[Quote, Optional[Quote]], Any]] = None,
        min_amount_out: Optional[Union[int, str]] = None,
        max_impact_bps: Optional[int] = None,
        accept: Optional[Iterable[str]] = None,
        verify: Any = None,
        partner_fee_to: Optional[str] = None,
        before_sign: Optional[Callable[[Quote, Build], Any]] = None,
        on_status: Optional[Callable[[Track], Any]] = None,
        on_sign_error: Optional[Callable[[Exception], Any]] = None,
        exclude: Optional[Iterable[str]] = None,
        direct: bool = False,
        valid_for_seconds: Optional[int] = None,
        every: float = 2.0,
    ) -> SwapResult:
        """The whole way: quote, your confirmation, build, a check of every message against the chain, the wallet's signature, the end.

        ``wallet``: the person's address, with ``sign(transaction)``, which hands the transaction to their wallet and gives back what it gave (a BoC, a hash, ``{"boc": …}`` or nothing). Or a wallet that signs by
        itself: ``ton.KeyWallet(words)``. ``confirm(quote, before)`` sees every quote before it is built and says yes: ``True``, or the list of risks a person has accepted (``quote.must_accept``); anything else is a
        no. ``before`` is the quote it saw last, when the price has got worse since, None the first time: say what is different, ``explain(quote, lang, before)`` has the words. Without ``confirm`` the first quote is
        taken as agreed, and a worse one is never taken silently (``price_moved``).
        The person says no in ``sign``: raise ``OneShotError("rejected", …)``. After any other error the swap may have gone out, so the chain is asked; that error is not raised, ``on_sign_error`` hears it at once and
        the result has it as ``sign_error``; a ``sign`` that waits for a phone needs a
        time limit of its own (``AsyncOneShot`` asks the chain beside a silent one).
        ``max_impact_bps``: how far the swap may move the price (``quote.price_impact_bps``); further: ``high_impact``. 1500 (15 %) without ``confirm``, no limit with it unless you name one.
        ``before_sign(quote, build)``: the transaction is ready and nothing is signed yet: the place to keep ``build.track_id``, with which ``wait(track_id)`` goes on after your program was started anew; what it raises
        stops the swap. ``on_status(track)`` hears every change once: a swap is on its way when there is a ``tx_hash``, and not before. ``verify``: ``toncenter_reads(key)`` or ``tonapi_reads(token)`` instead of the public servers; ``False``: no check, nothing is proven. An end that is not a success is a result, not an error; an error with a ``track_id`` came after the signature."""
        p = {k: v for k, v in locals().items() if k != "self"}
        return self._driver.run(self._core.swap(p, "sign"))

    def unlock(
        self,
        token: str,
        *,
        wallet: Union[str, OwnWallet],
        sign: Optional[Callable[[dict[str, Any]], Any]] = None,
        verify: Any = None,
        on_status: Optional[Callable[[Track], Any]] = None,
        on_sign_error: Optional[Callable[[Exception], Any]] = None,
        every: float = 2.0,
    ) -> Optional[Track]:
        """Coins bought on Blum's launchpad are locked in the wallet that bought them: a sale of them answers ``wallet_locked`` until their owner has said once that they may leave it. This is that one word, the whole
        way: asked for, checked against the chain, signed, followed to its end. None: nothing was locked. ``wallet``, ``sign``, ``verify`` as in ``swap``; so is ``sign_error``, on the track it gives back."""
        p = {k: v for k, v in locals().items() if k != "self"}
        return self._driver.run(self._core.unlock(p, "sign"))

    def unlock_transaction(self, wallet: str, token: str) -> Unlock:
        """… and only the transaction for it"""
        return self._driver.run(self._core.unlock_transaction(wallet, token))

    def me(self) -> Me:
        """about your own key: how often it may ask, which fees its swaps carry, how much it asked today"""
        return self._driver.run(self._core.me())

    def balances(self, wallet: str, assets: Iterable[str]) -> "dict[str, Optional[int]]":
        """up to five balances of a wallet, read from the chain now, under the very text they were asked with; None: it could not be read (never told as 0)"""
        return self._driver.run(self._core.balances(wallet, assets))

    def latest_swaps(self) -> LatestSwaps:
        """a few of the latest swaps, rounded, without a wallet or a transaction"""
        return self._driver.run(self._core.latest_swaps())

    def stats(self) -> Stats:
        """how much people trade through PepeGun: by day, by exchange, by the way of trading (what pepegun.app/stats shows). Needs no key"""
        return self._driver.run(self._core.stats())

    def coins(self) -> Coins:
        """every coin with a page of its own on pepegun.app, the deepest first. Needs no key"""
        return self._driver.run(self._core.coins())

    def coin(self, name: str) -> CoinPage:
        """What stands on the page of a coin: its price, its highest, a chart, its pools, its links. By its name there (``pepegun.app/token/<name>``) or by its address; a coin without a page
        is ``not_found``. Needs no key"""
        return self._driver.run(self._core.coin(name))

    def decimals(self, asset: str) -> int:
        """how many decimals a coin has; asked once"""
        return self._driver.run(self._core.decimals(asset))

    def amount(self, asset: str, text: Union[str, int, Decimal]) -> int:
        """``"12.5"`` of a coin in its smallest unit: ``amount(coin, "12.5")``"""
        return self._driver.run(self._core.amount(asset, text))


class AsyncOneShot:
    """The 1Shot API under asyncio.

        shot = AsyncOneShot(os.environ["ONESHOT_KEY"])
        quote = await shot.quote(GRAM, coin, parse_gram("10"))
        result = await shot.swap(GRAM, coin, parse_gram("10"), wallet=wallet, sign=send)

    Every method may be called at any time and many at once; asking again is always safe, nothing here moves a coin without the wallet's signature.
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
        transport: Optional[AsyncTransport] = None,
        on_response: Optional[Callable[[ResponseInfo], None]] = None,
    ) -> None:
        """``api_key``: ``p1s_sk_…``, on your server alone. ``timeout``: for one attempt. ``retries``: how many times a request is asked again after a lost connection, or when the service cannot answer now (503);
        ``max_wait``: the longest wait before that, whatever the server says. ``patience``: many at once wait for each other instead of failing; so long, in seconds, one request may stand in the line of its kind when
        the key's limit is used up. A turn that would come later is not waited for: ``rate_limited``, at once. ``transport``: a session you already have (transports.py). ``on_response``: hears every answer, for
        your own metrics."""
        self._core = Core(api_key, base_url, timeout, retries, max_wait, patience, on_response)
        self._driver = Driver(transport or thread_transport)

    def __repr__(self) -> str:
        return f"AsyncOneShot{self._core!r}"

    @property
    def limits(self) -> "dict[str, Limits]":
        """the allowance as the last answer of each kind told it: ``limits["quote"].remaining``"""
        return self._core.limits

    async def health(self) -> Health:
        return await self._driver.arun(self._core.health())

    async def tokens(self, search: Optional[str] = None, *, limit: Optional[int] = None, cursor: Optional[str] = None) -> TokenPage:
        """coins with a market, the deepest first; ``search`` takes a ticker, a name, an address or a link with one"""
        return await self._driver.arun(self._core.tokens(search, limit, cursor))

    async def all_tokens(self, search: Optional[str] = None, *, limit: int = 100) -> AsyncIterator[Token]:
        """all of them, page after page"""
        cursor: Optional[str] = None
        while True:
            page = await self.tokens(search, limit=limit, cursor=cursor)
            for x in page.tokens:
                yield x
            if not page.next_cursor:
                return
            cursor = page.next_cursor

    async def tokens_by_address(self, addresses: Iterable[str]) -> TokenPage:
        """The coins at these addresses: a wallet's coins with their prices in one question (``worth_gram`` says what a balance is worth). Find each by its ``address``: they come in the service's own order, and one
        that is not among them has no market that a swap could use. As many as you like: they are asked by the hundred. No addresses, no coins."""
        return await self._driver.arun(self._core.tokens_by_address(addresses))

    async def token(self, address: str) -> Token:
        return await self._driver.arun(self._core.token(address))

    async def find(self, text: str) -> Token:
        """The one coin a person means: with exactly this ticker (any case, ``₮`` = ``T``), the deepest of them; or the one at this address. Nobody has it: ``unknown_token``, with the close ones in
        ``details["close"]``. ``GRAM`` and ``TON`` are the network's own coin, ``address`` ``"native"``, and never a token that calls itself so. Show the address all the same: anybody may give a coin any ticker
        (``symbol_count``, ``imitates``)."""
        return await self._driver.arun(self._core.find(text))

    async def pools(self, token: Optional[str] = None, *, dex: Optional[str] = None, limit: Optional[int] = None, cursor: Optional[str] = None) -> PoolPage:
        """pools with their reserves and fees, the deepest first"""
        return await self._driver.arun(self._core.pools(token, dex, limit, cursor))

    async def all_pools(self, token: Optional[str] = None, *, dex: Optional[str] = None, limit: int = 100) -> AsyncIterator[Pool]:
        cursor: Optional[str] = None
        while True:
            page = await self.pools(token, dex=dex, limit=limit, cursor=cursor)
            for x in page.pools:
                yield x
            if not page.next_cursor:
                return
            cursor = page.next_cursor

    async def quote(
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
        return await self._driver.arun(self._core.quote(from_, to, amount, slippage_bps, wallet, exclude, direct, max_messages))

    async def venues(self, from_: str, to: str, amount: Union[int, str], *, max_messages: Optional[int] = None) -> Venues:
        """what each exchange's best single pool gives for the same trade, beside the route"""
        return await self._driver.arun(self._core.venues(from_, to, amount, max_messages))

    async def build(self, quote: Union[Quote, str], *, wallet: Optional[str] = None, valid_for_seconds: Optional[int] = None, accept: Optional[Iterable[str]] = None) -> Build:
        """The transaction for a quote: ``transaction`` is what TonConnect's ``sendTransaction`` takes. It never promises less than the quote did. ``accept``: the quote's ``must_accept``, once a person has accepted
        it."""
        return await self._driver.arun(self._core.build(quote, wallet, valid_for_seconds, accept))

    async def track(self, swap: Union[Build, str], *, boc: Optional[str] = None, hash: Optional[str] = None) -> Track:
        """what became of a swap, as the chain tells it now. ``boc`` or ``hash``: what the wallet gave back, if it did; a swap is found without it"""
        return await self._driver.arun(self._core.track(swap, _signed({"boc": boc, "hash": hash})))

    async def wait(self, swap: Union[Build, str], *, boc: Optional[str] = None, hash: Optional[str] = None, on_status: Optional[Callable[[Track], Union[Any, Awaitable[Any]]]] = None, every: float = 2.0) -> Track:
        """Asks until the end; ``on_status`` hears every change once. Also for a swap signed before your program was started anew: ``wait(track_id)``."""
        return await self._driver.arun(self._core.wait(swap, _signed({"boc": boc, "hash": hash}), on_status, every))

    async def swap(
        self,
        from_: str,
        to: str,
        amount: Union[int, str],
        *,
        wallet: Union[str, OwnWallet],
        sign: Optional[Callable[[dict[str, Any]], Union[Any, Awaitable[Any]]]] = None,
        slippage_bps: Optional[int] = None,
        max_messages: Optional[int] = None,
        confirm: Optional[Callable[[Quote, Optional[Quote]], Union[Any, Awaitable[Any]]]] = None,
        min_amount_out: Optional[Union[int, str]] = None,
        max_impact_bps: Optional[int] = None,
        accept: Optional[Iterable[str]] = None,
        verify: Any = None,
        partner_fee_to: Optional[str] = None,
        before_sign: Optional[Callable[[Quote, Build], Union[Any, Awaitable[Any]]]] = None,
        on_status: Optional[Callable[[Track], Union[Any, Awaitable[Any]]]] = None,
        on_sign_error: Optional[Callable[[Exception], Union[Any, Awaitable[Any]]]] = None,
        exclude: Optional[Iterable[str]] = None,
        direct: bool = False,
        valid_for_seconds: Optional[int] = None,
        every: float = 2.0,
    ) -> SwapResult:
        """The whole way: quote, your confirmation, build, a check of every message against the chain, the wallet's signature, the end.

        ``wallet``: the person's address, with ``sign(transaction)``, which hands the transaction to their wallet and gives back what it gave (a BoC, a hash, ``{"boc": …}`` or nothing). Or a wallet that signs by
        itself: ``ton.KeyWallet(words)``. ``confirm(quote, before)`` sees every quote before it is built and says yes: ``True``, or the list of risks a person has accepted (``quote.must_accept``); anything else is a
        no. ``before`` is the quote it saw last, when the price has got worse since, None the first time: say what is different, ``explain(quote, lang, before)`` has the words. Without ``confirm`` the first quote is
        taken as agreed, and a worse one is never taken silently (``price_moved``).
        The person says no in ``sign``: raise ``OneShotError("rejected", …)``. After any other error the swap may have gone out, so the chain is asked; that error is not raised, ``on_sign_error`` hears it at once and
        the result has it as ``sign_error``; a wallet that says nothing for ten seconds does not hold the
        swap up either: the chain is asked beside it. To stop earlier cancel the task: what was signed goes on.
        ``max_impact_bps``: how far the swap may move the price (``quote.price_impact_bps``); further: ``high_impact``. 1500 (15 %) without ``confirm``, no limit with it unless you name one.
        ``before_sign(quote, build)``: the transaction is ready and nothing is signed yet: the place to keep ``build.track_id``, with which ``wait(track_id)`` goes on after your program was started anew; what it raises
        stops the swap. ``on_status(track)`` hears every change once: a swap is on its way when there is a ``tx_hash``, and not before. ``verify``: ``toncenter_reads(key)`` or ``tonapi_reads(token)`` instead of the public servers; ``False``: no check, nothing is proven. An end that is not a success is a result, not an error; an error with a ``track_id`` came after the signature."""
        p = {k: v for k, v in locals().items() if k != "self"}
        return await self._driver.arun(self._core.swap(p, "asign"))

    async def unlock(
        self,
        token: str,
        *,
        wallet: Union[str, OwnWallet],
        sign: Optional[Callable[[dict[str, Any]], Union[Any, Awaitable[Any]]]] = None,
        verify: Any = None,
        on_status: Optional[Callable[[Track], Union[Any, Awaitable[Any]]]] = None,
        on_sign_error: Optional[Callable[[Exception], Union[Any, Awaitable[Any]]]] = None,
        every: float = 2.0,
    ) -> Optional[Track]:
        """Coins bought on Blum's launchpad are locked in the wallet that bought them: a sale of them answers ``wallet_locked`` until their owner has said once that they may leave it. This is that one word, the whole
        way: asked for, checked against the chain, signed, followed to its end. None: nothing was locked. ``wallet``, ``sign``, ``verify`` as in ``swap``; so is ``sign_error``, on the track it gives back."""
        p = {k: v for k, v in locals().items() if k != "self"}
        return await self._driver.arun(self._core.unlock(p, "asign"))

    async def unlock_transaction(self, wallet: str, token: str) -> Unlock:
        """… and only the transaction for it"""
        return await self._driver.arun(self._core.unlock_transaction(wallet, token))

    async def me(self) -> Me:
        """about your own key: how often it may ask, which fees its swaps carry, how much it asked today"""
        return await self._driver.arun(self._core.me())

    async def balances(self, wallet: str, assets: Iterable[str]) -> "dict[str, Optional[int]]":
        """up to five balances of a wallet, read from the chain now, under the very text they were asked with; None: it could not be read (never told as 0)"""
        return await self._driver.arun(self._core.balances(wallet, assets))

    async def latest_swaps(self) -> LatestSwaps:
        """a few of the latest swaps, rounded, without a wallet or a transaction"""
        return await self._driver.arun(self._core.latest_swaps())

    async def stats(self) -> Stats:
        """how much people trade through PepeGun: by day, by exchange, by the way of trading (what pepegun.app/stats shows). Needs no key"""
        return await self._driver.arun(self._core.stats())

    async def coins(self) -> Coins:
        """every coin with a page of its own on pepegun.app, the deepest first. Needs no key"""
        return await self._driver.arun(self._core.coins())

    async def coin(self, name: str) -> CoinPage:
        """What stands on the page of a coin: its price, its highest, a chart, its pools, its links. By its name there (``pepegun.app/token/<name>``) or by its address; a coin without a page
        is ``not_found``. Needs no key"""
        return await self._driver.arun(self._core.coin(name))

    async def decimals(self, asset: str) -> int:
        """how many decimals a coin has; asked once"""
        return await self._driver.arun(self._core.decimals(asset))

    async def amount(self, asset: str, text: Union[str, int, Decimal]) -> int:
        """``"12.5"`` of a coin in its smallest unit: ``amount(coin, "12.5")``"""
        return await self._driver.arun(self._core.amount(asset, text))
