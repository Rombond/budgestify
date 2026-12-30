package connector

import (
	"context"
	"net/url"
	"slices"
	"sync"
)

// FakeRedirect is an in-memory RedirectLinker over a Fake's Items: its banks are the Items, and its bank page sends the
// browser straight back. Like a European provider, it gives a new Item id and access token at every login, keeps the
// accounts' ids, and lists transactions instead of telling changes.
type FakeRedirect struct {
	bank    *Fake // unexported: its capabilities are not FakeRedirect's
	mu      sync.Mutex
	country string
	banks   []Bank            // ID: the Item's id
	logins  map[string]string // code → Item id
	tokens  map[string]string // access token → Item id
	// Removed records the access tokens revoked.
	Removed []string
}

// NewFakeRedirect offers items of f, as banks of country.
func NewFakeRedirect(f *Fake, country string, banks ...Bank) *FakeRedirect {
	return &FakeRedirect{bank: f, country: country, banks: banks, logins: map[string]string{}, tokens: map[string]string{}}
}

func (f *FakeRedirect) access(token string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id, ok := f.tokens[token]
	if !ok {
		return "", ErrItemGone
	}
	return "access-" + id, nil
}

// Banks implements RedirectLinker.
func (f *FakeRedirect) Banks(_ context.Context, country string) ([]Bank, error) {
	if country != f.country {
		return nil, nil
	}
	return slices.Clone(f.banks), nil
}

// StartLogin implements RedirectLinker.
func (f *FakeRedirect) StartLogin(_ context.Context, r LoginRequest) (Login, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.ContainsFunc(f.banks, func(b Bank) bool { return b.ID == r.BankID }) {
		return Login{}, &Error{Code: "UNKNOWN_BANK"}
	}
	code := "code-" + r.State
	f.logins[code] = r.BankID
	q := url.Values{"state": {r.State}, "code": {code}}
	return Login{URL: r.ReturnURL + "?" + q.Encode(), Token: code}, nil
}

// FinishLogin implements RedirectLinker.
func (f *FakeRedirect) FinishLogin(_ context.Context, token string, query url.Values) (Item, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if query.Get("error") != "" {
		return Item{}, ErrLoginCancelled
	}
	id, ok := f.logins[query.Get("code")]
	if !ok || query.Get("code") != token {
		return Item{}, ErrBadPublicToken
	}
	delete(f.logins, token)
	session := "session-" + token
	f.tokens[session] = id
	return Item{ID: session, AccessToken: session}, nil
}

// Accounts implements Connector.
func (f *FakeRedirect) Accounts(ctx context.Context, accessToken string) (Accounts, error) {
	tok, err := f.access(accessToken)
	if err != nil {
		return Accounts{}, err
	}
	return f.bank.Accounts(ctx, tok)
}

// Sync implements Connector: every added transaction, each time.
func (f *FakeRedirect) Sync(ctx context.Context, accessToken, _ string, skip []string) (SyncPage, error) {
	tok, err := f.access(accessToken)
	if err != nil {
		return SyncPage{}, err
	}
	out := SyncPage{NextCursor: "read", HistoryComplete: true}
	for cursor, more := "", true; more; {
		p, err := f.bank.Sync(ctx, tok, cursor, skip)
		if err != nil {
			return SyncPage{}, err
		}
		out.Listed = append(out.Listed, p.Added...)
		cursor, more = p.NextCursor, p.HasMore
	}
	return out, nil
}

// Remove implements Connector.
func (f *FakeRedirect) Remove(_ context.Context, accessToken string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.tokens[accessToken]; !ok {
		return ErrItemGone
	}
	delete(f.tokens, accessToken)
	f.Removed = append(f.Removed, accessToken)
	return nil
}

var (
	_ Connector      = (*FakeRedirect)(nil)
	_ RedirectLinker = (*FakeRedirect)(nil)
)
