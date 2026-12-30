package connector

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Fake is an in-memory Connector for tests: Items are declared with AddItem, their transaction changes queued
// with Change, failures injected with Fail. Its access token for an Item is "access-" + item id.
type Fake struct {
	mu       sync.Mutex
	PageSize int // changes per Sync page (default 2, so tests page)
	items    map[string]*fakeItem
	public   map[string]string // public token → item id
	// Calls records LinkToken (and update mode) requests, Removed the removed items.
	LinkTokens []string
	LinkOpts   []LinkOptions
	Removed    []string
	// HoldingsCalls counts Holdings requests (tests assert it is bounded).
	HoldingsCalls int
	linkFail      error
	hosted        map[string]HostedResult
}

type fakeItem struct {
	institution string
	accounts    []Account
	log         []change
	fail        error
	gone        bool
	// historyPending: the provider is still loading older history (HistoryComplete false on every page).
	historyPending bool
	// Investments: consent is whether the Item may be asked for holdings; holdings the current snapshot;
	// holdingsFail an error only Holdings returns; unsupported an institution without investments data.
	consent      bool
	unsupported  bool
	holdings     HoldingsSnapshot
	holdingsFail error
	movements    []Movement
}

type change struct {
	kind string // added | modified | removed
	tx   Transaction
}

// NewFake is an empty Fake.
func NewFake() *Fake {
	return &Fake{PageSize: 2, items: map[string]*fakeItem{}, public: map[string]string{}}
}

// AddItem declares a bank login reachable by publicToken.
func (f *Fake) AddItem(publicToken, itemID, institution string, accounts ...Account) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items[itemID] = &fakeItem{institution: institution, accounts: accounts}
	f.public[publicToken] = itemID
}

// AddAccount adds an account to an Item (a new card at the bank).
func (f *Fake) AddAccount(itemID string, a Account) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items[itemID].accounts = append(f.items[itemID].accounts, a)
}

// SetBalance changes the balance an Item's account reports (nil: none), as the bank would between two syncs.
func (f *Fake) SetBalance(itemID, accountID string, b *Balance) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.items[itemID].accounts {
		if f.items[itemID].accounts[i].ID == accountID {
			f.items[itemID].accounts[i].Balance = b
		}
	}
}

// SetHistoryPending makes the Item report its history as still loading (true) or complete (false, the default).
func (f *Fake) SetHistoryPending(itemID string, pending bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items[itemID].historyPending = pending
}

// Added, Modified and Removed queue changes for an Item's next Sync.
func (f *Fake) Added(itemID string, txs ...Transaction)    { f.queue(itemID, "added", txs) }
func (f *Fake) Modified(itemID string, txs ...Transaction) { f.queue(itemID, "modified", txs) }
func (f *Fake) RemovedTx(itemID string, ids ...string) {
	var txs []Transaction
	for _, id := range ids {
		txs = append(txs, Transaction{ID: id})
	}
	f.queue(itemID, "removed", txs)
}

func (f *Fake) queue(itemID, kind string, txs []Transaction) {
	f.mu.Lock()
	defer f.mu.Unlock()
	it := f.items[itemID]
	for _, tx := range txs {
		it.log = append(it.log, change{kind: kind, tx: tx})
	}
}

// Replace rewrites the queued changes of the transaction tx.ID in place, as if the provider now reported it
// differently (more details) for its history: later syncs from the start, and only those, see the new version.
func (f *Fake) Replace(itemID string, tx Transaction) {
	f.mu.Lock()
	defer f.mu.Unlock()
	log := f.items[itemID].log
	for i := range log {
		if log[i].tx.ID == tx.ID {
			log[i].tx = tx
		}
	}
}

// Fail makes every call on the Item return err (nil clears it).
func (f *Fake) Fail(itemID string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items[itemID].fail = err
}

func (f *Fake) item(accessToken string) (*fakeItem, error) {
	id, ok := strings.CutPrefix(accessToken, "access-")
	it := f.items[id]
	if !ok || it == nil || it.gone {
		return nil, ErrItemGone
	}
	return it, it.fail
}

// LinkToken implements Connector.
func (f *Fake) LinkToken(_ context.Context, userID, accessToken string, o LinkOptions) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.linkFail != nil {
		return "", f.linkFail
	}
	if accessToken != "" {
		if _, err := f.item(accessToken); err != nil && !errors.Is(err, ErrLoginRequired) {
			return "", err
		}
	}
	tok := fmt.Sprintf("link-%d-%s", len(f.LinkTokens), userID)
	if accessToken != "" {
		tok += "-update"
	}
	f.LinkTokens = append(f.LinkTokens, tok)
	f.LinkOpts = append(f.LinkOpts, o)
	return tok, nil
}

// HostedLink implements Connector; FinishHosted decides its outcome.
func (f *Fake) HostedLink(ctx context.Context, userID, accessToken string, o LinkOptions) (HostedLink, error) {
	tok, err := f.LinkToken(ctx, userID, accessToken, o)
	return HostedLink{Token: tok, URL: "https://bank.invalid/" + tok}, err
}

