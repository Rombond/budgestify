package portfolio

import (
	"context"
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
	today  string
	values map[[2]string]money.Amount // (fed Account, date): its stored value (see loadKnown)
}

func newHistory(ctx context.Context, l store.Ledger, accountIDs []string, to, today string) (*history, error) {
	h := &history{l: l, rows: map[string][]store.OperationRow{}, ops: map[string][]Operation{}, secs: map[string]store.SecurityRow{},
		prices: map[string][]store.PriceRow{}, stored: map[string][]Holding{}, today: today}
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

// loadKnown reads the stored values of the fed Accounts from..to.
func (h *history) loadKnown(ctx context.Context, from, to string) error {
	h.values = map[[2]string]money.Amount{}
	var fed []string
	for id := range h.feeds {
		fed = append(fed, id)
	}
	rows, err := h.l.AccountValues(ctx, fed, from, to)
	for _, r := range rows {
		a, err := money.New(r.Minor, r.Currency)
		if err != nil {
			return err
		}
		h.values[[2]string{r.AccountID, r.Date}] = a
	}
	return err
}

// known is the stored value of a fed Account on a date.
func (h *history) known(account, date string) (money.Amount, bool) {
	if h == nil {
		return money.Amount{}, false
	}
	a, ok := h.values[[2]string{account, date}]
	return a, ok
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
