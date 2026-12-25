// Buys a coin with a key of its own. It shows the price first and signs only after "yes".
//
//	ONESHOT_KEY=… WALLET_WORDS="24 words" TONCENTER_KEY=… go run ./examples/ownkey <the coin's address> <GRAM>
package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"

	oneshot "github.com/pepegunlab/1shot/go"
	"github.com/pepegunlab/1shot/go/tonwallet"
	"github.com/pepegunlab/1shot/go/words"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "ownkey <the coin's address> <GRAM>")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	key := os.Getenv("TONCENTER_KEY") // (works without one too, slower)
	mine, err := tonwallet.New(os.Getenv("WALLET_WORDS"), tonwallet.Options{TonCenterKey: key})
	if err == nil {
		err = buy(ctx, oneshot.New(os.Getenv("ONESHOT_KEY")), mine, oneshot.TonCenterReads(oneshot.ReadsOptions{Key: key}), os.Args[1], os.Args[2], os.Stdin, os.Stdout)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, words.Explain(err, "en")[0], err) // for a person, and for a log
		os.Exit(1)
	}
}

func buy(ctx context.Context, shot *oneshot.Client, mine oneshot.Wallet, reads oneshot.Reads, coin, gram string, in io.Reader, out io.Writer) error {
	amount, err := oneshot.ParseGram(gram)
	if err != nil {
		return err
	}
	answers := bufio.NewScanner(in)
	res, err := shot.Swap(ctx, oneshot.SwapParams{
		From: oneshot.GRAM, To: coin, Amount: amount, Wallet: mine, SlippageBps: 100, Reads: reads,
		// called again if the price has got worse before the transaction was ready, with the quote before it
		Confirm: func(_ context.Context, q, before *oneshot.Quote) (bool, []string) {
			fmt.Fprintf(out, "%s → %s, at least %s; impact %.2f %%, fee %s GRAM\n", q.From.Text(q.AmountIn), q.To.Text(q.AmountOut), q.To.Text(q.MinAmountOut), float64(q.PriceImpactBps)/100, oneshot.FormatGram(q.Fees.PlatformFeeNano))
			for _, s := range words.Explain(q, "en", before) { // what has changed, and every risk
				fmt.Fprintln(out, "careful:", s)
			}
			fmt.Fprint(out, "swap? yes / no: ")
			return answers.Scan() && strings.TrimSpace(answers.Text()) == "yes", q.MustAccept
		},
		// a service keeps this: with it the end can be learnt after a restart, by shot.Wait
		BeforeSign: func(_ context.Context, _ *oneshot.Quote, b *oneshot.Build) error {
			fmt.Fprintln(out, "signing, the swap's id begins with", b.TrackID[:min(12, len(b.TrackID))])
			return nil
		},
		OnStatus: func(t *oneshot.Track) { fmt.Fprintln(out, t.Status, t.TxHash) },
	})
	if err != nil {
		return err
	}
	fmt.Fprintln(out, words.Explain(res, "en")[0])
	return nil
}
