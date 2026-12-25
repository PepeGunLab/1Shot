package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	oneshot "github.com/pepegunlab/1shot/go"
)

// wallet belongs to nobody: what it signs goes nowhere. (The service on this machine tells the end by the amount.)
type wallet string

func (w wallet) Address() string { return string(w) }
func (wallet) MaxMessages() int  { return 255 }
func (wallet) Sign(context.Context, oneshot.Transaction) (oneshot.Signed, error) {
	return oneshot.Signed{}, nil
}

func TestOwnKey(t *testing.T) {
	var door struct{ URL, Key, Wallet, Coin string }
	if json.Unmarshal([]byte(os.Getenv("ONESHOT_DOOR")), &door) != nil {
		t.Skip("no service on this machine: ONESHOT_DOOR")
	}
	shot := oneshot.New(door.Key, oneshot.WithBaseURL(door.URL))
	for _, x := range []struct {
		answer, gram string
		code         oneshot.Code
		said         []string
	}{
		{"no\n", "10", oneshot.CodeDeclined, []string{"10 GRAM → 400 JURY, at least 396 JURY; impact 0.37 %, fee 0.01 GRAM", "swap? yes / no: "}},
		{"", "10.000000003", oneshot.CodeDeclined, []string{"careful: The check of this token says that it cannot be sold once it is bought."}},
		{"yes\n", "ten", oneshot.CodeInvalidRequest, nil},
		{"yes\n", "10", "", []string{"signing, the swap's id begins with t1.", "pending", "success abababab", "Done: 400 JURY."}}, // (one pool of DeDust is proven by arithmetic alone)
		{"yes\n", "10.000000009", "", []string{"Not signed in time, nothing was sent."}},
		{"yes\n", "10.000000008", "", []string{"refunded abababab", "The price went past the limit, so 10 GRAM went back to the wallet."}},
		{"yes\n", "10.000000002", "", []string{"partial abababab", "Part of the swap went through: ", " went back to the wallet."}},
	} {
		var out bytes.Buffer
		err := buy(context.Background(), shot, wallet(door.Wallet), nobody{}, door.Coin, x.gram, strings.NewReader(x.answer), &out)
		if x.code == "" && err != nil || x.code != "" && !errors.Is(err, x.code) {
			t.Errorf("%q: %v", x.answer, err)
		}
		for _, s := range x.said {
			if said := strings.ReplaceAll(out.String(), "\u00a0", " "); !strings.Contains(said, s) {
				t.Errorf("%q is not in\n%s", s, said)
			}
		}
	}
}

// nobody answers about the chain.
type nobody struct{ oneshot.Reads }

func (nobody) Account(context.Context, string) (*oneshot.Account, error) {
	return nil, oneshot.ErrUnread
}
func (nobody) WalletOf(context.Context, string, string) (string, error) {
	return "", oneshot.ErrUnread
}
