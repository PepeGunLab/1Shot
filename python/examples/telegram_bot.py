"""A Telegram bot in which people swap with their own wallets.

/buy <a ticker or an address> <GRAM> shows the price, «Swap» opens the wallet, the bot tells the end.
The bot holds no key and no coin.

    pip install pepegun-1shot aiogram "ton-connect~=1.2"
    BOT_TOKEN, ONESHOT_KEY and MANIFEST_URL (your TonConnect manifest) in the environment
    python telegram_bot.py
"""

import asyncio
import os
from itertools import count
from typing import Any, Dict, Optional

from aiogram import Bot, Dispatcher, F
from aiogram.filters import Command, CommandObject
from aiogram.types import CallbackQuery, InlineKeyboardButton, InlineKeyboardMarkup, Message
from ton_connect import AppWalletsLoader, FileStorage, TonConnect
from ton_connect.models import SendTransactionFeature, SendTransactionPayload
from ton_core import Cell, NetworkGlobalID

from pepegun_oneshot import GRAM, AsyncOneShot, OneShotError, Quote, Track
from pepegun_oneshot import explain, format_amount, format_gram, parse_gram

LANG = "en"  # or "ru"
shot = AsyncOneShot(os.environ.get("ONESHOT_KEY"))
wallets = TonConnect(
    storage=FileStorage("wallets.json"),
    manifest_url=os.environ["MANIFEST_URL"],
    app_wallets=AppWalletsLoader(include_wallets=["tonkeeper"]).get_wallets(),
)
connectors: Dict[int, Any] = {}
pressed: Dict[str, "asyncio.Future[bool]"] = {}
number = count(1)
dp = Dispatcher()


def button(text: str, **o: str) -> InlineKeyboardButton:
    return InlineKeyboardButton(text=text, **o)


def row(*buttons: InlineKeyboardButton) -> InlineKeyboardMarkup:
    return InlineKeyboardMarkup(inline_keyboard=[list(buttons)])


async def connected(message: Message) -> Optional[Any]:
    """the person's wallet; asks to connect one if there is none yet"""
    user = message.chat.id
    c = connectors.get(user)
    if c is None:
        c = connectors[user] = wallets.create_connector(str(user))
        if await c.restore():
            return c
    if c.account:
        return c
    url = await c.connect(request=c.make_connect_request(), network=NetworkGlobalID.MAINNET)
    await message.answer("Connect your wallet first.", reply_markup=row(button("Connect", url=url)))
    _, error = await c.wait_connect()
    if error:
        await message.answer("The wallet was not connected. Try /buy again.")
    return None if error else c


def signer(c: Any):
    """hands our transaction to the wallet behind a connector and gives back what the wallet gave"""

    async def sign(tx: dict) -> str:
        messages = [dict(m) for m in tx["messages"]]
        for m in messages:
            if m.get("payload"):  # (a string there would become a text comment)
                m["payload"] = Cell.one_from_boc(m["payload"])
        payload = SendTransactionPayload.model_validate({**tx, "messages": messages})
        result, error = await c.wait_transaction(await c.send_transaction(payload))
        if error:
            raise error  # («no» becomes OneShotError 'rejected'; after anything else the chain is asked)
        return result.boc

    return sign


def at_once(c: Any) -> int:
    """how many messages this wallet signs at once: more of them, a better price for a large sum"""
    for f in c.wallet.device.features:
        if isinstance(f, SendTransactionFeature) and f.max_messages:
            return f.max_messages
    return 4


async def yes_or_no(message: Message, text: str, yes: str) -> bool:
    """a question with two buttons; two minutes without an answer are a no"""
    key = str(next(number))
    pressed[key] = asyncio.get_running_loop().create_future()
    buttons = row(button(yes, callback_data=f"yes:{key}"), button("No", callback_data=f"no:{key}"))
    await message.answer(text, reply_markup=buttons)
    try:
        return await asyncio.wait_for(pressed[key], 120)
    except asyncio.TimeoutError:
        return False
    finally:
        del pressed[key]


@dp.message(Command("buy"), F.chat.type == "private")
async def buy(message: Message, command: CommandObject) -> None:
    try:
        name, gram = (command.args or "").split()
        amount = parse_gram(gram.replace(",", "."))
    except (ValueError, OneShotError):
        await message.answer("/buy <coin> <GRAM>, for example: /buy DUST 10", parse_mode=None)
        return
    try:
        coin = await shot.find(name)  # exactly this ticker, or the coin at this address
    except OneShotError as e:
        await message.answer(explain(e, LANG)[0])
        return
    c = await connected(message)
    if not c:
        return

    async def ask(q: Quote, before: Optional[Quote]):
        """shows the price and waits for the button; called again if the price has got worse meanwhile, with the one before"""
        lines = [
            f"You pay {format_amount(q.amount_in, q.from_)}, fee {format_gram(q.fees.platform_fee_nano)} GRAM",
            f"You get {format_amount(q.amount_out, q.to)}, at least {format_amount(q.min_amount_out, q.to)}",
            *(f"⚠️ {line}" for line in explain(q, LANG, before)),
            coin.friendly,  # (anybody may give a coin any ticker: the address says which one it is)
        ]
        yes = await yes_or_no(message, "\n".join(lines), "Swap at the new price" if before else "Swap")
        if yes:
            await message.answer("Confirm it in your wallet.")
        return yes and (q.must_accept or True)

    told = False

    async def heard(t: Track) -> None:
        nonlocal told
        if t.tx_hash and not t.final and not told:  # (on its way is what is on the chain, and nothing before that)
            told = True
            await message.answer("On its way…")

    async def unsure(error: Exception) -> None:
        await message.answer("No answer from the wallet. Looking whether the swap went out…")

    try:
        result = await shot.swap(
            GRAM,
            coin.address,
            amount,
            wallet=c.account.address.to_str(),
            sign=signer(c),
            max_messages=at_once(c),
            confirm=ask,
            on_status=heard,
            on_sign_error=unsure,
        )
    except OneShotError as e:
        # (with a track_id the wallet was asked already: `explain` says to look there first)
        await message.answer("All right, no swap." if e.code == "declined" else explain(e, LANG)[0])
        return
    await message.answer(explain(result, LANG)[0])


@dp.callback_query(F.data.regexp(r"^(yes|no):\d+$"))
async def press(query: CallbackQuery) -> None:
    word, key = (query.data or "").split(":")
    waiting = pressed.get(key)
    if waiting and not waiting.done():
        waiting.set_result(word == "yes")
    await query.answer(None if waiting else "This price is too old: /buy again")
    if isinstance(query.message, Message):
        await query.message.edit_reply_markup()


async def main() -> None:
    await dp.start_polling(Bot(os.environ["BOT_TOKEN"]))


if __name__ == "__main__":
    asyncio.run(main())
