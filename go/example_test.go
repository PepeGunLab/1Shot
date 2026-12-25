package oneshot_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	oneshot "github.com/pepegunlab/1shot/go"
	"github.com/pepegunlab/1shot/go/words"
)

const (
	coin   = "EQBlqsm144Dq6SjbPI4jjZvA1hqTIP3CvHovbIfW_t-SCALE"
	wallet = "UQDqznaliVabBlVw0_nrPIK67H0tqUr3mrEK47vrcUHG8F19"
)

var ctx = context.Background()

// demo brings the examples to a made-up service, so that they run here. Without it they ask the real one.
var demo = func() oneshot.Option {
	type object = map[string]any
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gram, dust := object{"asset": "native", "symbol": "GRAM", "decimals": 9}, object{"asset": "0:65aac9b5e380eae928db3c8e238d9bc0d61a9320fdc2bc7a2f6c87d6fedf9208", "symbol": "DUST", "decimals": 9}
		answer := object{
			"quoteId": "q", "expiresAt": time.Now().Unix() + 30, "side": "buy", "wallet": "0:eace76a589569b065570d3f9eb3c82baec7d2da94af79ab10ae3bbeb7141c6f0", "from": gram, "to": dust, "amountIn": r.URL.Query().Get("amount"), "amountOut": "4123456789012", "minAmountOut": "4082222221121",
			"slippageBps": 100, "priceImpactBps": 37, "fees": object{"platformFeeNano": "10000000", "partnerFeeNano": "0"}, "route": object{"kind": "split", "legs": []any{object{"dex": "stonfi", "venue": "stonfi-v2"}, object{"dex": "dedust", "venue": "dedust-v2"}}},
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/quote") && r.URL.Query().Get("amount") == "1":
			w.WriteHeader(422)
			answer = object{"error": object{"code": "amount_too_small", "message": "this amount is too small", "requestId": "r_8f1c2d", "details": object{"reason": "minimum", "minNano": "10000000"}}}
		case strings.HasSuffix(r.URL.Path, "/build"):
			answer["trackId"], answer["wallet"], answer["amountIn"] = "t", object{"address": answer["wallet"]}, "10000000000"
			answer["transaction"] = object{"validUntil": time.Now().Unix() + 120, "network": "-239", "messages": []any{object{"address": "EQ…", "amount": "10250000000"}}}
		case strings.HasSuffix(r.URL.Path, "/track"):
			answer = object{"status": "success", "final": true, "txHash": strings.Repeat("ab", 32), "received": []any{object{"asset": dust["asset"], "symbol": "DUST", "decimals": 9, "amount": "4123456789012", "exact": true}}}
		case strings.HasSuffix(r.URL.Path, "/tokens"):
			answer = object{"tokens": []any{object{"symbol": "DUST", "friendly": coin, "poolCount": 7}, object{"symbol": "DUST2", "friendly": "EQ…", "poolCount": 1}}}
		case strings.Contains(r.URL.Path, "/tokens/"):
			answer = object{"decimals": 9}
		}
		_ = json.NewEncoder(w).Encode(answer)
	}))
	return oneshot.WithBaseURL(s.URL)
}()

// The best way for 10 GRAM into a coin.
func ExampleClient_Quote() {
	shot := oneshot.New("p1s_sk_…", demo)

	q, err := shot.Quote(ctx, oneshot.QuoteParams{From: oneshot.GRAM, To: coin, Amount: oneshot.MustParseGram("10"), Wallet: wallet})
	if err != nil {
		panic(err)
	}
	fmt.Println(q.From.Text(q.AmountIn), "→", q.To.Text(q.AmountOut, 4))
	fmt.Println("at least", q.To.Text(q.MinAmountOut, 4))
	for _, l := range q.Route.Legs {
		fmt.Println("through", l.Venue)
	}
	// Output:
	// 10 GRAM → 4 123.4567 DUST
	// at least 4 082.2222 DUST
	// through stonfi-v2
	// through dedust-v2
}

// A swap whose wallet belongs to somebody else: the person sees the price, the wallet signs far away.
func ExampleClient_Swap() {
	shot := oneshot.New("p1s_sk_…", demo)

	res, err := shot.Swap(ctx, oneshot.SwapParams{
		From: oneshot.GRAM, To: coin, Amount: oneshot.MustParseGram("10"),
		Address: wallet,
		Sign: func(ctx context.Context, tx oneshot.Transaction) (oneshot.Signed, error) {
			request, _ := json.Marshal(tx) // what TonConnect's sendTransaction takes
			fmt.Println("to the wallet:", len(request) > 0)
			return oneshot.Signed{BOC: "te6…"}, nil // what the wallet gave back
		},
		Confirm: func(ctx context.Context, q, before *oneshot.Quote) (bool, []string) {
			fmt.Println("at least", q.To.Text(q.MinAmountOut, 2))
			for _, s := range words.Explain(q, "en", before) { // every risk, and what has changed since the quote before
				fmt.Println("careful:", s)
			}
			return true, nil // with risks in q.MustAccept: the ones the person has accepted
		},
		SkipVerify: true, // (the made-up service has no real transaction: never do this)
	})
	if err != nil {
		panic(err)
	}
	fmt.Println(words.Explain(res, "en")[0]) // how it ended, whatever that is. (Look before you take the first of what arrived: a refund brings nothing)
	// Output:
	// at least 4 082.22 DUST
	// to the wallet: true
	// Done: 4 123.45 DUST.
}

// Every error says what happened by its code.
func ExampleError() {
	shot := oneshot.New("p1s_sk_…", demo)

	_, err := shot.Quote(ctx, oneshot.QuoteParams{From: oneshot.GRAM, To: coin, Amount: "1"})
	fmt.Println(err)
	if errors.Is(err, oneshot.CodeAmountTooSmall) {
		var e *oneshot.Error
		errors.As(err, &e)
		fmt.Println("the least is", e.Details["minNano"], "nano")
	}
	// Output:
	// oneshot: amount_too_small (minimum): this amount is too small [r_8f1c2d]
	// the least is 10000000 nano
}

func ExampleParseUnits() {
	amount, _ := oneshot.ParseUnits("12.5", oneshot.GramDecimals)
	fmt.Println(amount)
	_, err := oneshot.ParseUnits("1.0000001", 6)
	fmt.Println(err)
	// Output:
	// 12500000000
	// oneshot: invalid_request: "1.0000001" has more than 6 decimals
}

func ExampleFormatUnits() {
	fmt.Println(oneshot.FormatUnits("4123456789012", 9))
	fmt.Println(oneshot.FormatUnits("4123456789012", 9, 2))
	// Output:
	// 4123.456789012
	// 4123.45
}

// The same way step by step, with a screen of one's own between the steps.
func ExampleVerify() {
	shot := oneshot.New("p1s_sk_…", demo)

	quote, err := shot.Quote(ctx, oneshot.QuoteParams{From: oneshot.GRAM, To: coin, Amount: oneshot.MustParseGram("10"), Wallet: wallet})
	if err != nil {
		panic(err)
	}
	build, err := shot.Build(ctx, quote, oneshot.BuildParams{})
	if err != nil {
		panic(err)
	}
	proof, err := oneshot.Verify(ctx, oneshot.VerifyParams{Quote: quote, Build: build})
	if err != nil {
		fmt.Println("not signed:", errors.Is(err, oneshot.CodeUnverified)) // (the made-up service's transaction is none)
		return
	}
	_ = proof.Transaction // this one is for the wallet; then shot.Wait(ctx, build.TrackID, …)
	// Output:
	// not signed: true
}
