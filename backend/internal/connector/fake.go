package connector

import (
	"context"
	"errors"
	"fmt"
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
	Removed    []string
}

type fakeItem struct {
	institution string
	accounts    []Account
	log         []change
	fail        error
	gone        bool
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
func (f *Fake) LinkToken(_ context.Context, userID, accessToken string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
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
	return tok, nil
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
func (f *Fake) Sync(_ context.Context, accessToken, cursor string) (SyncPage, error) {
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

var _ Connector = (*Fake)(nil)
