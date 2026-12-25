//go:build go1.23

package oneshot_test

import (
	"fmt"

	oneshot "github.com/pepegunlab/1shot/go"
)

func ExampleClient_AllTokens() {
	shot := oneshot.New("p1s_sk_…", demo)

	for t, err := range shot.AllTokens(ctx, oneshot.TokensParams{Search: "dust"}) {
		if err != nil {
			panic(err)
		}
		fmt.Println(t.Symbol, t.PoolCount)
	}
	// Output:
	// DUST 7
	// DUST2 1
}
