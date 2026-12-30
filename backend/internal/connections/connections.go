// Package connections manages Bank connections (ADR 0008): a User links a bank through a Connector, maps each
// of its accounts to a Budgestify Account (or ignores it), and Transactions are imported by cursor sync, by
// hand or every SyncInterval. Access tokens are sealed at rest (secretbox) and never logged. Imports go through
// ledger.Import, so the ledger stays the one writer of Transactions and their History.
package connections

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/Rombond/budgestify/backend/internal/connector"
	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/portfolio"
	"github.com/Rombond/budgestify/backend/internal/secretbox"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Settings.
const (
	// SyncInterval is how often every connection is synced.
	SyncInterval = 6 * time.Hour
	// SyncTick is how often the periodic sync looks for connections due (last attempt older than SyncInterval).
	SyncTick = 15 * time.Minute
	// SyncTimeout bounds one connection's periodic sync; ManualSyncTimeout a manual one (under the HTTP
	// server's 60 s write timeout).
	SyncTimeout       = 2 * time.Minute
	ManualSyncTimeout = 50 * time.Second
	// unreadableRetry: a connection whose token no key opened is tried again this often (a key may come back).
	unreadableRetry = 24 * time.Hour
	// Per User and RateWindow: at most SyncsPerWindow manual syncs, as many full re-syncs, LinksPerWindow link tokens and
	// as many new connections (each counted apart: linking a bank takes a token, then a connection).
	RateWindow     = 10 * time.Minute
	SyncsPerWindow = 6
	LinksPerWindow = 10
	// TokenUnreadable is the error code of a connection whose access token no key opens (key lost or rotated
	// without BUDGESTIFY_SECRET_KEY_PREVIOUS): the periodic sync skips it; unlinking still works.
	TokenUnreadable = "TOKEN_UNREADABLE"
	// maxPages bounds one sync (500 changes a page at Plaid).
	maxPages = 200
	// maxRestarts bounds restarts after the data changed during pagination.
	maxRestarts = 3
	// DefaultResyncPages bounds one step of a full re-sync (500 changes a page): the rest resumes on the next tick.
	DefaultResyncPages = 10
	// MaxConnections caps one User's connections.
	MaxConnections = 20
	// HoldingsInterval is how often the periodic sync refreshes a connection's Holdings snapshots (ADR 0017); a
	// manual sync refreshes them every time. Connections waiting for a User's action (consent_required,
	// not_supported) are not asked again periodically.
	HoldingsInterval = 24 * time.Hour
)

// Investments statuses of a connection (ADR 0017), independent of its transaction status.
const (
	InvestmentsUnknown         = "unknown"
	InvestmentsOK              = "ok"
	InvestmentsConsentRequired = "consent_required"
	InvestmentsNotSupported    = "not_supported"
	InvestmentsError           = "error"
)

// Statuses of a connection.
const (
	StatusOK            = "ok"
	StatusLoginRequired = "login_required"
	StatusError         = "error"
)

// Errors beyond the ledger's (ErrNotFound, ErrInvalid, ErrConflict, ErrForbidden, ErrCurrencyMismatch are
// reused).
var (
	// ErrLoginRequired: the User must log in to their bank again (update-mode link token).
	ErrLoginRequired = errors.New("bank login required")
	// ErrRateLimited: the provider refuses for now; the periodic sync retries later.
	ErrRateLimited = errors.New("provider rate limited")
	// ErrProvider: the provider failed (the code is logged).
	ErrProvider = errors.New("provider failed")
	// ErrBusy: this connection is syncing already.
	ErrBusy = errors.New("sync in progress")
	// ErrWrongConnector: the connection was made through a connector that does not run (its credentials were removed, or
	// the server was switched to the development connector): it is left untouched. Also a link flow asked of a connector
	// that does not run.
	ErrWrongConnector = errors.New("bank connection belongs to another connector")
	// ErrRelinkRequired: the connection's access token cannot be decrypted (key lost): unlink and link again.
	ErrRelinkRequired = errors.New("bank connection must be linked again")
	// ErrAlreadyLinked: the target Account already receives another live connection's lines (every line would
	// be imported twice).
	ErrAlreadyLinked = errors.New("account already linked to another bank connection")
	// ErrSyncTimeout: the sync ran out of time; nothing was applied.
	ErrSyncTimeout = errors.New("sync timed out")
	// ErrInvestmentsUnavailable: Plaid Investments is not enabled for this server's Plaid client, or the connector reads none.
	ErrInvestmentsUnavailable = errors.New("investments are not enabled for this Plaid client")
	// ErrThrottled: the User asked too often (RateWindow).
	ErrThrottled = errors.New("too many requests")
)

// Connection is a Bank connection as its User sees it (never its access token).
type Connection struct {
	ID, InstitutionName, Status string
	Connector                   string // the id of the Connector it was made through
	ErrorCode                   string
	LastSyncAt                  time.Time // zero: never
	// Skipped lines of the last successful sync and their most common reason (ledger.Skip*).
	Skipped    int
	SkipReason string
	CreatedAt  time.Time
	Accounts   []BankAccount
	Resyncing  bool // a full re-sync is under way
	Attention  Attention
	// Investments is the Plaid Investments state: Status (Investments*), the last failure's code, and when the
	// last Holdings snapshot was applied (zero: never).
	Investments Investments
}

// Investments is a connection's Plaid Investments state.
type Investments struct {
	// Enabled: the User opted in (EnableInvestments); holdings are never fetched before.
	Enabled           bool
	Status, ErrorCode string
	SyncedAt          time.Time
	// Skipped holdings of the last snapshot and their most common reason.
	Skipped    int
	SkipReason string
}

// HoldingsSink applies Holdings snapshots to investment Accounts (portfolio.Service). Nil switches the feature
// off: connections then behave as before ADR 0017.
type HoldingsSink interface {
	ApplyHoldings(ctx context.Context, actor, connectionID, accountID string, hs []connector.Holding) (portfolio.HoldingsResult, error)
	ApplyMovements(ctx context.Context, actor, connectionID, accountID string, ms []connector.Movement) error
	ReleaseHoldingsIn(ctx context.Context, l store.Ledger, connectionID string) error
	ReleaseAccount(ctx context.Context, accountID string) error
}

// BankAccount is one provider account of a connection: mapped (AccountID), ignored, or not decided yet.
type BankAccount struct {
	ExternalID, Name, Mask, Type, Subtype, Currency string
	AccountID                                       string
	Ignored                                         bool
	// SharedAccountID is the joint Account that another Member's connection already feeds from this same bank account
	// ("" when none): this one brings nothing more.
	SharedAccountID string
}

