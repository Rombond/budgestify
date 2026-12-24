// Package portfolio is the one place that decides what an investment Account holds and what it is worth
// (ADR 0014): Operations are recorded, Positions are recomputed from them at average cost, valued with the
// latest Price on or before a date and converted into a Reference currency with internal/fx. It also computes
// Contribution room, Net worth (assets + investments - liabilities) and keeps daily Net worth snapshots.
//
// Visibility is the ledger's: an Account the actor cannot see is ErrNotFound, whatever its Operations; a
// personal tree is the actor's personal Accounts, a Household tree its joint Accounts only (a Member's personal
// Accounts stay private). Errors reuse the ledger's sentinels so the HTTP layer maps them the same way.
package portfolio

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/Rombond/budgestify/backend/internal/fx"
	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Sources of an investment Account's Positions (ADR 0017).
const (
	PositionsFromOperations = "operations"
	PositionsFromConnector  = "connector"
)

// DefaultCurrency is the Reference currency of a personal tree when the User has no Household.
const DefaultCurrency = "CAD"

// Caps of a Net worth history (ErrTooManyItems beyond): a daily one covers about three months, a monthly one ten years.
const (
	MaxDayPoints   = 92
	MaxMonthPoints = 120
)

// ErrOversell: an Operation (or a change to one) would sell more of a Security than the Account holds.
var ErrOversell = fmt.Errorf("%w: a sale would exceed the quantity held", ledger.ErrConflict)

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ledger.ErrInvalid}, a...)...)
}

func conflict(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ledger.ErrConflict}, a...)...)
}

func notFound(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return ledger.ErrNotFound
	}
	return err
}

// Options configure a Service.
type Options struct {
	// Prices fetches Price history for held Securities; nil switches the daily refresh off (Prices can still
	// come from the Operations themselves).
	Prices PriceProvider
	Now    func() time.Time // default time.Now
}

// Service is the portfolio.
type Service struct {
	st     *store.Store
	led    *ledger.Service
	prices PriceProvider
	now    func() time.Time
	// backoff is when a Security that failed permanently may be asked again
	backoffMu sync.Mutex
	backoff   map[string]backoffState
	inflight  map[string]bool // Securities whose Prices are being fetched, by the job or on demand (under backoffMu)
	onDemand  int             // fetches page visits are running (under backoffMu), at most maxOnDemandFetches
}

// backoffState is when a Security may be asked again, how many times in a row it failed, and when it was last asked.
type backoffState struct {
	until, last time.Time
	fails       int
}

// New is a portfolio service on st; led decides which Accounts an actor sees.
func New(st *store.Store, led *ledger.Service, o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Service{st: st, led: led, prices: o.Prices, now: o.Now, backoff: map[string]backoffState{}}
}

func newID() string { return uuid.Must(uuid.NewV7()).String() }

// utcToday is the UTC date, for market data and for what no tree is concerned by.
func (s *Service) utcToday() string { return s.now().UTC().Format(time.DateOnly) }

// todayOf is the civil date of an Account: its Household's, else its owner's personal tree's.
func (s *Service) todayOf(ctx context.Context, owner, householdID string) (string, error) {
	if householdID == "" {
		return s.led.Today(ctx, owner, "")
	}
	h, err := s.st.LedgerRead().Household(ctx, householdID)
	return s.led.TodayInHousehold(h), err
}

// validDate reports whether d is a civil date YYYY-MM-DD.
func validDate(d string) bool {
	t, err := time.Parse(time.DateOnly, d)
	return err == nil && t.Format(time.DateOnly) == d
}

// acct is what the portfolio needs of an Account.
type acct struct {
	ID, Name, Type, Subtype, Currency, HouseholdID, OwnerUserID string
	Archived                                                    bool
}

func acctOfLedger(a ledger.Account) acct {
	return acct{ID: a.ID, Name: a.Name, Type: string(a.Type), Subtype: string(a.InvestmentSubtype), Currency: a.Currency(),
		HouseholdID: a.HouseholdID, OwnerUserID: a.OwnerUserID, Archived: a.Archived}
}

