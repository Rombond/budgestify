package portfolio

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/Rombond/budgestify/backend/internal/connector"
	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Holdings snapshot import (ADR 0017). An Account fed by a Connector has its Positions replaced, as a whole, by
// each snapshot; its Operations stay (they still count for Contribution room, dividends and so on) but those that
// would move Positions are refused while the feed lasts. The Connector's prices become Prices of source
// "connector" on the date it reports.

// StaleFeedAfter is the age past which a Holdings snapshot is flagged stale (and its Account left out of Net
// worth's completeness).
const StaleFeedAfter = 7 * 24 * time.Hour

// staleFeed reports whether the feed's snapshot is older than StaleFeedAfter.
func (s *Service) staleFeed(f store.FeedRow) bool {
	return s.now().Sub(time.Unix(f.SyncedAt, 0)) > StaleFeedAfter
}

// MaxHoldingsPerAccount bounds one snapshot of one Account.
const MaxHoldingsPerAccount = 500

// HoldingsResult is what applying a snapshot to one Account did.
type HoldingsResult struct {
	Positions int // open Positions after the snapshot
	Skipped   int // holdings left out: unsupported, no usable symbol or quantity
	// Reasons counts the skipped ones by reason (SkipNoCurrency, SkipNoSymbol, SkipBadQuantity).
	Reasons map[string]int
}

// Reasons a holding is left out of a snapshot (the adapter's connector.SkipNoCurrency too).
const (
	SkipNoSymbol    = "no_symbol"
	SkipBadQuantity = "bad_quantity"
)

// ErrTooManyHoldings: a snapshot holds more than MaxHoldingsPerAccount for one Account.
var ErrTooManyHoldings = fmt.Errorf("%w: too many holdings in one account", ledger.ErrTooManyItems)

// ErrConnectionGone: the bank connection was unlinked, or no longer maps the Account, while its snapshot was
// being applied: nothing is written.
var ErrConnectionGone = fmt.Errorf("%w: the bank connection no longer feeds this account", ledger.ErrConflict)

// securityKind maps Plaid's security type onto the catalogue's kinds (fixed income and the rest take the
// closest: a bond fund-like holding is a fund, anything unknown a stock).
func securityKind(typ string, cash bool) string {
	switch {
	case cash || typ == "cash":
		return KindCash
	}
	switch typ {
	case "etf":
		return KindETF
	case "mutual fund", "fixed income":
		return KindFund
	case "cryptocurrency":
		return KindCrypto
	}
	return KindStock
}

// holdingSymbol is the catalogue symbol of a holding: the ticker, else the ISIN, else the CUSIP; cash is
// CASH-<currency> (the provider's CUR:CAD does not fit a symbol). "" when none is usable.
func holdingSymbol(h connector.Holding) string {
	if securityKind(h.Type, h.Cash) == KindCash {
		return "CASH-" + strings.ToUpper(h.Currency)
	}
	for _, c := range []string{h.Ticker, h.ISIN, h.CUSIP} {
		if c = strings.ToUpper(strings.TrimSpace(c)); symbolPattern.MatchString(c) {
			return c
		}
	}
	return ""
}

type fedPosition struct {
	sec     store.SecurityRow
	qty     decimal.Decimal
	cost    int64
	unknown bool
	price   string
	date    string
}

