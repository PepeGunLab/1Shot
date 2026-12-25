//go:build go1.23

package oneshot

import (
	"context"
	"iter"
)

// AllTokens gives every coin that fits, page after page, for a range loop (Go 1.23 and newer):
//
//	for t, err := range shot.AllTokens(ctx, oneshot.TokensParams{Search: "pepe"}) {
//		if err != nil {
//			return err
//		}
//		fmt.Println(t.Symbol, t.Friendly)
//	}
//
// An error is the last thing it gives.
func (c *Client) AllTokens(ctx context.Context, p TokensParams) iter.Seq2[Token, error] {
	return pages(p.Limit, p.Cursor, func(limit int, cursor string) ([]Token, string, error) {
		x, err := c.Tokens(ctx, TokensParams{Search: p.Search, Limit: limit, Cursor: cursor})
		if err != nil {
			return nil, "", err
		}
		return x.Tokens, x.NextCursor, nil
	})
}

// AllPools gives every pool that fits, page after page, as [Client.AllTokens] does the coins.
func (c *Client) AllPools(ctx context.Context, p PoolsParams) iter.Seq2[Pool, error] {
	return pages(p.Limit, p.Cursor, func(limit int, cursor string) ([]Pool, string, error) {
		x, err := c.Pools(ctx, PoolsParams{Token: p.Token, Dex: p.Dex, Limit: limit, Cursor: cursor})
		if err != nil {
			return nil, "", err
		}
		return x.Pools, x.NextCursor, nil
	})
}

func pages[T any](limit int, from string, ask func(limit int, cursor string) ([]T, string, error)) iter.Seq2[T, error] {
	if limit == 0 {
		limit = 100
	}
	return func(yield func(T, error) bool) {
		for cursor := from; ; {
			list, next, err := ask(limit, cursor)
			if err != nil {
				var none T
				yield(none, err)
				return
			}
			for _, x := range list {
				if !yield(x, nil) {
					return
				}
			}
			if next == "" {
				return
			}
			cursor = next
		}
	}
}