// Mapping decides where one provider account's transactions go: exactly one of AccountID (an existing
// Account in the same currency the User may manage), New (create one) or Ignore.
type Mapping struct {
	ExternalID string
	AccountID  string
	New        *NewAccount
	Ignore     bool
}

// NewAccount creates the target Account: personal, or joint (HouseholdID; Household admins). Name defaults to
// the provider's, Type to one derived from the provider's type.
type NewAccount struct {
	HouseholdID, Name string
	Type              ledger.AccountType
}

// SyncResult is what a sync changed.
type SyncResult struct {
	Connection
	ledger.ImportResult
}

// Options configure the Service.
type Options struct {
	// ResyncPages is the pages one full re-sync step reads (DefaultResyncPages when 0).
	ResyncPages int
	Now         func() time.Time
	// Holdings receives Holdings snapshots (nil: investments are not imported).
	Holdings HoldingsSink
}

// Service is the Bank connections service.
type Service struct {
	st        *store.Store
	led       *ledger.Service
	conns     connector.Set
	box       *secretbox.Box
	resync    int
	holdings  HoldingsSink
	now       func() time.Time
	mu        sync.Mutex
	resyncs   map[string]failedResync // by connection: the last re-sync step that failed (in memory, guarded by mu)
	busy      map[string]bool         // connections syncing: a manual and the periodic sync never interleave cursors
	syncs     *window
	links     *window
	creates   *window
	refreshes *window
}

// New is the service of the connectors in conns (a valid Set); box seals access tokens.
func New(st *store.Store, led *ledger.Service, conns connector.Set, box *secretbox.Box, o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.ResyncPages <= 0 {
		o.ResyncPages = DefaultResyncPages
	}
	return &Service{st: st, led: led, conns: conns, box: box, resync: o.ResyncPages, holdings: o.Holdings, now: o.Now, busy: map[string]bool{}, resyncs: map[string]failedResync{},
		syncs: newWindow(SyncsPerWindow, RateWindow), links: newWindow(LinksPerWindow, RateWindow),
		creates: newWindow(LinksPerWindow, RateWindow), refreshes: newWindow(SyncsPerWindow, RateWindow)}
}

// failedResync is when a step of a connection's re-sync failed, and which re-sync (ResyncGeneration): asking again starts anew.
type failedResync struct {
	generation int64
	at         time.Time
}

// resyncRests: a step of this re-sync failed less than every ago.
func (s *Service) resyncRests(r store.BankConnectionRow, every time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, failed := s.resyncs[r.ID]
	return failed && f.generation == r.ResyncGeneration && s.now().Sub(f.at) < every
}

// window allows max events per key in a sliding period (in memory).
type window struct {
	mu     sync.Mutex
	max    int
	period time.Duration
	events map[string][]time.Time
}

func newWindow(max int, period time.Duration) *window {
	return &window{max: max, period: period, events: map[string][]time.Time{}}
}

func (w *window) allow(key string, now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	kept := w.events[key][:0]
	for _, t := range w.events[key] {
		if now.Sub(t) < w.period {
			kept = append(kept, t)
		}
	}
	if len(kept) >= w.max {
		w.events[key] = kept
		return false
	}
	w.events[key] = append(kept, now)
	return true
}

// lock marks a connection busy (false: it already is).
func (s *Service) lock(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy[id] {
		return false
	}
	s.busy[id] = true
	return true
}

func (s *Service) unlock(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.busy, id)
}

func (s *Service) connectionOf(r store.BankConnectionRow) Connection {
	c := Connection{ID: r.ID, Connector: r.Provider, InstitutionName: r.InstitutionName, Status: r.Status, ErrorCode: r.ErrorCode,
		CreatedAt: time.Unix(r.CreatedAt, 0).UTC(), Accounts: []BankAccount{}, Skipped: r.Skipped, SkipReason: r.SkipReason,
		Resyncing: r.FullResync, Attention: AttentionOf(r, s.now()), Investments: Investments{Enabled: r.InvestmentsEnabled, Status: r.InvestmentsStatus, ErrorCode: r.InvestmentsErrorCode,
			Skipped: r.HoldingsSkipped, SkipReason: r.HoldingsSkipReason}}
	if r.HoldingsSyncAt != 0 {
		c.Investments.SyncedAt = time.Unix(r.HoldingsSyncAt, 0).UTC()
	}
	if r.LastSyncAt != 0 {
		c.LastSyncAt = time.Unix(r.LastSyncAt, 0).UTC()
	}
	for _, a := range r.Accounts {
		c.Accounts = append(c.Accounts, BankAccount{ExternalID: a.ExternalID, Name: a.Name, Mask: a.Mask, Type: a.Type, Subtype: a.Subtype, Currency: a.Currency,
			AccountID: a.AccountID, Ignored: a.Ignored})
	}
	return c
}

// providerError turns a connector error into the service's, logging only codes.
func providerError(op string, err error) error {
	switch {
	case errors.Is(err, connector.ErrLoginRequired):
		return ErrLoginRequired
	case errors.Is(err, connector.ErrRateLimited):
		return ErrRateLimited
	case errors.Is(err, connector.ErrInvestmentsUnavailable):
		return ErrInvestmentsUnavailable
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	}
	slog.Warn("bank connection provider error", "op", op, "code", errorCode(err))
	return fmt.Errorf("%w: %s", ErrProvider, op)
}

// errorCode is the provider code of err, or a generic one (transport errors are not stored: they may quote URLs).
func errorCode(err error) string {
	var ce *connector.Error
	switch {
	case errors.As(err, &ce):
		return sanitize(ce.Code)
	case errors.Is(err, connector.ErrLoginRequired):
		return "ITEM_LOGIN_REQUIRED"
	case errors.Is(err, connector.ErrItemGone):
		return "ITEM_NOT_FOUND"
	case errors.Is(err, connector.ErrCursorReset):
		return "SYNC_RESTARTED_TOO_OFTEN"
	case errors.Is(err, connector.ErrInvestmentsUnavailable):
		return "INVALID_PRODUCT"
	}
	return "PROVIDER_UNREACHABLE"
}

// sanitize keeps a provider code storable and harmless: [A-Z0-9_] only, at most 64 characters.
func sanitize(code string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(code) {
		if b.Len() == 64 {
			break
		}
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "UNKNOWN"
	}
	return b.String()
}

// own reads a connection of actor (ErrNotFound for anyone else's).
func (s *Service) own(ctx context.Context, actor, id string) (store.BankConnectionRow, error) {
	r, err := s.st.BankConnection(ctx, id)
	if errors.Is(err, store.ErrNotFound) || (err == nil && r.UserID != actor) {
		return r, ledger.ErrNotFound
	}
	return r, err
}

