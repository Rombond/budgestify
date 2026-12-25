package portfolio

import (
	"context"
	"errors"
	"sort"

	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// history preloads what valuing a tree on many dates needs (every Operation up to the last date, each Security's
// Prices, once), so a Net worth history replays in memory instead of querying per point.
type history struct {
	l      store.Ledger
	rows   map[string][]store.OperationRow // by Account, in replay order
	ops    map[string][]Operation
	secs   map[string]store.SecurityRow
	prices map[string][]store.PriceRow
	// Accounts whose Positions come from a Connector (ADR 0017): their stored Positions are the holdings of
	// today, and there is no history before it.
	feeds  map[string]store.FeedRow
	stored map[string][]Holding
	// reported are the Operations a Connector told of a fed Account (see loadReported)
	reported map[string][]Operation
	today    string
	values   map[[2]string]money.Amount // (investment Account, date): its stored value (see loadKnown)
	gains    map[[2]string]gained       // the same for what it had cost and gained, on the days that have it
	dates    map[string][]string        // per Account, the dates that have a stored value, sorted (see knownOrEarlier)
}

func newHistory(ctx context.Context, l store.Ledger, accountIDs []string, to, today string) (*history, error) {
	h := &history{l: l, rows: map[string][]store.OperationRow{}, ops: map[string][]Operation{}, secs: map[string]store.SecurityRow{},
		prices: map[string][]store.PriceRow{}, stored: map[string][]Holding{}, dates: map[string][]string{}, today: today}
	var err error
	if h.feeds, err = l.Feeds(ctx, accountIDs); err != nil {
		return nil, err
	}
	for id := range h.feeds {
		if h.stored[id], err = storedHoldings(ctx, l, id); err != nil {
			return nil, err
		}
	}
	rows, err := l.Operations(ctx, store.OperationFilter{AccountIDs: accountIDs, To: to})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		h.rows[r.AccountID] = append(h.rows[r.AccountID], r)
		h.ops[r.AccountID] = append(h.ops[r.AccountID], operationOf(r))
	}
	return h, nil
}

// holdings are the Holdings of an Account on asOf.
func (h *history) holdings(accountID, asOf string) ([]Holding, error) {
	if f, fed := h.feeds[accountID]; fed && asOf >= f.FedSince {
		return h.stored[accountID], nil
	}
	ops := h.ops[accountID]
	n := sort.Search(len(ops), func(i int) bool { return ops[i].Date > asOf })
	return Replay(ops[:n])
}

// traded reports whether the Account has a buy, sale or split on or before asOf.
func (h *history) traded(accountID, asOf string) bool {
	if f, fed := h.feeds[accountID]; fed && asOf >= f.FedSince {
		return true // the Connector's holdings count from the day the feed began; Operations before it
	}
	for _, o := range h.ops[accountID] {
		if o.Date > asOf {
			return false
		}
		if o.Kind == Buy || o.Kind == Sell || o.Kind == Split {
			return true
		}
	}
	return false
}

func (h *history) security(ctx context.Context, id string) (store.SecurityRow, error) {
	if s, ok := h.secs[id]; ok {
		return s, nil
	}
	s, err := h.l.Security(ctx, id)
	if err == nil {
		h.secs[id] = s
	}
	return s, err
}

