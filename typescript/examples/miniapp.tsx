/* A swap in a Telegram mini app, or on any page: React and TonConnect.
 * The key is a publishable one (p1s_pk_…): it works only from the addresses named with it.
 * Make one on https://pepegun.app/api-token
 *   npm i @pepegun/1shot @tonconnect/ui-react react */
import { useEffect, useState } from 'react';
import { TonConnectButton, useTonConnectUI, useTonWallet } from '@tonconnect/ui-react';
import { formatAmount, formatGram, GRAM, parseGram } from '@pepegun/1shot';
import { OneShot, OneShotError, type Quote } from '@pepegun/1shot';
import { explain } from '@pepegun/1shot/words';

const LANG = 'en'; // or 'ru'
const shot = new OneShot({ apiKey: 'p1s_pk_…' });
/** the swap whose end nobody has seen yet. A phone may load the page anew
 *  on its way back from the wallet, and the swap must not be forgotten */
const OPEN = '1shot-open-swap';

/** a price on the screen, the one before it if it has got worse, and what the person says */
interface Asked { quote: Quote; before: Quote | null; answer: (yes: boolean) => void }

export function Buy({ coin }: { coin: string }) {
  const [ui] = useTonConnectUI();
  const wallet = useTonWallet();
  const [gram, setGram] = useState('5');
  const [asked, setAsked] = useState<Asked | null>(null);
  const [busy, setBusy] = useState(false);
  const [said, setSaid] = useState('');

  // the page was loaded anew in the middle of a swap: how did it end?
  useEffect(() => {
    const trackId = localStorage.getItem(OPEN);
    if (!trackId) return;
    const stop = new AbortController();
    setBusy(true);
    setSaid('Looking how your last swap ended…');
    shot.wait(trackId, { signal: stop.signal }).catch((e) => e).then((end) => {
      if (stop.signal.aborted) return; // the page is closed: next time
      localStorage.removeItem(OPEN);
      setSaid(explain(end, LANG).join(' '));
      setBusy(false);
    });
    return () => stop.abort();
  }, []);

  async function buy() {
    setBusy(true);
    setSaid('');
    try {
      const result = await shot.swap({
        from: GRAM,
        to: coin,
        amount: parseGram(gram.replace(',', '.')), // some keyboards have only a comma
        wallet: wallet!.account.address,
        maxMessages: atOnce(),
        // the price goes on the screen, and the swap waits for the button;
        // called again if the price has got worse meanwhile, with the one before
        confirm: (quote, before) => new Promise((done) => {
          const answer = (yes: boolean) => {
            setAsked(null);
            done(yes && { accept: quote.mustAccept });
          };
          setAsked({ quote, before, answer });
        }),
        beforeSign: ({ build }) => localStorage.setItem(OPEN, build.trackId),
        sign: (tx) => {
          setSaid('Confirm it in your wallet');
          return ui.sendTransaction(tx);
        },
        // the wallet's window was closed, or its line was lost: it may have sent all the same
        onSignError: () => setSaid('No answer from the wallet. Looking whether the swap went out…'),
        // on its way is what is on the chain, and nothing before that
        onStatus: (t) => {
          if (t.txHash && !t.final) setSaid('On its way…');
        },
      });
      localStorage.removeItem(OPEN);
      setSaid(explain(result, LANG).join(' '));
    } catch (e) {
      const code = e instanceof OneShotError ? e.code : '';
      const sent = e instanceof OneShotError && e.trackId; // it may have gone out: keep it
      if (!sent) localStorage.removeItem(OPEN);
      // the person's own «no» needs no words. Of an error after the signature
      // `explain` says: look in the wallet before trying again
      const no = code === 'declined' || code === 'rejected';
      setSaid(no ? '' : explain(e as Error, LANG).join(' '));
    } finally {
      setBusy(false);
    }
  }

  /** how many messages this wallet signs at once: more of them, a better price for a large swap */
  function atOnce(): number {
    for (const f of wallet!.device.features) {
      if (typeof f === 'object' && f.name === 'SendTransaction') return f.maxMessages;
    }
    return 4;
  }

  if (!wallet) return <section><TonConnectButton /><p>{said}</p></section>;

  if (asked) {
    const { quote, before, answer } = asked;
    return (
      <section>
        <p>You pay {formatAmount(quote.amountIn, quote.from)}</p>
        <p>You get {formatAmount(quote.amountOut, quote.to)}</p>
        <p>At least {formatAmount(quote.minAmountOut, quote.to)}</p>
        <p>Fee {formatGram(quote.fees.platformFeeNano)} GRAM</p>
        {explain(quote, LANG, before).map((line) => <p key={line}>⚠️ {line}</p>)}
        <button onClick={() => answer(true)}>{before ? 'Swap at the new price' : 'Swap'}</button>
        <button onClick={() => answer(false)}>Back</button>
      </section>
    );
  }

  return (
    <section>
      <input value={gram} onChange={(e) => setGram(e.target.value)} inputMode="decimal" />
      <button onClick={buy} disabled={busy}>Buy</button>
      <p>{said}</p>
    </section>
  );
}