// ownActive is own for an operation that talks to the connector: a row of one that does not run is refused.
func (s *Service) ownActive(ctx context.Context, actor, id string) (store.BankConnectionRow, error) {
	r, err := s.own(ctx, actor, id)
	if _, runs := s.conns.Get(r.Provider); err == nil && !runs {
		return r, ErrWrongConnector
	}
	return r, err
}

// token opens a connection's access token, re-sealing it under the current key when a previous one sealed it.
func (s *Service) token(ctx context.Context, r store.BankConnectionRow) (string, error) {
	tok, stale, err := s.box.Open(r.AccessToken, r.ID)
	if err != nil {
		return "", err
	}
	if stale {
		if err := s.st.SetBankConnectionToken(ctx, r.ID, s.box.Seal(tok, r.ID)); err != nil {
			return "", err
		}
	}
	return tok, nil
}

// Connectors lists the connectors the server runs.
func (s *Service) Connectors() connector.Set { return s.conns }

// tokenLinker is the connector id ("": the first one there is) that links a bank with a token. ErrWrongConnector: it does
// not run; ledger.ErrNotFound: it, or every one, links by redirection only.
func (s *Service) tokenLinker(id string) (connector.Entry, connector.TokenLinker, error) {
	if e, runs := s.conns.Get(id); runs {
		if l, ok := e.Connector.(connector.TokenLinker); ok {
			return e, l, nil
		}
		return e, nil, ledger.ErrNotFound
	}
	if id != "" {
		return connector.Entry{}, nil, ErrWrongConnector
	}
	for _, e := range s.conns {
		if l, ok := e.Connector.(connector.TokenLinker); ok {
			return e, l, nil
		}
	}
	return connector.Entry{}, nil, ledger.ErrNotFound
}

// connOf is the connector of a connection (ErrWrongConnector: it does not run).
func (s *Service) connOf(r store.BankConnectionRow) (connector.Connector, error) {
	e, runs := s.conns.Get(r.Provider)
	if !runs {
		return nil, ErrWrongConnector
	}
	return e.Connector, nil
}

// investmentsOf is how the investments of a connection are read (nil: its connector cannot, or the feature is off).
func (s *Service) investmentsOf(r store.BankConnectionRow) connector.Investments {
	if e, runs := s.conns.Get(r.Provider); runs && s.holdings != nil {
		i, _ := e.Connector.(connector.Investments)
		return i
	}
	return nil
}

// LinkFlow is a token to open the window of a Connector with.
type LinkFlow struct{ Token, Connector string }

// LinkToken starts a link flow for a new connection, with the connector id ("": the default one).
func (s *Service) LinkToken(ctx context.Context, actor, id string) (LinkFlow, error) {
	e, l, err := s.tokenLinker(id)
	if err != nil {
		return LinkFlow{}, err
	}
	if !s.links.allow(actor, s.now()) {
		return LinkFlow{}, ErrThrottled
	}
	t, err := l.LinkToken(ctx, actor, "", connector.LinkOptions{})
	if err != nil {
		return LinkFlow{}, providerError("link_token", err)
	}
	return LinkFlow{Token: t, Connector: e.ID}, nil
}

// UpdateLinkToken starts an update-mode link flow for one of actor's connections: log in to the bank again, or
// with addInvestments add the Investments consent to the same login (no new Item is ever created).
func (s *Service) UpdateLinkToken(ctx context.Context, actor, id string, addInvestments bool) (LinkFlow, error) {
	r, err := s.ownActive(ctx, actor, id)
	if err != nil {
		return LinkFlow{}, err
	}
	e, l, err := s.tokenLinker(r.Provider)
	if err != nil {
		return LinkFlow{}, err
	}
	if addInvestments && s.investmentsOf(r) == nil {
		return LinkFlow{}, ErrInvestmentsUnavailable
	}
	if !s.links.allow(actor, s.now()) {
		return LinkFlow{}, ErrThrottled
	}
	tok, err := s.token(ctx, r)
	if errors.Is(err, secretbox.ErrOpen) {
		return LinkFlow{}, ErrRelinkRequired
	}
	if err != nil {
		return LinkFlow{}, err
	}
	t, err := l.LinkToken(ctx, actor, tok, connector.LinkOptions{Investments: addInvestments})
	if err != nil {
		return LinkFlow{}, providerError("link_token_update", err)
	}
	return LinkFlow{Token: t, Connector: e.ID}, nil
}

// Create exchanges the public token of a link flow of the connector id ("": the default one) and stores the connection with
// its accounts, all not decided yet. ErrConflict: the User has MaxConnections already (checked before the exchange, so no
// Item is spent, and again when storing: the new Item is then removed), or this Item is already connected (kept: it is that
// one). ErrThrottled past LinksPerWindow tries: each one is a call to the provider with the server's credentials.
func (s *Service) Create(ctx context.Context, actor, id, publicToken string) (Connection, error) {
	e, l, err := s.tokenLinker(id)
	if err != nil {
		return Connection{}, err
	}
	if err := s.roomFor(ctx, actor); err != nil {
		return Connection{}, err
	}
	if !s.creates.allow(actor, s.now()) {
		return Connection{}, ErrThrottled
	}
	item, err := l.Exchange(ctx, publicToken)
	if errors.Is(err, connector.ErrBadPublicToken) {
		return Connection{}, fmt.Errorf("%w: publicToken", ledger.ErrInvalid)
	}
	if err != nil {
		return Connection{}, providerError("exchange", err)
	}
	return s.keep(ctx, actor, e, item, "")
}

// roomFor is ErrConflict when actor has MaxConnections already.
func (s *Service) roomFor(ctx context.Context, actor string) error {
	existing, err := s.st.BankConnectionsOf(ctx, actor)
	if err == nil && len(existing) >= MaxConnections {
		return fmt.Errorf("%w: at most %d bank connections", ledger.ErrConflict, MaxConnections)
	}
	return err
}