func acctOfRow(r store.AccountRow) acct {
	return acct{ID: r.ID, Name: r.Name, Type: r.Type, Subtype: r.InvestmentSubtype, Currency: r.Currency,
		HouseholdID: r.HouseholdID, OwnerUserID: r.OwnerUserID}
}

func ids(as []acct) []string {
	out := make([]string, len(as))
	for i, a := range as {
		out[i] = a.ID
	}
	return out
}

// tree is the set of Accounts a computation covers, and the currency it reports in.
type tree struct {
	scope, scopeID string // "household"|"user"
	householdID    string // forced rates apply for a Household tree
	currency       string
	accounts       []acct
	today          string // the civil date in the tree's time zone (ADR 0020)
}

// treeOf resolves a tree for actor: householdID "" is their personal Accounts (currency optional: the User's
// first Household's Reference currency, else CAD); otherwise the joint Accounts of a Household they belong to,
// in its Reference currency (a different currency is refused).
func (s *Service) treeOf(ctx context.Context, actor, householdID, currency string) (tree, error) {
	if currency != "" {
		if _, err := money.ParseCurrency(currency); err != nil {
			return tree{}, invalid("currency")
		}
	}
	all, err := s.led.Accounts(ctx, actor)
	if err != nil {
		return tree{}, err
	}
	t := tree{scope: "user", scopeID: actor, currency: currency}
	if householdID != "" {
		h, err := s.led.Household(ctx, actor, householdID)
		if err != nil {
			return tree{}, err
		}
		if currency != "" && currency != h.ReferenceCurrency {
			return tree{}, invalid("currency: a Household reports in its Reference currency %s", h.ReferenceCurrency)
		}
		t = tree{scope: "household", scopeID: householdID, householdID: householdID, currency: h.ReferenceCurrency}
	} else if t.currency == "" {
		if t.currency, err = defaultCurrency(ctx, s.st.LedgerRead(), actor); err != nil {
			return tree{}, err
		}
	}
	if t.today, err = s.led.Today(ctx, actor, householdID); err != nil {
		return tree{}, err
	}
	for _, a := range all {
		if a.Archived {
			continue
		}
		if (householdID != "" && a.HouseholdID == householdID) || (householdID == "" && a.OwnerUserID == actor) {
			t.accounts = append(t.accounts, acctOfLedger(a))
		}
	}
	return t, nil
}

// defaultCurrency is a User's personal Reference currency: the one they chose, else their oldest home's, else CAD.
func defaultCurrency(ctx context.Context, l store.Ledger, user string) (string, error) {
	cur, _, err := l.UserPersonal(ctx, user)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return "", err
	}
	if cur != "" {
		return cur, nil
	}
	hs, err := l.HouseholdsOf(ctx, user)
	if err != nil {
		return "", err
	}
	if h, ok := ledger.PersonalDefault(hs); ok {
		return h.ReferenceCurrency, nil
	}
	return DefaultCurrency, nil
}

// writableAccount is an investment Account the actor sees that is not archived: Operations are only recorded,
// changed or deleted on a live Account (reading stays possible).
func (s *Service) writableAccount(ctx context.Context, actor, id string) (acct, error) {
	a, err := s.investmentAccount(ctx, actor, id)
	if err == nil && a.Archived {
		err = conflict("the account is archived")
	}
	return a, err
}

// investmentAccount is an Account of the actor that is an investment Account.
func (s *Service) investmentAccount(ctx context.Context, actor, id string) (acct, error) {
	a, err := s.led.Account(ctx, actor, id)
	if err != nil {
		return acct{}, err
	}
	if a.Type != ledger.Investment {
		return acct{}, invalid("the account is not an investment account")
	}
	return acctOfLedger(a), nil
}

// --- decimals and money

// maxDecimals bounds quantities and prices as entered.
const maxDecimals = 12

var maxMagnitude = decimal.New(1, 15)

