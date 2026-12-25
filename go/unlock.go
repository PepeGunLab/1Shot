package oneshot

import (
	"context"
	"net/http"
)

// UnlockParams say whose coins are to be unlocked. Token and who signs have to be there: a Wallet, or an Address with Sign, as in [SwapParams]. The rest is as there, too.
type UnlockParams struct {
	Token string // the coin that was bought on Blum's launchpad

	Wallet  Wallet
	Address string
	Sign    SignFunc

	Reads       Reads
	SkipVerify  bool
	OnStatus    func(*Track)
	OnSignError func(error)
}

// Unlock opens a wallet's coins from Blum's launchpad. They are locked in the wallet that bought them, and a sale of them answers wallet_locked, until their owner has said once, after the coin is listed, that they may
// leave it. This is that one word, the whole way: asked for, proven, signed, followed to its end. It costs what the network takes, and no fee.
//
// A nil Track, and no error, says that nothing was locked: nothing was signed, and the coins can be sold as they are. With a Track they can be sold when its Status is StatusSuccess; ask for a new quote then.
//
//	if errors.Is(err, oneshot.CodeWalletLocked) {
//		t, err := shot.Unlock(ctx, oneshot.UnlockParams{Token: coin, Wallet: mine})
//		if err != nil || t != nil && t.Status != oneshot.StatusSuccess { … }
//	}
//
// The errors are those of [Client.Swap]; what Sign failed with stands on the Track, SignError.
func (c *Client) Unlock(ctx context.Context, p UnlockParams) (*Track, error) {
	if err := whoSigns(p.Wallet, &p.Address, &p.Sign); err != nil {
		return nil, err
	}
	u, err := c.UnlockTransaction(ctx, p.Address, p.Token)
	if err != nil {
		return nil, err
	}
	if !u.Locked {
		return nil, nil
	}
	if u.Transaction == nil || u.TrackID == "" {
		return nil, &Error{Code: CodeBadResponse, Status: http.StatusOK, Message: "locked, and nothing to open it with"}
	}
	tx := *u.Transaction
	if !p.SkipVerify {
		v, err := VerifyUnlock(ctx, VerifyUnlockParams{Wallet: p.Address, Token: p.Token, Transaction: tx, Reads: p.Reads, Now: c.now()})
		if err != nil {
			return nil, err
		}
		tx = v.Transaction
	}
	t, late, err := c.finish(ctx, u.TrackID, tx, p.Sign, p.OnStatus, p.OnSignError)
	if err != nil {
		return nil, err
	}
	t.SignError = late
	return t, nil
}
