//go:build go1.23

package oneshot

import (
	"fmt"
	"strings"
	"testing"
)

func TestAllTokens(t *testing.T) {
	s := serve(t, func(c call, _ int) reply {
		n := 0
		_, _ = fmt.Sscan(c.query.Get("cursor"), &n)
		if c.query.Get("limit") != "100" || c.query.Get("search") != "x" {
			return refuse(400, CodeInvalidRequest, nil, nil)
		}
		o := object{"tokens": []any{object{"symbol": fmt.Sprint("T", n)}, object{"symbol": fmt.Sprint("U", n)}}, "nextCursor": nil}
		if n < 2 {
			o["nextCursor"] = fmt.Sprint(n + 1)
		}
		return ok(o)
	})
	all := s.client().AllTokens(ctx, TokensParams{Search: "x"})
	for range 2 { // (from the beginning each time)
		var got []string
		for x, err := range all {
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, x.Symbol)
		}
		if strings.Join(got, " ") != "T0 U0 T1 U1 T2 U2" {
			t.Error(got)
		}
	}
	n := len(s.asked())
	for range all {
		break
	}
	if len(s.asked()) != n+1 {
		t.Error("a page nobody wants")
	}
	seen := 0
	for _, err := range s.client().AllTokens(ctx, TokensParams{Search: "y"}) {
		if seen++; codeOf(err) != CodeInvalidRequest {
			t.Error(err)
		}
	}
	if seen != 1 {
		t.Errorf("an error is told %d times", seen)
	}
}

func TestAllPools(t *testing.T) {
	s := serve(t, func(c call, _ int) reply {
		if c.query.Get("limit") != "1" || c.query.Get("dex") != "dedust" || c.query.Get("token") != testCoin {
			return refuse(400, CodeInvalidRequest, nil, nil)
		}
		if c.query.Get("cursor") == "" {
			return ok(object{"pools": []any{object{"dex": "a", "assets": []any{nil, testRaw}}}, "nextCursor": "n"})
		}
		return ok(object{"pools": []any{object{"dex": "b"}}, "nextCursor": nil})
	})
	got := ""
	for x, err := range s.client().AllPools(ctx, PoolsParams{Token: testCoin, Dex: DexDeDust, Limit: 1}) {
		if err != nil {
			t.Fatal(err)
		}
		got += string(x.Dex)
	}
	if got != "ab" {
		t.Error(got)
	}
}