// maxValueMinor bounds an amount, a Position's value and its Cost basis (10,000 billion in cents): far enough from
// int64 that thousands of them add up. Beyond it an Operation is refused, and a stored Position is not valued.
const maxValueMinor = 1_000_000_000_000_000

// maxSplitRatio bounds a split either way: no real one comes near a million for one.
var maxSplitRatio = decimal.New(1, 6)

func tooLarge(minor int64) bool { return minor > maxValueMinor || minor < -maxValueMinor }

// plus adds a to total; false, total unchanged, when it does not fit.
func plus(total *money.Amount, a money.Amount) bool {
	sum, err := total.Add(a)
	if err == nil {
		*total = sum
	}
	return err == nil
}

// parsePositive reads a strictly positive decimal with at most maxDecimals decimals.
func parsePositive(name, s string) (decimal.Decimal, error) {
	d, err := decimal.NewFromString(s)
	switch {
	case err != nil || s == "":
		return d, invalid("%s: not a decimal number", name)
	case !d.IsPositive():
		return d, invalid("%s: must be positive", name)
	case d.Exponent() < -maxDecimals || d.GreaterThanOrEqual(maxMagnitude):
		return d, invalid("%s: too many decimals or too large", name)
	}
	return d, nil
}

// roundMinor is d (in whole currency units) as minor units, half to even.
func roundMinor(d decimal.Decimal, code string) (int64, error) {
	c, err := money.ParseCurrency(code)
	if err != nil {
		return 0, err
	}
	b := d.Shift(int32(c.Digits())).RoundBank(0).BigInt()
	if !b.IsInt64() {
		return 0, money.ErrOverflow
	}
	return b.Int64(), nil
}

func amountOf(d decimal.Decimal, code string) (money.Amount, error) {
	m, err := roundMinor(d, code)
	if err != nil {
		return money.Amount{}, err
	}
	return money.New(m, code)
}

func zero(code string) money.Amount {
	a, _ := money.New(0, code) // callers pass validated codes
	return a
}

func wrapMoney(err error) error {
	if errors.Is(err, money.ErrOverflow) {
		return invalid("amount too large")
	}
	return err
}

// --- conversion

// converter converts amounts into a tree's currency with the rates of the day asked.
type converter struct {
	ctx   context.Context
	r     fx.Reader
	hh    string
	ref   string
	today string
	cache map[[2]string]*decimal.Decimal
}

func newConverter(ctx context.Context, l store.Ledger, hh, ref, today string) *converter {
	return &converter{ctx: ctx, r: fx.StoreReader{L: l}, hh: hh, ref: ref, today: today, cache: map[[2]string]*decimal.Decimal{}}
}

// rate is from into the reference currency on date (capped at today); ok is false without a rate.
func (c *converter) rate(from, date string) (decimal.Decimal, bool, error) {
	if from == c.ref {
		return decimal.NewFromInt(1), true, nil
	}
	if date > c.today {
		date = c.today
	}
	k := [2]string{from, date}
	if v, seen := c.cache[k]; seen {
		if v == nil {
			return decimal.Decimal{}, false, nil
		}
		return *v, true, nil
	}
	q, err := fx.Resolve(c.ctx, c.r, c.hh, from, c.ref, date)
	switch {
	case errors.Is(err, fx.ErrNoRate):
		c.cache[k] = nil
		return decimal.Decimal{}, false, nil
	case err != nil:
		return decimal.Decimal{}, false, err
	}
	c.cache[k] = &q.Rate
	return q.Rate, true, nil
}

// convert is a in the reference currency; ok is false when there is no rate (or it overflows).
func (c *converter) convert(a money.Amount, date string) (money.Amount, bool, error) {
	if a.Currency().Code() == c.ref {
		return a, true, nil
	}
	rate, ok, err := c.rate(a.Currency().Code(), date)
	if err != nil || !ok {
		return a, false, err
	}
	out, err := a.Convert(rate, c.ref)
	if errors.Is(err, money.ErrOverflow) {
		return a, false, nil
	}
	return out, err == nil, err
}