// ApplyHoldings makes the Positions of accountID (an investment Account of actor that is not archived) exactly the
// snapshot's holdings for it, in one transaction, and marks the Account as fed by connectionID. Securities are
// created or found among the Account owner's (reported); prices become connector Prices. An Account that was not fed yet has
// its Operation-derived Positions replaced: the Operations are kept but ignored for Positions from now on.
func (s *Service) ApplyHoldings(ctx context.Context, actor, connectionID, accountID string, hs []connector.Holding) (HoldingsResult, error) {
	a, err := s.writableAccount(ctx, actor, accountID)
	if err != nil {
		return HoldingsResult{}, err
	}
	if len(hs) > MaxHoldingsPerAccount {
		return HoldingsResult{}, ErrTooManyHoldings
	}
	today, err := s.todayOf(ctx, a.OwnerUserID, a.HouseholdID)
	if err != nil {
		return HoldingsResult{}, err
	}
	now := s.now().Unix()
	res := HoldingsResult{Reasons: map[string]int{}}
	skip := func(reason string) {
		res.Skipped++
		res.Reasons[reason]++
	}
	by := map[string]*fedPosition{}
	var order []string
	for _, h := range hs {
		sym := holdingSymbol(h)
		q, qerr := decimal.NewFromString(h.Quantity)
		cur, cerr := money.ParseCurrency(h.Currency)
		cash := securityKind(h.Type, h.Cash) == KindCash
		switch {
		case h.Unsupported != "":
			skip(h.Unsupported)
			continue
		case cerr != nil:
			skip(connector.SkipNoCurrency)
			continue
		case sym == "":
			skip(SkipNoSymbol)
			continue
		case qerr != nil:
			skip(SkipBadQuantity)
			continue
		}
		q = q.Round(maxDecimals)
		// negative quantities are kept for cash only (a margin or overdrawn balance is a liability)
		if q.IsZero() || (!cash && q.IsNegative()) || q.Abs().GreaterThanOrEqual(maxMagnitude) {
			skip(SkipBadQuantity)
			continue
		}
		k := sym + "/" + cur.Code()
		p := by[k]
		if p == nil {
			name := strings.TrimSpace(h.Name)
			if name == "" || securityKind(h.Type, h.Cash) == KindCash {
				name = sym
				if securityKind(h.Type, h.Cash) == KindCash {
					name = "Cash (" + cur.Code() + ")"
				}
			}
			if r := []rune(name); len(r) > 200 {
				name = string(r[:200])
			}
			p = &fedPosition{sec: store.SecurityRow{Symbol: sym, Name: name, Currency: cur.Code(), Kind: securityKind(h.Type, h.Cash),
				ISIN: validID(h.ISIN, 12), CUSIP: validID(h.CUSIP, 9)}}
			by[k] = p
			order = append(order, k)
		}
		p.qty = p.qty.Add(q)
		switch {
		case cash: // cash costs what it is worth: its quantity (negative for an overdrawn balance)
			m, err := roundMinor(q, cur.Code())
			sum, ok := sum(p.cost, m)
			if err != nil || !ok {
				p.unknown = true
			}
			p.cost = sum
		case h.CostBasis == nil || h.CostBasis.Minor() < 0 || h.CostBasis.Currency().Code() != cur.Code():
			p.unknown = true
		default:
			sum, ok := sum(p.cost, h.CostBasis.Minor())
			if !ok {
				p.unknown = true
			}
			p.cost = sum
		}
		if pr, date, ok := priceOf(h, today); ok && (p.date == "" || date >= p.date) {
			p.price, p.date = pr, date
		}
	}
	err = s.st.LedgerWrite(ctx, func(l store.Ledger) error {
		// the connection may have been unlinked, or the bank account remapped, while the snapshot was fetched
		if mapped, err := l.ConnectionMapsAccount(ctx, connectionID, a.ID); err != nil || !mapped {
			if err == nil {
				err = ErrConnectionGone
			}
			return err
		}
		var rows []store.PositionRow
		var prices []store.PriceRow
		asOf := ""
		for _, k := range order {
			p := by[k]
			sec, err := reported(ctx, l, a, actor, p.sec, now)
			if err != nil {
				return err
			}
			cost := p.cost
			if p.unknown {
				cost = 0
			}
			costCurrency := p.sec.Currency
			if sec.TradingCurrency != "" && p.price != "" {
				known, err := l.PriceOnOrBefore(ctx, sec.ID, p.date)
				if err != nil && !errors.Is(err, store.ErrNotFound) {
					return err
				}
				if mislabelled(p.price, known.Price, known.TradingPrice) && sameDigits(costCurrency, sec.TradingCurrency) {
					costCurrency = sec.TradingCurrency
				}
			}
			rows = append(rows, store.PositionRow{AccountID: a.ID, SecurityID: sec.ID, Quantity: p.qty.String(), CostBasisMinor: cost,
				Currency: costCurrency, UpdatedAt: now, CostUnknown: p.unknown})
			// a Security quoted in another currency (ADR 0019) gets its Prices from the provider only: the
			// Connector labels its price with the holding's currency, which is then not what the number is in
			if p.price != "" && sec.Kind != KindCash {
				// the snapshot's date, whether its Price is stored or not
				if p.date > asOf {
					asOf = p.date
				}
				if sec.TradingCurrency == "" {
					prices = append(prices, store.PriceRow{SecurityID: sec.ID, Date: p.date, Price: p.price})
				}
			}
		}
		if asOf == "" {
			asOf = today
		}
		if err := l.PutConnectorPrices(ctx, prices); err != nil {
			return err
		}
		if err := l.ReplacePositions(ctx, a.ID, rows); err != nil {
			return err
		}
		res.Positions = len(rows)
		return l.PutFeed(ctx, store.FeedRow{AccountID: a.ID, ConnectionID: connectionID, AsOf: asOf, SyncedAt: now, FedSince: today})
	})
	return res, err
}

// mislabelled tells whether a Connector's price, labelled with the holding's currency, is in fact in the one the Security
// trades in: it is nearer to the trading price than to the converted one. Its cost is then in that currency too (ADR 0019).
func mislabelled(reported, price, trading string) bool {
	r, rerr := decimal.NewFromString(reported)
	p, perr := decimal.NewFromString(price)
	t, terr := decimal.NewFromString(trading)
	if rerr != nil || perr != nil || terr != nil || !r.IsPositive() || !p.IsPositive() || !t.IsPositive() {
		return false
	}
	off := func(x decimal.Decimal) decimal.Decimal { return decimal.Max(r.Div(x), x.Div(r)) }
	return off(t).LessThan(off(p))
}

// sameDigits: an amount in minor units of a reads the same in b.
func sameDigits(a, b string) bool {
	x, xerr := money.ParseCurrency(a)
	y, yerr := money.ParseCurrency(b)
	return xerr == nil && yerr == nil && x.Digits() == y.Digits()
}

