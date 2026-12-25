package check

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"math/big"
	"sync"

	"github.com/pepegunlab/1shot/go/internal/cell"
)

// What is known beforehand: the exchanges' own contracts, the codes their pools run, the coins a route may go through, what the work costs. The libraries for other languages carry the very same file.
//
//go:embed constants.json
var constantsFile []byte

var known = sync.OnceValue(func() *constants {
	k := new(constants)
	if err := json.Unmarshal(constantsFile, k); err != nil {
		panic(fmt.Sprintf("check: constants.json: %v", err))
	}
	for i := range k.Tonco {
		k.Tonco[i].place = i
	}
	for i := range k.StonfiRouters {
		k.StonfiRouters[i].place = i
	}
	return k
})

type constants struct {
	// More GRAM than this on top of a part is no gas; a route through two routers of STON.fi may take MaxGasTwo.
	MaxGas    int64 `json:"maxGas,string"`
	MaxGasTwo int64 `json:"maxGasTwo,string"`
	// Carry is what the exchanges' work needs, in thousandths of a GRAM, by kind of market: on top of the amount of a purchase, and handed on with the coins of a sale. Three quarters of it have to be there. With that
	// much a swap either goes through or comes back; with a tenth or a fifth of it the coins can arrive at an exchange that cannot act on them, and stay there.
	Carry map[string]carry `json:"carry"`
	// CarryCurves is the same for the routers of STON.fi with other formulas, by their places in StonfiRouters: they work longer.
	CarryCurves map[int]carry `json:"carryCurves"`
	// CarryOn is what the first router of a route through two hands to the second, out of the same GRAM.
	CarryOn int64 `json:"carryOn"`
	// More than MaxNote sent along with a coin's notice to the wallet is none.
	MaxNote int64 `json:"maxNote,string"`
	// ApartBps is how far the parts of a swap may ask for less than their shares, all of them together, in hundredths of a per cent of the whole; as far as Ask.ImpactBps when that is more.
	ApartBps int64 `json:"apartBps"`
	// A request lives at most MaxLifeS seconds, and ends DeadlineMarginS before the messages' own deadlines.
	MaxLifeS        int64 `json:"maxLifeS"`
	DeadlineMarginS int64 `json:"deadlineMarginS"`

	DedustFactory string   `json:"dedustFactory"`
	DedustInit    code     `json:"dedustInit"`
	CoffeeFactory string   `json:"coffeeFactory"`
	CoffeeInit    code     `json:"coffeeInit"`
	Tonco         []router `json:"tonco"`
	StonfiRouters []router `json:"stonfiRouters"`

	// CpmmCodes are what a constant-product pool of DeDust runs, CpmmControllers the accounts that may change one.
	CpmmCodes       set `json:"cpmmCodes"`
	CpmmControllers set `json:"cpmmControllers"`

	MoonFactory string `json:"moonFactory"`
	MoonCode    string `json:"moonCode"`
	// moon.cx's pools of ranges. Of the two generations of a range only the one whose swaps carry a least amount; a range stands where the code it was born with put it.
	RangeFactory string   `json:"rangeFactory"`
	RangePool    code     `json:"rangePool"`
	RangeCode    string   `json:"rangeCode"`
	RangeSteps   []uint64 `json:"rangeSteps"`
	RangeBorn    []code   `json:"rangeBorn"`

	BidaskDLMM  string `json:"bidaskDlmm"`
	BidaskDAMM  string `json:"bidaskDamm"`
	BidaskAdmin string `json:"bidaskAdmin"`

	// Hubs are the coins a route may go through, each with its pinned pools against GRAM. A route that stops halfway leaves that coin in the wallet: it has to be a real one.
	Hubs hubs `json:"hubs"`
	// SfHubRouter is STON.fi's router with the pinned pool on it; SfPool the code of its constant-product pools, SfLp the two codes their first state names.
	SfHubRouter string `json:"sfHubRouter"`
	SfPool      code   `json:"sfPool"`
	SfLp        []code `json:"sfLp"`

	// Launchpads whose coins trade with their own contract until they have a pool, by the code of that contract. StonksCodes says true where the least amount of a sale is held against its price before the
	// launchpad's own share.
	X1000Codes      set             `json:"x1000Codes"`
	StonksCodes     map[string]bool `json:"stonksCodes"`
	StonksFeeBps    int64           `json:"stonksFeeBps"`
	StonksFactories []string        `json:"stonksFactories"`

	// moon.cx: the codes of its coins, the one factory they come from, the code of their wallets. The Work of a launchpad is what its contract keeps of a purchase for its work, before it counts the rest.
	MoonCurves   set    `json:"moonCurves"`
	MoonLauncher string `json:"moonLauncher"`
	MoonWallet   string `json:"moonWallet"`
	MoonWork     int64  `json:"moonWork,string"`

	// Blum: the codes of its coins, their wallets' code, its two deployers, its purse, and where a coin of its goes to from there (STON.fi's routers, each with its GRAM wallet).
	BlumCodes     set               `json:"blumCodes"`
	BlumWallet    string            `json:"blumWallet"`
	BlumWork      int64             `json:"blumWork,string"`
	BlumPurse     string            `json:"blumPurse"`
	BlumDeployers set               `json:"blumDeployers"`
	BlumLists     map[string]string `json:"blumLists"`
	// Its first coins have another contract and other wallets. They are not traded with their contract here, but their holders have the same lock on their coins. UnlockGas goes along with the word that opens it.
	BlumFirst       string `json:"blumFirst"`
	BlumFirstWallet string `json:"blumFirstWallet"`
	UnlockGas       int64  `json:"unlockGas,string"`

	// Two launchpads sell a coin through a contract beside it. TopBlast V2: the codes of its curves, each with the one launcher that makes them. Meridian: the code of its curves, its one factory, the code of its
	// coins.
	TB2Codes        map[string]string `json:"tb2Codes"`
	TB2Work         int64             `json:"tb2Work,string"`
	MeridianCode    string            `json:"meridianCode"`
	MeridianFactory string            `json:"meridianFactory"`
	MeridianCoin    string            `json:"meridianCoin"`
}

