"""The price of a coin as it lives: a line whenever the chain moves it.

    ONESHOT_KEY=… python watch.py <a ticker or an address> <GRAM>
"""

import asyncio
import os
import sys

from pepegun_oneshot import GRAM, AsyncOneShot, format_amount, parse_gram
from pepegun_oneshot.stream import watch


def trouble(error, again):
    """what the service refuses, and what it lost; without this function a last word would end the loop"""
    print(error, f"(again in {again:g} s)" if again else "(it stays so)")


async def main(name: str, gram: str) -> None:
    shot = AsyncOneShot(os.environ.get("ONESHOT_KEY"))
    coin = await shot.find(name)
    async with watch(shot, GRAM, coin.address, parse_gram(gram), on_error=trouble) as prices:
        async for live in prices:
            q = live.quote
            print(f"{format_amount(q.amount_in, q.from_)} -> {format_amount(q.amount_out, q.to)}")
            alone = [v for v in live.venues.venues if v.best] if live.venues else []
            if alone:
                best = max(alone, key=lambda v: v.best.net_amount_out)
                print(f"  {best.dex} alone: {format_amount(best.best.amount_out, q.to)}")


if __name__ == "__main__":
    if len(sys.argv) != 3:
        sys.exit(__doc__)
    try:
        asyncio.run(main(*sys.argv[1:]))
    except KeyboardInterrupt:
        pass