// FinishHosted ends a hosted flow, with the public tokens it made.
func (f *Fake) FinishHosted(token string, publicTokens ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.hosted == nil {
		f.hosted = map[string]HostedResult{}
	}
	f.hosted[token] = HostedResult{Finished: true, PublicTokens: publicTokens}
}

// HostedResult implements Connector.
func (f *Fake) HostedResult(_ context.Context, token string) (HostedResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hosted[token], nil
}

// FailLinkToken makes LinkToken return err (nil clears it).
func (f *Fake) FailLinkToken(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.linkFail = err
}

// GrantInvestments gives the Item its Investments consent (as finishing an update-mode link would).
func (f *Fake) GrantInvestments(itemID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items[itemID].consent = true
}

// SetHoldings sets the Item's Holdings snapshot; accountIDs are the accounts it answers for.
func (f *Fake) SetHoldings(itemID string, accountIDs []string, hs ...Holding) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items[itemID].holdings = HoldingsSnapshot{AccountIDs: accountIDs, Holdings: hs}
}

// NoInvestments makes the Item's institution report PRODUCTS_NOT_SUPPORTED.
func (f *Fake) NoInvestments(itemID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items[itemID].unsupported = true
}

// FailHoldings makes only Holdings fail on the Item (nil clears it).
func (f *Fake) FailHoldings(itemID string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items[itemID].holdingsFail = err
}

// Holdings implements Connector.
func (f *Fake) Holdings(_ context.Context, accessToken string, accountIDs []string) (HoldingsSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.HoldingsCalls++
	it, err := f.item(accessToken)
	switch {
	case err != nil:
		return HoldingsSnapshot{}, err
	case it.unsupported:
		return HoldingsSnapshot{}, ErrProductsNotSupported
	case !it.consent:
		return HoldingsSnapshot{}, ErrConsentRequired
	case it.holdingsFail != nil:
		return HoldingsSnapshot{}, it.holdingsFail
	}
	want := map[string]bool{}
	for _, id := range accountIDs {
		want[id] = true
	}
	var out HoldingsSnapshot
	for _, id := range it.holdings.AccountIDs {
		if len(want) == 0 || want[id] {
			out.AccountIDs = append(out.AccountIDs, id)
		}
	}
	for _, h := range it.holdings.Holdings {
		if len(want) == 0 || want[h.AccountID] {
			out.Holdings = append(out.Holdings, h)
		}
	}
	return out, nil
}

// SetMovements sets what happened in the Item's investment accounts.
func (f *Fake) SetMovements(itemID string, ms ...Movement) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items[itemID].movements = ms
}

// Movements implements Connector.
func (f *Fake) Movements(_ context.Context, accessToken string, accountIDs []string, from, to string) ([]Movement, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	it, err := f.item(accessToken)
	if err != nil {
		return nil, err
	}
	var out []Movement
	for _, m := range it.movements {
		if slices.Contains(accountIDs, m.Security.AccountID) && m.Date >= from && m.Date <= to {
			out = append(out, m)
		}
	}
	return out, nil
}

// Exchange implements Connector.
func (f *Fake) Exchange(_ context.Context, publicToken string) (Item, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id, ok := f.public[publicToken]
	if !ok {
		return Item{}, ErrBadPublicToken
	}
	delete(f.public, publicToken)
	return Item{ID: id, AccessToken: "access-" + id}, nil
}

// Accounts implements Connector.
func (f *Fake) Accounts(_ context.Context, accessToken string) (Accounts, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	it, err := f.item(accessToken)
	if err != nil {
		return Accounts{}, err
	}
	return Accounts{InstitutionName: it.institution, List: append([]Account(nil), it.accounts...)}, nil
}

// Sync implements Connector: the cursor is the index of the next change in the Item's log.
func (f *Fake) Sync(_ context.Context, accessToken, cursor string, _ []string) (SyncPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	it, err := f.item(accessToken)
	if err != nil {
		return SyncPage{}, err
	}
	from := 0
	if cursor != "" {
		if from, err = strconv.Atoi(cursor); err != nil || from > len(it.log) {
			return SyncPage{}, &Error{Code: "INVALID_CURSOR"}
		}
	}
	to := min(from+f.PageSize, len(it.log))
	var p SyncPage
	for _, c := range it.log[from:to] {
		switch c.kind {
		case "added":
			p.Added = append(p.Added, c.tx)
		case "modified":
			p.Modified = append(p.Modified, c.tx)
		default:
			p.Removed = append(p.Removed, c.tx.ID)
		}
	}
	p.NextCursor, p.HasMore = strconv.Itoa(to), to < len(it.log)
	p.HistoryComplete = !it.historyPending
	return p, nil
}

// Remove implements Connector.
func (f *Fake) Remove(_ context.Context, accessToken string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	it, err := f.item(accessToken)
	if err != nil && !errors.Is(err, ErrLoginRequired) {
		return err
	}
	it.gone = true
	id, _ := strings.CutPrefix(accessToken, "access-")
	f.Removed = append(f.Removed, id)
	return nil
}

var (
	_ Connector   = (*Fake)(nil)
	_ TokenLinker = (*Fake)(nil)
	_ Investments = (*Fake)(nil)
)
