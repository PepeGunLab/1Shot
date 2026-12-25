"""Buys a coin with a key of its own: shows the price, signs only after "yes".

    pip install "pepegun-1shot[ton]"
    ONESHOT_KEY=… WALLET_WORDS="24 words" TONCENTER_KEY=… python own_key.py <a ticker or an address> <GRAM>
"""

import os
import sys
from typing import Optional

from pepegun_oneshot import GRAM, OneShot, OneShotError, Quote, explain, format_amount, format_gram, name_of, parse_gram
from pepegun_oneshot.ton import KeyWallet
from pepegun_oneshot.verify import toncenter_reads


def ask(q: Quote, before: Optional[Quote]):
    """called again if the price has got worse before the transaction was ready, with the quote before it"""
    print(f"You pay  {format_amount(q.amount_in, q.from_)}, fee {format_gram(q.fees.platform_fee_nano)} GRAM")
    print(f"You get  {format_amount(q.amount_out, q.to)}, at least {format_amount(q.min_amount_out, q.to)}")
    for line in explain(q, before=before):
        print("Careful:", line)
    return input("swap? yes / no: ").strip() == "yes" and (q.must_accept or True)


def main() -> None:
    if len(sys.argv) != 3:
        sys.exit(__doc__)
    name, gram = sys.argv[1:]
    toncenter = os.environ.get("TONCENTER_KEY")  # (works without one too, slower)
    shot = OneShot(os.environ.get("ONESHOT_KEY"))
    mine = KeyWallet(os.environ["WALLET_WORDS"], toncenter_key=toncenter)
    try:
        coin = shot.find(name)
        print(name_of(coin), coin.friendly)  # (anybody may give a coin any ticker: the address says which one it is)
        result = shot.swap(
            GRAM,
            coin.address,
            parse_gram(gram),
            wallet=mine,
            slippage_bps=100,
            confirm=ask,
            verify=toncenter_reads(toncenter),
            # a service keeps this: with it the end can be learnt after a restart, by shot.wait(track_id)
            before_sign=lambda quote, build: print("signing, the swap's id begins with", build.track_id[:12]),
            on_status=lambda t: print(t.status, t.tx_hash or ""),
        )
    except OneShotError as e:
        again = f"\nask again how it ended: shot.wait(track_id), with {e.track_id}" if e.track_id else ""
        sys.exit(f"{explain(e)[0]} ({e.code}){again}")
    print(*explain(result))


if __name__ == "__main__":
    main()