// reported is the Security of a's owner for what a Connector reports, created when they have none. What it says of the
// kind wins over what was typed, and so does its name when another Member typed it: the value depends on it (cash is worth 1).
func reported(ctx context.Context, l store.Ledger, a acct, actor string, in store.SecurityRow, now int64) (store.SecurityRow, error) {
	have, err := l.SecuritiesBySymbol(ctx, a.OwnerUserID, a.HouseholdID, in.Symbol, in.Currency)
	if err != nil {
		return in, err
	}
	if len(have) == 0 {
		in.ID, in.OwnerUserID, in.HouseholdID = newID(), a.OwnerUserID, a.HouseholdID
		in.CreatedBy, in.CreatedAt, in.Source = actor, now, "connector"
		return in, l.InsertSecurity(ctx, in)
	}
	// that kind, else one a Connector reported as another (two banks may not agree on stock or ETF), else a typed one
	sec := have[0]
	for _, s := range have {
		if s.Kind == in.Kind || (s.Source == "connector" && sec.Kind != in.Kind) {
			sec = s
		}
	}
	if sec.Source != "connector" && (sec.Kind != in.Kind || sec.CreatedBy != actor) {
		if sec.CreatedBy != actor {
			sec.Name = in.Name
		}
		sec.Kind, sec.Source = in.Kind, "connector"
		if err := l.SetSecurityFromConnector(ctx, sec.ID, sec.Name, sec.Kind); err != nil {
			return sec, err
		}
	}
	if (in.ISIN != "" && sec.ISIN == "") || (in.CUSIP != "" && sec.CUSIP == "") {
		return sec, l.FillSecurityIDs(ctx, sec.ID, in.ISIN, in.CUSIP)
	}
	return sec, nil
}

// validID keeps an ISIN or CUSIP only when it is alphanumeric and at most n characters.
func validID(s string, n int) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	if s == "" || len(s) > n {
		return ""
	}
	for _, r := range s {
		if (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
			return ""
		}
	}
	return s
}

// priceOf is the usable price of a holding and its date (never in the future; today when it gave none); ok is
// false for none, a non-positive one, or one with more than maxDecimals decimals or too large.
func priceOf(h connector.Holding, today string) (string, string, bool) {
	if h.Price == "" {
		return "", "", false
	}
	d, err := decimal.NewFromString(h.Price)
	if err != nil || !d.IsPositive() || d.GreaterThanOrEqual(maxMagnitude) {
		return "", "", false
	}
	d = d.Round(maxDecimals)
	if d.IsZero() {
		return "", "", false
	}
	date := h.PriceAsOf
	if !validDate(date) || date > today {
		date = today
	}
	return d.String(), date, true
}

// ReleaseHoldingsIn returns the Accounts a connection fed to their Operations, inside l's transaction: the feed
// goes and their Positions are rebuilt from the Operations (none: empty). Called as the connection is unlinked,
// in the same transaction as its deletion.
func (s *Service) ReleaseHoldingsIn(ctx context.Context, l store.Ledger, connectionID string) error {
	fs, err := l.FeedsOfConnection(ctx, connectionID)
	if err != nil {
		return err
	}
	for _, f := range fs {
		if err := s.release(ctx, l, f.AccountID); err != nil {
			return err
		}
	}
	return nil
}

// ReleaseAccount does the same for one Account (its bank account was ignored or remapped).
func (s *Service) ReleaseAccount(ctx context.Context, accountID string) error {
	return s.st.LedgerWrite(ctx, func(l store.Ledger) error { return s.release(ctx, l, accountID) })
}

func (s *Service) release(ctx context.Context, l store.Ledger, accountID string) error {
	if err := l.DeleteFeed(ctx, accountID); err != nil {
		return err
	}
	// what the bank reported goes with it: linked again, it reports them again under other ids
	if err := l.DeleteReportedOperations(ctx, accountID, "", nil); err != nil {
		return err
	}
	err := s.recompute(ctx, l, accountID)
	if errors.Is(err, ledger.ErrConflict) { // ignored Operations that no longer add up: no Positions rather than stale ones
		return l.ReplacePositions(ctx, accountID, nil)
	}
	return err
}

// ReleaseFeedsExcept releases every Account fed by a connection that is not a live one of provider ("" when no
// connection service runs: every feed). At startup it keeps Accounts from staying locked to a connector that is not
// running (Plaid credentials removed, or the development connector switched on); a snapshot restores them once the
// connector is back. It returns how many Accounts were released.
func (s *Service) ReleaseFeedsExcept(ctx context.Context, provider string) (int, error) {
	n := 0
	err := s.st.LedgerWrite(ctx, func(l store.Ledger) error {
		fs, err := l.FeedsNotOfProvider(ctx, provider)
		for _, f := range fs {
			if err != nil {
				break
			}
			err = s.release(ctx, l, f.AccountID)
			n++
		}
		return err
	})
	return n, err
}