// How far a route's first step may stay behind the pinned pool's own price, beyond the slippage (basis points).
const stepTolerance = 300

// supplies: how many coins a launch is born with. Those burnt since are missing from its count.
var supplies = []*big.Int{ten(17), ten(18), ten(19)}

func ten(n int64) *big.Int { return new(big.Int).Exp(big.NewInt(10), big.NewInt(n), nil) }

type carry struct{ buy, sale int64 }

func (c *carry) UnmarshalJSON(b []byte) error { return json.Unmarshal(b, &[]any{&c.buy, &c.sale}) }

func enough(nano *big.Int, thousandths int64) bool {
	return times(nano, 4).Cmp(big.NewInt(thousandths*3_000_000)) >= 0
}

// code is a contract's code known by its hash and depth.
type code struct{ *cell.Cell }

func (c *code) UnmarshalJSON(b []byte) (err error) {
	defer cell.Catch(&err)
	var hash string
	var depth int
	if err := json.Unmarshal(b, &[]any{&hash, &depth}); err != nil {
		return err
	}
	c.Cell = cell.Known(hash, depth)
	return nil
}

// router is an exchange's contract that takes swaps, and its own wallet of wrapped GRAM.
type router struct {
	address, gram, venue string
	place                int
}

func (r *router) UnmarshalJSON(b []byte) error {
	var kind any // STON.fi: whether it is the first one, which speaks an older language; TONCO: the venue itself
	if err := json.Unmarshal(b, &[]any{&r.address, &r.gram, &kind}); err != nil {
		return err
	}
	switch k := kind.(type) {
	case string:
		r.venue = k
	case bool:
		if r.venue = "stonfi-v2"; k {
			r.venue = "stonfi-v1"
		}
	}
	return nil
}

type set map[string]bool

func (s *set) UnmarshalJSON(b []byte) error {
	var l []string
	if err := json.Unmarshal(b, &l); err != nil {
		return err
	}
	*s = make(set, len(l))
	for _, x := range l {
		(*s)[x] = true
	}
	return nil
}

// The kinds of pool a route may go through: DeDust's older ones, its constant-product ones, STON.fi's.
const (
	hubDeDust = "dd"
	hubCPMM   = "cpmm"
	hubSTONfi = "sf"
)

// hubs are in the order they are written in: the first that fits is taken.
type hubs []struct {
	coin  string
	pools [][2]string // kind, address
}

func (h *hubs) UnmarshalJSON(b []byte) error {
	d := json.NewDecoder(bytes.NewReader(b))
	if _, err := d.Token(); err != nil {
		return err
	}
	for d.More() {
		coin, err := d.Token()
		if err != nil {
			return err
		}
		var pools [][2]string
		if err := d.Decode(&pools); err != nil {
			return err
		}
		*h = append(*h, struct {
			coin  string
			pools [][2]string
		}{coin.(string), pools})
	}
	return nil
}