// keep stores a new Item as a connection of actor, or removes it at the provider when it cannot.
func (s *Service) keep(ctx context.Context, actor string, e connector.Entry, item connector.Item, bankID string) (Connection, error) {
	accs, err := e.Connector.Accounts(ctx, item.AccessToken)
	if err != nil {
		removeQuietly(e.Connector, item.AccessToken)
		return Connection{}, providerError("accounts", err)
	}
	now := s.now().Unix()
	id := uuid.Must(uuid.NewV7()).String()
	row := store.BankConnectionRow{ID: id, UserID: actor, Provider: e.ID, ItemID: item.ID, BankID: bankID,
		AccessToken: s.box.Seal(item.AccessToken, id), InstitutionName: clip(accs.InstitutionName, 191), Status: StatusOK,
		CreatedAt: now, UpdatedAt: now, Accounts: accountRows(accs.List)}
	if err := s.st.InsertBankConnection(ctx, row, MaxConnections); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return Connection{}, fmt.Errorf("%w: this bank login is already connected", ledger.ErrConflict)
		}
		removeQuietly(e.Connector, item.AccessToken)
		if errors.Is(err, store.ErrTooMany) {
			return Connection{}, fmt.Errorf("%w: at most %d bank connections", ledger.ErrConflict, MaxConnections)
		}
		return Connection{}, err
	}
	if err := s.recogniseShared(ctx, row); err != nil {
		slog.Warn("recognise shared bank accounts", "connection", id, "err", err)
	}
	return s.Connection(ctx, actor, id)
}