// price is priceOn from the preloaded data.
func (h *history) price(ctx context.Context, sec store.SecurityRow, accountID, asOf string) (Price, bool, error) {
	ps, ok := h.prices[sec.ID]
	if !ok {
		var err error
		if ps, err = h.l.Prices(ctx, sec.ID, "", ""); err != nil {
			return Price{}, false, err
		}
		h.prices[sec.ID] = ps
	}
	if n := sort.Search(len(ps), func(i int) bool { return ps[i].Date > asOf }); n > 0 {
		return Price{Date: ps[n-1].Date, Price: ps[n-1].Price, Source: ps[n-1].Source, TradingPrice: ps[n-1].TradingPrice}, true, nil
	}
	rows := h.rows[accountID]
	for i := len(rows) - 1; i >= 0; i-- {
		if r := rows[i]; r.SecurityID == sec.ID && r.Date <= asOf && r.Price != "" && (r.Kind == string(Buy) || r.Kind == string(Sell)) {
			return Price{Date: r.Date, Price: r.Price, Source: SourceOperation}, true, nil
		}
	}
	if sec.Kind == KindCash {
		return Price{Date: asOf, Price: "1", Source: SourceCash}, true, nil
	}
	return Price{}, false, nil
}

// loadKnown reads the stored values of the investment Accounts up to today, beyond the dates asked for on both sides:
// a missing day is filled from its neighbours (see knownOrEarlier), whatever the range shown. Every Account of the tree is read, fed or
// not: the value stored on a day is that Account's history whatever the feed's state today (issue #147), so an
// Account whose bank was unlinked, or linked again after a failure, keeps its past.
func (h *history) loadKnown(ctx context.Context, accountIDs []string) error {
	h.values = map[[2]string]money.Amount{}
	h.gains = map[[2]string]gained{}
	h.dates = map[string][]string{}
	rows, err := h.l.AccountValues(ctx, accountIDs, "", h.today)
	for _, r := range rows {
		a, err := money.New(r.Minor, r.Currency)
		if err != nil {
			return err
		}
		h.values[[2]string{r.AccountID, r.Date}] = a
		if r.Cost != nil && r.Gain != nil {
			cost, cerr := money.New(*r.Cost, r.Currency)
			gain, gerr := money.New(*r.Gain, r.Currency)
			if err := errors.Join(cerr, gerr); err != nil {
				return err
			}
			h.gains[[2]string{r.AccountID, r.Date}] = gained{cost, gain}
		}
		h.dates[r.AccountID] = append(h.dates[r.AccountID], r.Date)
	}
	for id := range h.dates {
		sort.Strings(h.dates[id])
	}
	return err
}

// gained is what the Positions of an Account had cost and gained on a day, in its own currency.
type gained struct{ cost, gain money.Amount }

// known is the stored value of a fed Account on a date.
func (h *history) known(account, date string) (money.Amount, bool) {
	if h == nil {
		return money.Amount{}, false
	}
	a, ok := h.values[[2]string{account, date}]
	return a, ok
}

// knownOrEarlier is the stored value of an Account on a date, or the latest one stored before it when the day is
// a gap (the server was off): a later day has a stored value, or the Account is fed now. After the last stored value
// of an Account no longer fed, there is none: its Operations and balance count again (issue #147).
func (h *history) knownOrEarlier(account, date string) (money.Amount, bool) {
	day, ok := h.knownDay(account, date)
	if !ok {
		return money.Amount{}, false
	}
	return h.known(account, day)
}

// knownDay is the day whose stored value stands for date (see knownOrEarlier).
func (h *history) knownDay(account, date string) (string, bool) {
	if h == nil {
		return "", false
	}
	if _, ok := h.values[[2]string{account, date}]; ok {
		return date, true
	}
	dates := h.dates[account]
	_, fed := h.feeds[account]
	// i-1 is the latest stored date strictly before date, i the first one after it
	if i := sort.Search(len(dates), func(i int) bool { return dates[i] >= date }); i > 0 && (i < len(dates) || fed) {
		return dates[i-1], true
	}
	return "", false
}

// onlyKnownToSnapshot: on date every fed Account was fed already and none has a value of its own, so a whole-tree
// snapshot of the time before those is the best record of what the investments were worth.
func (h *history) onlyKnownToSnapshot(date string) bool {
	for id, f := range h.feeds {
		if _, ok := h.known(id, date); ok || f.FedSince > date {
			return false
		}
	}
	return len(h.feeds) > 0
}
