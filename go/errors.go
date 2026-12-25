package oneshot

import "time"

// Code says what went wrong, in one word. New ones may appear: treat one you do not know by [Error.Retryable] and [Error.Requote].
//
// A Code is an error by itself, so that it can be asked for:
//
//	if errors.Is(err, oneshot.CodePriceMoved) { … }
type Code string

// Error is the code's own word.
func (c Code) Error() string { return string(c) }

// What the API answers. (It has three more that this library gives it no cause for: method_not_allowed, payload_too_large, unsupported_media_type.)
const (
	CodeInvalidRequest     Code = "invalid_request"      // something in the request is not as it should be; Details["field"] names it
	CodeInvalidQuote       Code = "invalid_quote"        // that is no quote of the service's: ask for a new one
	CodeUnauthorized       Code = "unauthorized"         // no key where one is needed, or an unknown one
	CodeForbidden          Code = "forbidden"            // this key may not ask that, or the quote was made for another wallet or another key
	CodeNotFound           Code = "not_found"            // there is no such thing
	CodeQuoteMoved         Code = "quote_moved"          // the swap would give less than the quote's least amount, the fees changed, or the coin left its launchpad: ask for a new quote
	CodeQuoteExpired       Code = "quote_expired"        // the quote is over: ask for a new one
	CodeRiskNotAccepted    Code = "risk_not_accepted"    // a person has to accept a risk by its name first: Quote.MustAccept
	CodeUnsupportedPair    Code = "unsupported_pair"     // one of the two has to be GRAM, and not both
	CodeUnsupportedToken   Code = "unsupported_token"    // a coin that cannot be traded here; Reason says why
	CodeUnknownToken       Code = "unknown_token"        // there is no coin at this address
	CodeNoMarket           Code = "no_market"            // there is nothing to trade it in
	CodeNoRoute            Code = "no_route"             // it is traded, but no route can be built for this amount, with these options or in one transaction
	CodeTaxedToken         Code = "taxed_token"          // it takes a cut of transfers that cannot be counted exactly
	CodeAmountTooSmall     Code = "amount_too_small"     // less than makes sense; Details["minNano"] may name the least
	CodeAmountTooLarge     Code = "amount_too_large"     // more than the market gives, than the launchpad has sold, or than one wallet may buy there; Details["maxNano"] may name the most
	CodeInsufficientFunds  Code = "insufficient_funds"   // the wallet holds less than the swap needs, of GRAM or of the coin; Details has both numbers
	CodeWalletMessageLimit Code = "wallet_message_limit" // the wallet signs fewer messages at once than the swap needs
	CodeWalletLocked       Code = "wallet_locked"        // the coins were bought on Blum's launchpad, and their owner has not unlocked them yet: Client.Unlock first
	CodeRateLimited        Code = "rate_limited"         // too many requests: wait RetryAfter
	CodeInternal           Code = "internal"             // a mistake of the service
	CodeNotImplemented     Code = "not_implemented"      // the service does not do this yet
	CodeUnavailable        Code = "unavailable"          // not now: try again in a moment
)

// What this library says itself.
const (
	CodeNetworkError Code = "network_error" // no answer came: no connection, or none in time
	CodeBadResponse  Code = "bad_response"  // an answer that is not the API's, or the answer to another question
	CodeNotBuildable Code = "not_buildable" // the quote is only for showing: made without a wallet, or for a coin whose trades are not built yet
	CodeDeclined     Code = "declined"      // SwapParams.Confirm said no
	CodePriceMoved   Code = "price_moved"   // a new quote promises less than what was agreed to; Error.Quote is that quote
	CodeHighImpact   Code = "high_impact"   // the swap would move the price more than SwapParams.MaxImpactBps allows; Error.Quote is that quote
	CodeUnverified   Code = "unverified"    // the transaction could not be proven: no wallet has seen it
	CodeRejected     Code = "rejected"      // the wallet said no: nothing was sent. A Sign function may return this Code itself
	CodeSendFailed   Code = "send_failed"   // a wallet with a key of its own signed, and no server took the message for certain. Swap never gives it: it asks the chain, and SwapResult.SignError has it
	CodeTrackLost    Code = "track_lost"    // the end of a swap could not be learnt; Error.TrackID asks again
	CodeAborted      Code = "aborted"       // the context was cancelled or ran out; errors.Is(err, context.Canceled) says which
	CodeUnsafeKey    Code = "unsafe_key"    // a secret key in a browser (Go compiled to WebAssembly)
	CodeClosed       Code = "closed"        // a watch (package stream) that is over was asked for something
)

// Error is every error this library gives: what the API refused, and what the library noticed itself.
//
//	var e *oneshot.Error
//	if errors.As(err, &e) && e.Requote() { … }
type Error struct {
	Code Code
	// Reason says more, for some codes: "busy", "graduated", "fees-changed"… It is Details["reason"].
	Reason string
	// Status is the HTTP status; 0 when no answer came or the error is this library's own.
	Status  int
	Message string
	Details map[string]any
	// RequestID names this very request, for a question to the service.
	RequestID string
	// RetryAfter is how long the service asks to wait; 0 when it did not say.
	RetryAfter time.Duration
	// Err is the error behind this one, if there is one: of the network, of the context, of a wallet.
	Err error

	waitTold bool
}

// Error is one line for a log. There is no key and no wallet in it.
func (e *Error) Error() string {
	s := "oneshot: " + string(e.Code)
	if e.Reason != "" {
		s += " (" + e.Reason + ")"
	}
	if e.Message != "" && e.Message != string(e.Code) {
		s += ": " + e.Message
	}
	if e.RequestID != "" {
		s += " [" + e.RequestID + "]"
	}
	return s
}

// Unwrap gives Err.
func (e *Error) Unwrap() error { return e.Err }

// Is lets errors.Is ask for a [Code].
func (e *Error) Is(target error) bool {
	c, ok := target.(Code)
	return ok && c == e.Code
}

// Retryable: the same request may work in a moment. The library has already asked again by itself, see [WithRetries].
func (e *Error) Retryable() bool {
	return !e.Requote() && (e.Code == CodeRateLimited || e.Code == CodeUnavailable || e.Code == CodeNetworkError)
}

// Requote: a new quote helps, and the same request again does not.
func (e *Error) Requote() bool {
	switch e.Code {
	case CodeQuoteMoved, CodeQuoteExpired, CodeInvalidQuote, CodePriceMoved:
		return true
	case CodeUnavailable:
		return e.Reason == "build-check" // (the build did not pass the service's own last check)
	}
	return false
}

// Quote is the quote an error of [Client.Swap] is about (price_moved: the new one), nil for all others.
func (e *Error) Quote() *Quote {
	q, _ := e.Details["quote"].(*Quote)
	return q
}

// TrackID is there when the wallet was asked before the error came: the swap may have gone out. Go on with [Client.Wait] then, and never swap again before you know. When it is "", nothing was sent.
func (e *Error) TrackID() string {
	id, _ := e.Details["trackId"].(string)
	return id
}

// with is the same error, with the swap it is about.
func (e *Error) with(trackID string) *Error {
	x := *e
	x.Details = map[string]any{}
	for k, v := range e.Details {
		x.Details[k] = v
	}
	x.Details["trackId"] = trackID
	return &x
}