func removeQuietly(c connector.Connector, accessToken string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := c.Remove(ctx, accessToken); err != nil {
		slog.Warn("remove unused bank login", "code", errorCode(err))
	}
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

func accountRows(list []connector.Account) []store.BankAccountRow {
	out := make([]store.BankAccountRow, 0, len(list))
	for _, a := range list {
		out = append(out, store.BankAccountRow{ExternalID: a.ID, Name: clip(a.Name, 191), Mask: clip(a.Mask, 32),
			Type: clip(a.Type, 32), Subtype: clip(a.Subtype, 64), Currency: clip(a.Currency, 3)})
	}
	return out
}

// Connections lists actor's connections.
func (s *Service) Connections(ctx context.Context, actor string) ([]Connection, error) {
	rows, err := s.st.BankConnectionsOf(ctx, actor)
	out := make([]Connection, 0, len(rows))
	for _, r := range rows {
		c, terr := s.withTwins(ctx, s.connectionOf(r))
		if terr != nil {
			return nil, terr
		}
		out = append(out, c)
	}
	return out, err
}

// Connection is one of actor's connections.
func (s *Service) Connection(ctx context.Context, actor, id string) (Connection, error) {
	r, err := s.own(ctx, actor, id)
	if err != nil {
		return Connection{}, err
	}
	return s.withTwins(ctx, s.connectionOf(r))
}

// accountType derives an Account type from the provider's type and subtype (Plaid's vocabulary).
func accountType(typ, subtype string) (ledger.AccountType, ledger.InvestmentSubtype) {
	switch typ {
	case "depository":
		if subtype == "savings" || subtype == "cd" || subtype == "money market" || subtype == "hsa" {
			return ledger.Savings, ""
		}
		return ledger.Checking, ""
	case "credit":
		return ledger.CreditCard, ""
	case "loan":
		if subtype == "line of credit" {
			return ledger.LineOfCredit, ""
		}
		return ledger.Loan, ""
	case "investment":
		switch subtype {
		case "tfsa":
			return ledger.Investment, ledger.TFSA
		case "rrsp":
			return ledger.Investment, ledger.RRSP
		case "fhsa":
			return ledger.Investment, ledger.FHSA
		case "crypto exchange":
			return ledger.Investment, ledger.Crypto
		}
		return ledger.Investment, ""
	}
	return ledger.OtherAccount, ""
}

// MapAccounts decides where provider accounts' transactions go (see Mapping). New Accounts are created first,
// through the ledger (its rules: a joint Account needs a Household admin); then every mapping is stored at once.
// Changing a mapping affects later syncs only.
func (s *Service) MapAccounts(ctx context.Context, actor, id string, ms []Mapping) (Connection, error) {
	r, err := s.ownActive(ctx, actor, id)
	if err != nil {
		return Connection{}, err
	}
	byID := map[string]store.BankAccountRow{}
	for _, a := range r.Accounts {
		byID[a.ExternalID] = a
	}
	seen := map[string]bool{}
	for _, m := range ms {
		a, ok := byID[m.ExternalID]
		n := 0
		for _, set := range []bool{m.AccountID != "", m.New != nil, m.Ignore} {
			if set {
				n++
			}
		}
		switch {
		case !ok:
			return Connection{}, fmt.Errorf("%w: externalId %q is not an account of this connection", ledger.ErrInvalid, m.ExternalID)
		case seen[m.ExternalID]:
			return Connection{}, fmt.Errorf("%w: externalId %q mapped twice", ledger.ErrInvalid, m.ExternalID)
		case n != 1:
			return Connection{}, fmt.Errorf("%w: give exactly one of accountId, newAccount, ignore", ledger.ErrInvalid)
		case !m.Ignore && a.Currency == "":
			return Connection{}, fmt.Errorf("%w: account %q has no currency: ignore it", ledger.ErrInvalid, m.ExternalID)
		}
		seen[m.ExternalID] = true
	}
	ts := make([]ledger.Target, 0, len(ms))
	for _, m := range ms {
		a := byID[m.ExternalID]
		if m.Ignore {
			continue
		}
		t := ledger.Target{ID: m.AccountID, Currency: a.Currency}
		if m.New != nil {
			typ, sub := accountType(a.Type, a.Subtype)
			if m.New.Type != "" {
				typ, sub = m.New.Type, ""
			}
			name := strings.TrimSpace(m.New.Name)
			if name == "" {
				name = clip(a.Name, 100)
				if a.Mask != "" {
					name = clip(a.Name, 90) + " ··" + a.Mask
				}
			}
			zero, err := money.New(0, a.Currency)
			if err != nil {
				return Connection{}, fmt.Errorf("%w: currency", ledger.ErrInvalid)
			}
			t.New = &ledger.AccountInput{HouseholdID: m.New.HouseholdID, Name: name, Type: typ, InvestmentSubtype: sub,
				Currency: a.Currency, OpeningBalance: zero}
		}
		ts = append(ts, t)
	}
	// checks, new Accounts and mappings in one transaction: all or nothing
	err = s.led.PrepareTargets(ctx, actor, ts, func(l store.Ledger, ids []string) error {
		for _, aid := range ids {
			linked, err := l.AccountLinkedElsewhere(ctx, aid, id)
			if err != nil {
				return err
			}
			if linked {
				return ErrAlreadyLinked
			}
		}
		out := make([]store.BankAccountRow, 0, len(ms))
		replay := false
		i := 0
		for _, m := range ms {
			a := byID[m.ExternalID]
			had := a.AccountID != ""
			a.AccountID, a.Ignored = "", m.Ignore
			if !m.Ignore {
				a.AccountID, i = ids[i], i+1
			}
			// the connection's cursor is already past this account's lines: only a replay can bring them
			a.ImportHistory = !m.Ignore && (a.ImportHistory || (!had && r.LastSyncAt != 0))
			replay = replay || a.ImportHistory
			out = append(out, a)
		}
		if err := l.MapBankAccounts(ctx, id, out, s.now().Unix()); err != nil || !replay {
			return err
		}
		return l.ScheduleFullResync(ctx, id, s.now().Unix())
	})
	if err != nil {
		return Connection{}, err
	}
	s.releaseUnmapped(ctx, id)
	return s.Connection(ctx, actor, id)
}

// Delete removes the connection at the provider, then here; imported Transactions stay. A provider that no
// longer knows the login is not an error; when the provider fails (or no key opens the token) the connection is
// deleted here anyway and that is logged: the Item stays at the provider until removed from its dashboard.
func (s *Service) Delete(ctx context.Context, actor, id string) error {
	r, err := s.ownActive(ctx, actor, id)
	if err != nil {
		return err
	}
	if !s.lock(id) { // a running sync (holdings included) finishes first: it must not feed an unlinked connection
		return ErrBusy
	}
	defer s.unlock(id)
	conn, err := s.connOf(r)
	if err != nil {
		return err
	}
	tok, err := s.token(ctx, r)
	switch {
	case errors.Is(err, secretbox.ErrOpen):
		slog.Warn("bank connection deleted without revoking its provider login: access token unreadable", "connection", id)
	case err != nil:
		return err
	default:
		if err := conn.Remove(ctx, tok); err != nil && !errors.Is(err, connector.ErrItemGone) {
			// deleted here anyway, so its Accounts are free again; the login stays at the provider
			slog.Warn("bank connection deleted without revoking its provider login", "connection", id, "code", errorCode(err))
		}
	}
	// Accounts fed by this connection go back to their Operations, in the deletion's own transaction
	return s.st.DeleteBankConnection(ctx, id, func(l store.Ledger) error {
		if s.holdings == nil {
			return nil
		}
		return s.holdings.ReleaseHoldingsIn(ctx, l, id)
	})
}

// Sync imports the changes of one of actor's connections, within SyncTimeout. ErrConflict while an account is not
// decided (new accounts at the bank are added undecided; a target Account the User may no longer write to, or
// deleted or archived, becomes undecided); ErrBusy while it syncs already; ErrThrottled past SyncsPerWindow;
// ErrLoginRequired marks the connection login_required.
func (s *Service) Sync(ctx context.Context, actor, id string) (SyncResult, error) {
	r, err := s.ownActive(ctx, actor, id)
	if err != nil {
		return SyncResult{}, err
	}
	if !s.syncs.allow(actor, s.now()) {
		return SyncResult{}, ErrThrottled
	}
	if !s.lock(id) {
		return SyncResult{}, ErrBusy
	}
	defer s.unlock(id)
	sctx, cancel := context.WithTimeout(ctx, ManualSyncTimeout)
	defer cancel()
	res, err := s.sync(sctx, r)
	if err != nil {
		return SyncResult{}, err
	}
	s.syncHoldings(sctx, r)
	c, err := s.Connection(ctx, actor, id)
	return SyncResult{Connection: c, ImportResult: res}, err
}

// SyncAll syncs every connection due (last attempt older than SyncInterval, or than its connector's own) that is not waiting for its User
// (login required, accounts not decided, unreadable token) nor syncing already, and of a disabled User only what feeds
// joint Accounts; failures are recorded on the
// connection and logged, never returned.
func (s *Service) SyncAll(ctx context.Context) error {
	rows, err := s.st.AllBankConnections(ctx)
	if err != nil {
		return err
	}
	s.sweepFeeds(ctx)
	s.finishHostedLeft(ctx)
	for _, r := range rows {
		if ctx.Err() != nil {
			return nil
		}
		e, runs := s.conns.Get(r.Provider)
		if !runs || dormant(r) {
			continue
		}
		every := SyncInterval
		if e.SyncInterval > 0 {
			every = e.SyncInterval
		}
		due := s.now().Add(-every).Unix()
		s.recogniseLocked(ctx, r)
		unreadableWait := r.ErrorCode == TokenUnreadable && r.LastAttemptAt > s.now().Add(-unreadableRetry).Unix()
		// not for a disabled User: finishing it would lose the past of the personal Accounts that wait
		if r.FullResync && !r.UserDisabled && r.Status != StatusLoginRequired && !unreadableWait && !blocked(r) &&
			!s.resyncRests(r, e.SyncInterval) { // a connector that limits the reads is not asked again at every tick
			s.resyncStep(ctx, r)
		}
		if r.LastAttemptAt > due || r.Status == StatusLoginRequired || unreadableWait || blocked(r) {
			s.holdingsDue(ctx, r, unreadableWait)
			continue
		}
		if !s.lock(r.ID) {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, SyncTimeout)
		_, err := s.sync(cctx, r)
		cancel()
		s.unlock(r.ID)
		if err != nil && ctx.Err() == nil && !errors.Is(err, ledger.ErrConflict) {
			slog.Info("bank connection sync failed", "connection", r.ID, "err", err)
		}
		s.holdingsDue(ctx, r, unreadableWait)
	}
	return nil
}

// resyncStep runs one bounded step of a connection's full re-sync (at most Options.ResyncPages pages, within
// SyncTimeout); the next tick resumes where it stopped. Failures are recorded like a sync's and logged.
func (s *Service) resyncStep(ctx context.Context, r store.BankConnectionRow) {
	if !s.lock(r.ID) {
		return
	}
	defer s.unlock(r.ID)
	cctx, cancel := context.WithTimeout(ctx, SyncTimeout)
	defer cancel()
	_, err := s.run(cctx, r, true)
	s.mu.Lock()
	delete(s.resyncs, r.ID)
	if err != nil && ctx.Err() == nil {
		s.resyncs[r.ID] = failedResync{generation: r.ResyncGeneration, at: s.now()}
	}
	s.mu.Unlock()
	switch {
	case errors.Is(err, connector.ErrCursorReset):
		_ = s.st.ResetResyncCursor(context.WithoutCancel(ctx), r.ID)
	case err != nil && ctx.Err() == nil && !errors.Is(err, ledger.ErrConflict):
		slog.Info("bank connection re-sync failed", "connection", r.ID, "err", err)
	}
}

// Refresh schedules a full re-sync of one of actor's connections: its whole history is replayed from the first
// cursor in the background, bounded steps at a time, so lines imported before details were kept get them. Needs
// a connection ready to sync (ErrConflict while an account is not decided). ErrThrottled past SyncsPerWindow.
func (s *Service) Refresh(ctx context.Context, actor, id string) error {
	r, err := s.ownActive(ctx, actor, id)
	if err != nil {
		return err
	}
	if blocked(r) {
		return fmt.Errorf("%w: decide where every account of the connection goes first", ledger.ErrConflict)
	}
	if !s.refreshes.allow(actor, s.now()) {
		return ErrThrottled
	}
	return s.st.ScheduleFullResync(ctx, id, s.now().Unix())
}

func undecided(accs []store.BankAccountRow) bool {
	for _, a := range accs {
		if a.AccountID == "" && !a.Ignored {
			return true
		}
	}
	return false
}

// fromProvider marks an error returned by the Connector (as opposed to the store's).
type fromProvider struct{ error }

func (e fromProvider) Unwrap() error { return e.error }

// sync runs one sync of a locked connection and records its outcome.
func (s *Service) sync(ctx context.Context, r store.BankConnectionRow) (ledger.ImportResult, error) {
	return s.run(ctx, r, false)
}

// run is sync, or with resync one bounded step of the connection's full re-sync.
func (s *Service) run(ctx context.Context, r store.BankConnectionRow, resync bool) (ledger.ImportResult, error) {
	res, err := s.syncLocked(ctx, r, resync)
	if err == nil {
		// what the new lines, or the details of the old ones, say about the rest: best effort, the next sync tries again
		if _, serr := s.led.Sort(context.WithoutCancel(ctx), r.UserID); serr != nil {
			slog.Warn("automatic sorting", "connection", r.ID, "err", serr)
		}
	}
	if resync {
		// a re-sync is housekeeping: its failure never marks the connection (status, error, attempt time); the next
		// tick resumes, and the ordinary sync reports a real problem on its own
		return res, err
	}
	now := s.now().Unix()
	var pe fromProvider
	var te *ledger.TargetsError
	switch {
	case err == nil:
		return res, nil
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return res, ErrSyncTimeout // nothing recorded: the next periodic tick takes it up
	case errors.Is(err, secretbox.ErrOpen):
		slog.Warn("bank connection access token unreadable: set BUDGESTIFY_SECRET_KEY_PREVIOUS or re-link", "connection", r.ID)
		if serr := s.st.SetBankConnectionStatus(context.WithoutCancel(ctx), r.ID, StatusError, TokenUnreadable, now); serr != nil {
			return res, serr
		}
		return res, ErrRelinkRequired
	case errors.As(err, &te):
		if serr := s.st.UnmapBankAccounts(context.WithoutCancel(ctx), r.ID, te.AccountIDs); serr != nil {
			return res, serr
		}
		return res, fmt.Errorf("%w: a target account is no longer writable: map it again", ledger.ErrConflict)
	case !errors.As(err, &pe):
		return res, err
	}
	bg := context.WithoutCancel(ctx)
	status := StatusError
	if _, _, rerr := s.redirectLinker(r.Provider); rerr == nil && errors.Is(err, connector.ErrItemGone) {
		// a new login gives the connection a new Item (see renew), which repairs it
		err = connector.ErrLoginRequired
	}
	switch {
	case errors.Is(err, connector.ErrLoginRequired):
		status = StatusLoginRequired
	case errors.Is(err, connector.ErrRateLimited), ctx.Err() != nil:
		if serr := s.st.TouchBankConnection(bg, r.ID, now); serr != nil {
			return res, serr
		}
		return res, providerError("sync", err) // transient: status unchanged
	}
	if serr := s.st.SetBankConnectionStatus(bg, r.ID, status, errorCode(err), now); serr != nil {
		return res, serr
	}
	return res, providerError("sync", err)
}

func (s *Service) syncLocked(ctx context.Context, r store.BankConnectionRow, resync bool) (ledger.ImportResult, error) {
	conn, err := s.connOf(r)
	if err != nil {
		return ledger.ImportResult{}, err
	}
	tok, err := s.token(ctx, r)
	if err != nil {
		return ledger.ImportResult{}, err
	}
	accs, err := conn.Accounts(ctx, tok)
	if err != nil {
		return ledger.ImportResult{}, fromProvider{err}
	}
	if err := s.st.PutBankAccounts(ctx, r.ID, accountRows(accs.List)); err != nil {
		return ledger.ImportResult{}, err
	}
	if err := s.recogniseShared(ctx, r); err != nil { // never a reason not to import
		slog.Warn("recognise shared bank accounts", "connection", r.ID, "err", err)
	}
	if r, err = s.st.BankConnection(ctx, r.ID); err != nil {
		return ledger.ImportResult{}, err
	}
	if blocked(r) {
		return ledger.ImportResult{}, fmt.Errorf("%w: decide where every account of the connection goes first", ledger.ErrConflict)
	}
	r, waiting := setAside(r)
	target, seen, history := map[string]string{}, map[string]bool{}, map[string]bool{}
	var targets []string
	for _, a := range r.Accounts {
		if a.AccountID != "" {
			target[a.ExternalID] = a.AccountID
			if a.ImportHistory {
				history[a.AccountID] = true
			}
			if !seen[a.AccountID] {
				seen[a.AccountID] = true
				targets = append(targets, a.AccountID)
			}
		}
	}
	var skip []string
	for _, a := range accs.List {
		if _, ok := target[a.ID]; !ok {
			skip = append(skip, a.ID)
		}
	}
	var lines, pending []ledger.ImportedLine
	var removed []string
	pre := map[string]int{}
	start := r.Cursor
	if resync {
		start = r.ResyncCursor
	}
	// a provider that forgets a cursor restarts the history; a re-sync always replays from the very first cursor
	restartAt := start
	if resync {
		restartAt = ""
	}
	cursor, restarts, more, historyComplete := start, 0, false, false
	for pages := 0; ; pages++ {
		if pages == maxPages {
			return ledger.ImportResult{}, fromProvider{&connector.Error{Code: "TOO_MANY_PAGES"}}
		}
		page, err := conn.Sync(ctx, tok, cursor, skip)
		if errors.Is(err, connector.ErrCursorReset) && restarts < maxRestarts {
			restarts++
			cursor, lines, pending, removed, pages, pre = restartAt, nil, nil, nil, -1, map[string]int{}
			continue
		}
		if err != nil {
			return ledger.ImportResult{}, fromProvider{err}
		}
		changes := append(page.Added, page.Modified...)
		for i, t := range append(changes, page.Listed...) {
			acc, ok := target[t.AccountID]
			if !ok {
				continue // ignored account
			}
			if t.Pending { // shown apart, imported once posted (under its posted id)
				if t.Unsupported == "" {
					pending = append(pending, ledger.ImportedLine{ExternalID: r.Provider + ":" + t.ID, AccountID: acc, Amount: t.Amount,
						Date: ledger.Date(t.Date), Description: t.Description, MerchantName: t.MerchantName})
				}
				continue
			}
			if t.Unsupported != "" {
				pre[t.Unsupported]++
				continue
			}
			lines = append(lines, ledger.ImportedLine{ExternalID: r.Provider + ":" + t.ID, AccountID: acc,
				Amount: t.Amount, Date: ledger.Date(t.Date), Description: t.Description, MerchantName: t.MerchantName,
				MerchantEntityID: t.MerchantEntityID, CategoryPrimary: t.CategoryPrimary,
				CategoryDetailed: t.CategoryDetailed, CategoryConfidence: t.CategoryConfidence, CategoryVersion: t.CategoryVersion,
				OriginalDescription: t.OriginalDescription, Listed: i >= len(changes)})
		}
		for _, id := range page.Removed {
			removed = append(removed, r.Provider+":"+id)
		}
		cursor, more, historyComplete = page.NextCursor, page.HasMore, page.HistoryComplete
		if !page.HasMore || (resync && pages+1 == s.resync) {
			break
		}
	}
	institution := clip(accs.InstitutionName, 191)
	var balances []ledger.ImportedBalance
	if !resync {
		balances = importedBalances(r, accs.List)
	}
	return s.led.Import(ctx, ledger.ImportBatch{Owner: r.UserID, ConnectionID: r.ID, Targets: targets, Lines: lines,
		Removed: removed, Pending: pending, PreSkipped: pre, DetailsOnly: resync, History: history, Balances: balances, HistoryComplete: historyComplete, Commit: func(l store.Ledger, res ledger.ImportResult) error {
			if resync { // the lines are applied together with where the next step resumes; the cursor stays.
				// A step whose generation changed meanwhile is stale: a mapping scheduled a new replay.
				return l.SetResyncProgress(ctx, r.ID, cursor, !more, r.ResyncGeneration, s.now().Unix())
			}
			n, reason := res.SkippedTotal()
			if err := l.SetBankConnectionSynced(ctx, r.ID, cursor, institution, n, reason, s.now().Unix()); err != nil {
				return err
			}
			return l.PostponeBankAccounts(ctx, r.ID, waiting, s.now().Unix())
		}})
}

// importedBalances are the Bank balances (ADR 0018) of the connection's mapped bank accounts. A provider account
// of type investment is left out: an investment Account is valued by its Positions (ADR 0017), never anchored.
func importedBalances(r store.BankConnectionRow, list []connector.Account) []ledger.ImportedBalance {
	target, shared := map[string]string{}, map[string]int{}
	for _, a := range r.Accounts {
		if a.AccountID != "" {
			target[a.ExternalID] = a.AccountID
			shared[a.AccountID]++
		}
	}
	var out []ledger.ImportedBalance
	for _, a := range list {
		acc, ok := target[a.ID]
		// two bank accounts into one Account have no single bank balance
		if !ok || a.Type == "investment" || shared[acc] > 1 {
			continue
		}
		if a.Balance == nil { // reported none this time: whatever was stored must not stay as if current
			out = append(out, ledger.ImportedBalance{AccountID: acc, ConnectionID: r.ID, ExternalID: a.ID, Absent: true})
			continue
		}
		out = append(out, ledger.ImportedBalance{AccountID: acc, ConnectionID: r.ID, ExternalID: a.ID,
			Current: a.Balance.Current, Available: a.Balance.Available, Limit: a.Balance.Limit, AsOf: a.Balance.AsOf, ClosedOn: a.Balance.ClosedOn,
			NoAutoAnchor: a.Type == "loan"})
	}
	return out
}

// holdingsDue refreshes the connection's Holdings snapshots when they are due: the User opted in, and
// HoldingsInterval has passed since the last attempt. Never for a connection waiting for a login, a decision or a
// readable token, nor for one whose institution has no investments data (not_supported waits for a manual sync).
// A connection still lacking the consent (consent_required) is asked again once a day, in case the User has given
// it since.
func (s *Service) holdingsDue(ctx context.Context, r store.BankConnectionRow, unreadableWait bool) {
	if s.holdings == nil || ctx.Err() != nil || unreadableWait || blocked(r) {
		return
	}
	cur, err := s.st.BankConnection(ctx, r.ID)
	if err != nil || cur.Status == StatusLoginRequired || cur.ErrorCode == TokenUnreadable || !cur.InvestmentsEnabled {
		return
	}
	if cur.InvestmentsStatus == InvestmentsNotSupported || cur.HoldingsAttemptAt > s.now().Add(-HoldingsInterval).Unix() {
		return
	}
	if !s.lock(r.ID) {
		return
	}
	defer s.unlock(r.ID)
	cctx, cancel := context.WithTimeout(ctx, SyncTimeout)
	defer cancel()
	s.syncHoldings(cctx, cur)
}

// sweepFeeds releases the Accounts fed by a connection that no longer exists (an unlink interrupted before this
// version made it atomic, or a restored database).
func (s *Service) sweepFeeds(ctx context.Context) {
	if s.holdings == nil {
		return
	}
	fs, err := s.st.LedgerRead().OrphanFeeds(ctx)
	if err != nil {
		slog.Warn("list orphan holdings feeds", "err", err)
		return
	}
	for _, f := range fs {
		if err := s.holdings.ReleaseAccount(ctx, f.AccountID); err != nil {
			slog.Warn("release an orphan holdings feed", "err", err)
		}
	}
}

// EnableInvestments records the User's opt-in once the update-mode link that adds the Investments consent has
// finished, resets the Investments state and takes a first Holdings snapshot (within ManualSyncTimeout; a failure
// there is only the Investments state). It creates no Item. ErrBusy while the connection syncs, ErrThrottled past
// SyncsPerWindow.
func (s *Service) EnableInvestments(ctx context.Context, actor, id string) (Connection, error) {
	r, err := s.ownActive(ctx, actor, id)
	if err != nil {
		return Connection{}, err
	}
	if s.investmentsOf(r) == nil {
		return Connection{}, ErrInvestmentsUnavailable
	}
	if !s.syncs.allow(actor, s.now()) {
		return Connection{}, ErrThrottled
	}
	if !s.lock(id) {
		return Connection{}, ErrBusy
	}
	defer s.unlock(id)
	if err := s.st.EnableInvestments(ctx, id, s.now().Unix()); err != nil {
		return Connection{}, err
	}
	hctx, cancel := context.WithTimeout(ctx, ManualSyncTimeout)
	defer cancel()
	s.syncHoldings(hctx, r)
	return s.Connection(ctx, actor, id)
}

// investmentTargets are the connection's bank investment accounts that are mapped: provider id to Account id.
func investmentTargets(r store.BankConnectionRow) map[string]string {
	out := map[string]string{}
	for _, a := range r.Accounts {
		if a.Type == "investment" && a.AccountID != "" {
			out[a.ExternalID] = a.AccountID
		}
	}
	return out
}

// releaseUnmapped gives the Accounts this connection fed but no longer maps back to their Operations.
func (s *Service) releaseUnmapped(ctx context.Context, id string) {
	if s.holdings == nil {
		return
	}
	r, err := s.st.BankConnection(ctx, id)
	if err != nil {
		return
	}
	fs, err := s.st.LedgerRead().FeedsOfConnection(ctx, id)
	if err != nil {
		slog.Warn("list holdings feeds", "connection", id, "err", err)
		return
	}
	keep := map[string]bool{}
	for _, aid := range investmentTargets(r) {
		keep[aid] = true
	}
	for _, f := range fs {
		if !keep[f.AccountID] {
			if err := s.holdings.ReleaseAccount(ctx, f.AccountID); err != nil {
				slog.Warn("release holdings of an unmapped account", "connection", id, "err", err)
			}
		}
	}
}

// syncHoldings takes a Holdings snapshot of the connection's mapped investment accounts and applies it. It never
// returns an error and never touches the connection's transaction status or attempt time: a failure is only
// recorded as the Investments state (investments_status) and logged by code. Without a mapped investment
// account the provider is not called.
func (s *Service) syncHoldings(ctx context.Context, r store.BankConnectionRow) {
	if s.holdings == nil || ctx.Err() != nil {
		return
	}
	s.releaseUnmapped(ctx, r.ID)
	cur, err := s.st.BankConnection(ctx, r.ID)
	if err != nil {
		return
	}
	cur, _ = setAside(cur)
	targets := investmentTargets(cur)
	if !cur.InvestmentsEnabled || len(targets) == 0 {
		return // never before the User opted in, and never without a mapped investment account
	}
	bg := context.WithoutCancel(ctx)
	now := s.now().Unix()
	record := func(status, code string, synced bool) {
		if err := s.st.SetInvestmentsState(bg, r.ID, status, code, now, synced); err != nil {
			slog.Warn("record investments state", "connection", r.ID, "err", err)
		}
	}
	tok, err := s.token(ctx, cur)
	if err != nil {
		return // the transaction sync reports an unreadable token
	}
	ext := make([]string, 0, len(targets))
	for e := range targets {
		ext = append(ext, e)
	}
	sort.Strings(ext)
	inv := s.investmentsOf(cur)
	if inv == nil {
		return
	}
	snap, err := inv.Holdings(ctx, tok, ext)
	switch {
	case err == nil:
	case errors.Is(err, connector.ErrConsentRequired):
		record(InvestmentsConsentRequired, "ADDITIONAL_CONSENT_REQUIRED", false)
		return
	case errors.Is(err, connector.ErrProductsNotSupported):
		record(InvestmentsNotSupported, "PRODUCTS_NOT_SUPPORTED", false)
		return
	case errors.Is(err, connector.ErrNotReady), errors.Is(err, connector.ErrRateLimited), ctx.Err() != nil:
		return // transient: asked again at the next tick, state unchanged
	default:
		slog.Info("bank connection holdings failed", "connection", r.ID, "code", errorCode(err))
		record(InvestmentsError, errorCode(err), false)
		return
	}
	by := map[string][]connector.Holding{}
	for _, h := range snap.Holdings {
		by[h.AccountID] = append(by[h.AccountID], h)
	}
	failure := ""
	skipped, reasons := 0, map[string]int{}
	for _, e := range snap.AccountIDs {
		aid, mapped := targets[e]
		if !mapped {
			continue
		}
		res, err := s.holdings.ApplyHoldings(ctx, cur.UserID, cur.ID, aid, by[e])
		skipped += res.Skipped
		for k, n := range res.Reasons {
			reasons[k] += n
		}
		if err != nil {
			slog.Info("apply holdings failed", "connection", r.ID, "err", err)
			switch {
			case errors.Is(err, portfolio.ErrConnectionGone):
				return // unlinked or remapped meanwhile: nothing to record
			case errors.Is(err, ledger.ErrTooManyItems):
				failure = "TOO_MANY_HOLDINGS"
			case errors.Is(err, ledger.ErrInvalid):
				failure = "ACCOUNT_NOT_INVESTMENT"
			case errors.Is(err, ledger.ErrConflict), errors.Is(err, ledger.ErrNotFound):
				failure = "ACCOUNT_NOT_WRITABLE"
			default:
				failure = "APPLY_FAILED"
			}
		}
	}
	reason, most := "", 0
	for k, n := range reasons {
		if n > most || (n == most && k < reason) {
			reason, most = k, n
		}
	}
	if skipped > 0 {
		slog.Info("holdings left out of a snapshot", "connection", r.ID, "count", skipped, "reasons", reasons)
	}
	if err := s.st.LedgerWrite(bg, func(l store.Ledger) error { return l.SetHoldingsSkipped(bg, r.ID, skipped, reason) }); err != nil {
		slog.Warn("record skipped holdings", "connection", r.ID, "err", err)
	}
	if failure != "" {
		record(InvestmentsError, failure, false)
		return
	}
	record(InvestmentsOK, "", true)
	s.syncMovements(ctx, inv, cur, tok, ext, targets)
}

// movementsBack is how far back movements are asked for: what the provider keeps at most.
const movementsBack = 2 // years

// syncMovements records what moved in the connection's investment accounts (ADR 0027). They only tell the past, so a failure
// is logged and changes nothing: the next Holdings sync asks again.
func (s *Service) syncMovements(ctx context.Context, inv connector.Investments, r store.BankConnectionRow, tok string, ext []string, targets map[string]string) {
	to := s.now().UTC()
	ms, err := inv.Movements(ctx, tok, ext, to.AddDate(-movementsBack, 0, 1).Format(time.DateOnly), to.Format(time.DateOnly))
	if err != nil {
		slog.Info("bank connection investment movements failed", "connection", r.ID, "code", errorCode(err))
		return
	}
	by := map[string][]connector.Movement{}
	for _, m := range ms {
		by[m.Security.AccountID] = append(by[m.Security.AccountID], m)
	}
	for _, e := range ext {
		if err := s.holdings.ApplyMovements(ctx, r.UserID, r.ID, targets[e], by[e]); err != nil {
			slog.Info("apply investment movements failed", "connection", r.ID, "err", err)
		}
	}
}
