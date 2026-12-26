"""Proof before a signature: the transaction of a build is read back, message by message, against the quote a person agreed to and against the chain, asked through servers that are not ours.

    proof = verify_build(quote, build)              # or: await averify_build(quote, build)
    if not proof.ok:
        raise RuntimeError(proof.why)               # nothing was signed
    send(proof.transaction)                         # made anew of the checked parts alone

``swap()`` does this by itself.

What it cannot prove is the price: ``amount_out`` and ``min_amount_out`` are the service's word, and our fee is a part of them on a sale. They are what ``confirm`` shows a person; who sells without looking compares
``amount_out`` with a price of his own.
"""

from __future__ import annotations

import time
from dataclasses import dataclass, field
from typing import Any, Optional, Union

from .._fit import unsound
from .._flow import AsyncTransport, Call, Driver, Flow, Transport
from ..models import Build, Quote
from ..transports import thread_transport, urllib_transport
from .cell import friendly, raw_address
from .check import Account, CheckedLeg, No, Terms, check, check_unlock
from .reads import NetReads, Unread, public_reads, toncenter_reads, tonapi_reads

__all__ = ["Account", "CheckedLeg", "NetReads", "Proof", "Unread", "averify_build", "averify_unlock", "public_reads", "toncenter_reads", "tonapi_reads", "unlock_flow", "verify_build", "verify_flow", "verify_unlock"]  # fmt: skip

_FEE_PART, _FEE_MIN, _PARTNER_PART = 1000, 10_000_000, 100


@dataclass(frozen=True)
class Proof:
    ok: bool
    #: sign this one
    transaction: Optional[dict[str, Any]] = None
    legs: "list[CheckedLeg]" = field(default_factory=list)
    #: the GRAM on top of the swap; most of it comes back
    gas_nano: int = 0
    why: str = ""
    #: only that nobody could be asked: try again, or pass reads of your own
    unread: bool = False


