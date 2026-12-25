// The price of a coin as it lives: a line whenever the chain moves it.
//
//	ONESHOT_KEY=… go run ./examples/watch <the coin's address> <GRAM>
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"time"

	oneshot "github.com/pepegunlab/1shot/go"
	"github.com/pepegunlab/1shot/go/stream"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "watch <the coin's address> <GRAM>")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	amount, err := oneshot.ParseGram(os.Args[2])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := watch(ctx, oneshot.New(os.Getenv("ONESHOT_KEY")), os.Args[1], amount, os.Stdout); err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func watch(ctx context.Context, shot *oneshot.Client, coin string, amount oneshot.Amount, out io.Writer) error {
	prices, err := stream.Watch(ctx, shot, oneshot.QuoteParams{From: oneshot.GRAM, To: coin, Amount: amount}, stream.Options{
		// what the service refuses, and what was lost; without this function a last word would end the watch
		OnError: func(err *oneshot.Error, again time.Duration) {
			if again > 0 {
				fmt.Fprintln(out, err, "- again in", again)
			} else {
				fmt.Fprintln(out, err)
			}
		},
	})
	if err != nil { // (a trade that cannot be one: an amount of nothing)
		return err
	}
	defer prices.Close()
	for live := range prices.Quotes() {
		q := live.Quote
		fmt.Fprint(out, q.From.Text(q.AmountIn), " → ", q.To.Text(q.AmountOut))
		if dex, best := alone(live.Venues); best != nil {
			fmt.Fprint(out, "   (the best exchange alone: ", dex, " ", q.To.Text(best.AmountOut), ")")
		}
		fmt.Fprintln(out)
	}
	return prices.Err()
}

// alone finds what the best single exchange gives for the same trade.
func alone(v *oneshot.Venues) (dex oneshot.Dex, best *oneshot.VenueBest) {
	if v == nil {
		return "", nil
	}
	for _, line := range v.Venues {
		if line.Best != nil && (best == nil || line.Best.AmountOut.Int().Cmp(best.AmountOut.Int()) > 0) {
			dex, best = line.Dex, line.Best
		}
	}
	return dex, best
}
