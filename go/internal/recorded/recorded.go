// Package recorded reads the builds that judge the check of a transaction in every language's library: real ones with every answer of the chain, and altered ones. Only tests use it.
package recorded

import (
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
)

// Builds is the whole record. Unlocks are the same of the one word that opens a wallet with coins from Blum's launchpad.
type Builds struct {
	Codes   map[string]string `json:"codes"`
	Cases   []Case            `json:"cases"`
	Unlocks []Case            `json:"unlocks"`
	// Quotes are other numbers in the quote of the case of that name, and messages that do exactly what these numbers say. With a Why it has to be refused all the same, without one it has to pass.
	Quotes []struct {
		Name    string                     `json:"name"`
		Case    string                     `json:"case"`
		Quote   map[string]json.RawMessage `json:"quote"`
		Request json.RawMessage            `json:"request"`
		Why     string                     `json:"why"`
	} `json:"quotes"`
}

// Case is one real build with everything around it.
type Case struct {
	Name string `json:"name"`
	Ask  struct {
		Side        string `json:"side"`
		Wallet      string `json:"wallet"`
		Master      string `json:"master"`
		AmountIn    string `json:"amountIn"`
		MinOut      string `json:"minOut"`
		CutBps      int64  `json:"cutBps"`
		SlippageBps int64  `json:"slippageBps"`
		Fees        []struct {
			To   string `json:"to"`
			Nano string `json:"nano"`
		} `json:"fees"`
		MaxMessages int   `json:"maxMessages"`
		Now         int64 `json:"now"`
	} `json:"ask"`
	// Quote is what the person was shown, on a sale after the fees.
	Quote struct {
		AmountOut    string `json:"amountOut"`
		MinAmountOut string `json:"minAmountOut"`
	} `json:"quote"`
	Request json.RawMessage `json:"request"`
	Reads   struct {
		Accounts map[string]*struct {
			Code    string `json:"code"`
			Data    string `json:"data"`
			Balance string `json:"balance"`
		} `json:"accounts"`
		Wallets map[string]*string `json:"wallets"`
		Held    map[string]string  `json:"held"`
	} `json:"reads"`
	Expect struct {
		Legs []struct {
			Exchange string `json:"exchange"`
			Venue    string `json:"venue"`
			Pool     string `json:"pool"`
			Hub      string `json:"hub"`
			AmountIn string `json:"amountIn"`
			Min      string `json:"min"`
			GasNano  string `json:"gasNano"`
			QueryID  string `json:"queryId"`
			Deadline uint64 `json:"deadline"`
		} `json:"legs"`
		GasNano  string   `json:"gasNano"`
		Accounts []string `json:"accounts"`
		// of an unlock
		At      string `json:"at"`
		QueryID string `json:"queryId"`
	} `json:"expect"`
	Altered []struct {
		Name    string          `json:"name"`
		Request json.RawMessage `json:"request"`
		Why     string          `json:"why"`
		// how far the person was told that the trade moves the price
		ImpactBps int64 `json:"impactBps"`
		// of an unlock: asked for somebody else, and answers about wallets that differ from the honest ones
		Ask struct {
			Wallet string `json:"wallet"`
			Master string `json:"master"`
		} `json:"ask"`
		Wallets map[string]string `json:"wallets"`
	} `json:"altered"`
	// Also: these have to pass for a person who was told of exactly this impact.
	Also []struct {
		Name      string          `json:"name"`
		Request   json.RawMessage `json:"request"`
		ImpactBps int64           `json:"impactBps"`
	} `json:"also"`

	codes map[string]string
}

// Load reads the record. It lives beside the libraries, not in this module: above says how many directories up from the caller's own.
func Load(above ...string) (*Builds, error) {
	f, err := os.Open(filepath.Join(append(above, "vectors", "verify.json.gz")...))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	b := new(Builds)
	if err := json.NewDecoder(z).Decode(b); err != nil {
		return nil, err
	}
	for i := range b.Cases {
		b.Cases[i].codes = b.Codes
	}
	for i := range b.Unlocks {
		b.Unlocks[i].codes = b.Codes
	}
	return b, nil
}

// ErrOutside: a question the record has no answer to. The check asks none when it does what it should.
var ErrOutside = errors.New("not in the record")

// Account is a contract as it was: its code and data as bags of cells, its GRAM.
type Account struct {
	Code, Data []byte
	Balance    *big.Int
}

// Account gives an account, nil when there is none.
func (c *Case) Account(address string) (*Account, error) {
	x, ok := c.Reads.Accounts[address]
	if !ok {
		return nil, fmt.Errorf("%w: account %s", ErrOutside, address)
	}
	if x == nil {
		return nil, nil
	}
	code, err := base64.StdEncoding.DecodeString(c.codes[x.Code])
	if err != nil {
		return nil, err
	}
	data, err := base64.StdEncoding.DecodeString(x.Data)
	a := &Account{Code: code, Data: data}
	if x.Balance != "" {
		a.Balance = Number(x.Balance)
	}
	return a, err
}

// WalletOf gives the coin's word on an owner's wallet, "" for none.
func (c *Case) WalletOf(master, owner string) (string, error) {
	x, ok := c.Reads.Wallets[master+"|"+owner]
	if !ok {
		return "", fmt.Errorf("%w: the wallet of %s at %s", ErrOutside, owner, master)
	}
	if x == nil {
		return "", nil
	}
	return *x, nil
}

// Held gives what a wallet holds.
func (c *Case) Held(wallet string) (*big.Int, error) {
	x, ok := c.Reads.Held[wallet]
	if !ok {
		return nil, fmt.Errorf("%w: what %s holds", ErrOutside, wallet)
	}
	return Number(x), nil
}

// Number reads a whole number that is known to be one.
func Number(s string) *big.Int {
	n, ok := new(big.Int).SetString(s, 10)
	if !ok {
		panic("no number: " + s)
	}
	return n
}