def verify_flow(quote: Quote, transaction: "dict[str, Any]", reads: Any, *, wallet: Optional[str], partner_fee_to: Optional[str], max_messages: Optional[int], now: Optional[int]) -> Flow:

    def no(why: str) -> Proof:
        return Proof(False, why=why)

    try:
        buy, own = quote.side == "buy", raw_address(wallet or quote.wallet or "")
        if quote.wallet is not None and raw_address(quote.wallet) != own:
            return no("the quote was made for another wallet")
        ours, theirs, least, messages = quote.fees.platform_fee_nano, quote.fees.partner_fee_nano, quote.min_amount_out, transaction["messages"]
        odd = unsound(quote, len(messages) - bool(ours) - bool(theirs))
        if odd:
            return no(f"the quote does not hold together: {odd}")
        # the GRAM of the swap: what goes in, or what the person is told will come out, before the fees. (Not what would come out by the least amount and the slippage: with a large one that is any number)
        gram = quote.amount_in if buy else quote.amount_out + ours + theirs

        def most(part: int, at_least: int) -> int:
            f = max(gram // part, at_least)
            return f + f // 100

        if ours > most(_FEE_PART, _FEE_MIN):
            return no("a larger fee than the service's")
        if theirs > most(_PARTNER_PART, 0):
            return no("a larger partner's fee than one per cent")
        if theirs and not partner_fee_to:
            return no("a partner's fee, and nobody said whose: pass partner_fee_to")
        fees = []
        if ours:
            i = len(messages) - (2 if theirs else 1)
            if i < 0:
                return no("no fee message")
            fees.append((friendly(messages[i]["address"])[0], ours))
        if theirs:
            fees.append((raw_address(partner_fee_to or ""), theirs))
        terms = Terms(quote.side, own, quote.to.asset if buy else quote.from_.asset, quote.amount_in, least if buy else least + ours + theirs, quote.slippage_bps, fees, max_messages or 255, now or int(time.time()),
                      (quote.to.check.buy_tax_bps or 0) if buy and quote.to.check else 0, quote.price_impact_bps)  # fmt: skip
    except Exception as e:  # noqa: BLE001 (closed on any doubt)
        return no(f"could not be checked: {str(e)[:120] or type(e).__name__}")
    return (yield from _drive(check(transaction, terms), reads))


def _drive(flow: Any, reads: Any) -> Flow:
    """a check's questions about the chain, put to ``reads``"""
    unread = False
    answer: Any = None
    error: Optional[Exception] = None
    try:
        while True:
            try:
                ask = flow.throw(error) if error else flow.send(answer)
            except StopIteration as end:
                done = end.value
                return Proof(True, done.request, getattr(done, "legs", []), done.gas_nano)
            answer, error = None, None
            try:
                answer = (yield from reads.flow(ask.what, *ask.args)) if hasattr(reads, "flow") else (yield Call(getattr(reads, ask.what), ask.args))
            except Exception as e:  # noqa: BLE001 (a failed read is a refusal, not a pass)
                unread, error = unread or isinstance(e, Unread), e
    except No as e:
        return Proof(False, why=str(e), unread=unread)
    except Exception as e:  # noqa: BLE001 (closed on any doubt)
        return Proof(False, why=f"could not be checked: {str(e)[:120] or type(e).__name__}", unread=unread)


def unlock_flow(transaction: "dict[str, Any]", reads: Any, *, wallet: str, token: str, now: Optional[int]) -> Flow:
    try:
        flow = check_unlock(transaction, raw_address(wallet), raw_address(token), now or int(time.time()))
    except ValueError as e:
        return Proof(False, why=str(e))
    return (yield from _drive(flow, reads))


def _tx(build: "Union[Build, dict[str, Any]]") -> "dict[str, Any]":
    return build.transaction if isinstance(build, Build) else build


def verify_build(quote: Quote, build: "Union[Build, dict[str, Any]]", reads: Any = None, *, wallet: Optional[str] = None, partner_fee_to: Optional[str] = None, max_messages: Optional[int] = None, now: Optional[int] = None,
                 transport: Transport = urllib_transport) -> Proof:  # fmt: skip
    """``quote``: what the person agreed to. ``reads``: ``public_reads()`` by default, ``toncenter_reads(key)``, ``tonapi_reads(token)``, or an object of your own with ``account(address)`` → ``Account`` or None,
    ``wallet_of(coin, owner)`` → raw address or None, ``held(wallet)`` → int. ``partner_fee_to``: the address your key's own fee is paid to."""
    return Driver(transport).run(verify_flow(quote, _tx(build), reads or public_reads(), wallet=wallet, partner_fee_to=partner_fee_to, max_messages=max_messages, now=now))


async def averify_build(quote: Quote, build: "Union[Build, dict[str, Any]]", reads: Any = None, *, wallet: Optional[str] = None, partner_fee_to: Optional[str] = None, max_messages: Optional[int] = None,
                        now: Optional[int] = None, transport: AsyncTransport = thread_transport) -> Proof:  # fmt: skip
    """the same under asyncio; the three methods of ``reads`` may be coroutines"""
    return await Driver(transport).arun(verify_flow(quote, _tx(build), reads or public_reads(), wallet=wallet, partner_fee_to=partner_fee_to, max_messages=max_messages, now=now))


def verify_unlock(wallet: str, token: str, transaction: "dict[str, Any]", reads: Any = None, *, now: Optional[int] = None, transport: Transport = urllib_transport) -> Proof:
    """The same for the word that opens a wallet with coins from Blum's launchpad (``shot.unlock()`` does it by itself): exactly one message, to the person's own wallet of that coin, with nothing else in it."""
    return Driver(transport).run(unlock_flow(transaction, reads or public_reads(), wallet=wallet, token=token, now=now))


async def averify_unlock(wallet: str, token: str, transaction: "dict[str, Any]", reads: Any = None, *, now: Optional[int] = None, transport: AsyncTransport = thread_transport) -> Proof:
    """the same under asyncio"""
    return await Driver(transport).arun(unlock_flow(transaction, reads or public_reads(), wallet=wallet, token=token, now=now))
