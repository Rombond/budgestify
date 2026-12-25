package portfolio

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// NetWorth is assets + investments - liabilities of a tree on a date, in Currency. Liabilities are the
// negative balances of credit card, loan and line of credit Accounts (a positive balance there is an asset);
// every other non-investment Account is an asset; an investment Account counts as its valued Positions, or as
// its balance while it has no buy, sale or split. Incomplete lists the Accounts left out (partly) for want of
// a Price or an exchange rate, or because their amounts are too large to add up.
type NetWorth struct {
	Currency, Date                   string
	Assets, Investments, Liabilities money.Amount
	Total                            money.Amount
	Incomplete                       []string
}

func isLiabilityType(t string) bool {
	return t == string(ledger.CreditCard) || t == string(ledger.Loan) || t == string(ledger.LineOfCredit)
}

func (s *Service) netWorthOf(ctx context.Context, l store.Ledger, t tree, date string, hist *history) (NetWorth, error) {
	nw := NetWorth{Currency: t.currency, Date: date, Assets: zero(t.currency), Investments: zero(t.currency),
		Liabilities: zero(t.currency), Total: zero(t.currency), Incomplete: []string{}}
	conv := newConverter(ctx, l, t.householdID, t.currency, t.today)
	bals, err := l.AccountBalances(ctx, ids(t.accounts), date)
	if err != nil {
		return nw, err
	}
	bal := map[string]store.BalanceRow{}
	for _, b := range bals {
		bal[b.AccountID] = b
	}
	var invIDs []string
	for _, a := range t.accounts {
		if a.Type == string(ledger.Investment) {
			invIDs = append(invIDs, a.ID)
		}
	}
	traded := map[string]bool{}
	if hist != nil {
		for _, id := range invIDs {
			traded[id] = hist.traded(id, date)
		}
	} else if len(invIDs) > 0 {
		ops, err := l.Operations(ctx, store.OperationFilter{AccountIDs: invIDs, To: date})
		if err != nil {
			return nw, err
		}
		for _, o := range ops {
			if o.Kind == string(Buy) || o.Kind == string(Sell) || o.Kind == string(Split) {
				traded[o.AccountID] = true
			}
		}
	}
	feeds, err := l.Feeds(ctx, invIDs)
	if err != nil {
		return nw, err
	}
	for id, f := range feeds { // a Connector's holdings count from the day its feed began; Operations decide before
		if date >= f.FedSince {
			traded[id] = true
		}
	}
	// add adds c while every figure, Total included, still fits: their magnitudes together do.
	magnitude := zero(t.currency)
	add := func(into *money.Amount, c money.Amount) bool {
		abs := c
		if c.Minor() < 0 {
			var err error
			if abs, err = money.MulRatio(c, -1, 1); err != nil {
				return false
			}
		}
		return plus(&magnitude, abs) && plus(into, c)
	}
	for _, a := range t.accounts {
		a := a
		incomplete := func() { nw.Incomplete = append(nw.Incomplete, a.ID) }
		if a.Type == string(ledger.Investment) {
			// what was stored that day is the Account's history, whatever the feed's state today: an Account whose
			// bank was unlinked, or linked again after a failure, keeps its past (issue #147)
			if known, ok := hist.knownOrEarlier(a.ID, date); ok && date < t.today {
				c, ok, err := conv.convert(known, date)
				if err != nil {
					return nw, err
				}
				if ok {
					if !add(&nw.Investments, c) {
						incomplete()
					}
					continue
				}
			}
			if traded[a.ID] {
				v, err := s.valueAccount(ctx, l, conv, hist, a, date)
				if err != nil {
					return nw, err
				}
				added := add(&nw.Investments, v.Value)
				if f, fed := feeds[a.ID]; !added || v.Incomplete > 0 || (fed && date >= t.today && s.staleFeed(f)) {
					incomplete() // (a snapshot older than StaleFeedAfter is not trusted as complete)
				}
				continue
			}
			// no stored value for this day and no feed: the balance below stands in
		}
		if bal[a.ID].Overflow {
			incomplete()
			continue
		}
		own, err := money.New(bal[a.ID].Minor, a.Currency)
		if err != nil {
			return nw, err
		}
		liability := isLiabilityType(a.Type) && own.Minor() < 0
		if liability {
			if own, err = money.MulRatio(own, -1, 1); err != nil {
				incomplete()
				continue
			}
		}
		c, ok, err := conv.convert(own, date)
		if err != nil {
			return nw, err
		}
		if !ok {
			incomplete()
			continue
		}
		into := &nw.Assets
		switch {
		case liability:
			into = &nw.Liabilities
		case a.Type == string(ledger.Investment):
			into = &nw.Investments
		}
		if !add(into, c) {
			incomplete()
		}
	}
	sum, err := nw.Assets.Add(nw.Investments)
	if err == nil {
		nw.Total, err = sum.Sub(nw.Liabilities)
	}
	return nw, wrapMoney(err)
}

// NetWorth is the Net worth of a tree on date ("" = today): the actor's personal Accounts (householdID ""), or
// the joint Accounts of one of their Households. currency as for Portfolio.
func (s *Service) NetWorth(ctx context.Context, actor, householdID, date, currency string) (NetWorth, error) {
	t, err := s.treeOf(ctx, actor, householdID, currency)
	if err != nil {
		return NetWorth{}, err
	}
	if date, err = t.valueDate(date); err != nil {
		return NetWorth{}, err
	}
	return s.netWorthOf(ctx, s.st.LedgerRead(), t, date, nil)
}

// Intervals of a Net worth history.
const (
	IntervalDay   = "day"
	IntervalMonth = "month"
)

// EarliestDate is the first date a tree has data (an Account's creation, a Transaction or an Operation), capped so
// that a history from it to today stays within MaxDayPoints or MaxMonthPoints for interval; today when it has none.
func (s *Service) EarliestDate(ctx context.Context, actor, householdID, interval string) (string, error) {
	t, err := s.treeOf(ctx, actor, householdID, "")
	if err != nil {
		return "", err
	}
	today := t.today
	first, err := s.st.LedgerRead().EarliestDataDate(ctx, ids(t.accounts))
	if err != nil || first == "" || first > today {
		return today, err
	}
	end, _ := time.Parse(time.DateOnly, today)
	var floor time.Time
	if interval == IntervalDay {
		floor = end.AddDate(0, 0, -(MaxDayPoints - 2))
	} else {
		floor = time.Date(end.Year(), end.Month()-time.Month(MaxMonthPoints-2), 1, 0, 0, 0, 0, time.UTC)
	}
	if d, perr := time.Parse(time.DateOnly, first); perr != nil || d.Before(floor) {
		return floor.Format(time.DateOnly), nil
	}
	return first, nil
}

// NetWorthHistory is the Net worth of a tree at each day (IntervalDay) or month end (IntervalMonth) from..to
// ("" to = today, "" from = a year earlier), plus the last day itself. Every day is computed
// from the ledger as it is now; only an investment Account takes the value stored that day while a Connector fed it. At most MaxDayPoints (day) or MaxMonthPoints (month) points (ErrTooManyItems). The Operations and Prices are loaded once and replayed in memory.
func (s *Service) NetWorthHistory(ctx context.Context, actor, householdID, from, to, interval, currency string) ([]NetWorth, error) {
	t, err := s.treeOf(ctx, actor, householdID, currency)
	if err != nil {
		return nil, err
	}
	if to, err = t.valueDate(to); err != nil {
		return nil, err
	}
	end, _ := time.Parse(time.DateOnly, to)
	if from == "" {
		from = end.AddDate(-1, 0, 0).Format(time.DateOnly)
	}
	if !validDate(from) || from > to {
		return nil, invalid("from: a date YYYY-MM-DD not after to")
	}
	if interval == "" {
		interval = IntervalMonth
	}
	if interval != IntervalDay && interval != IntervalMonth {
		return nil, invalid("interval")
	}
	start, _ := time.Parse(time.DateOnly, from)
	var dates []string
	switch interval {
	case IntervalDay:
		if end.Sub(start) > time.Duration(MaxDayPoints-1)*24*time.Hour {
			return nil, ledger.ErrTooManyItems
		}
		for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
			dates = append(dates, d.Format(time.DateOnly))
		}
	default:
		for d := time.Date(start.Year(), start.Month()+1, 0, 0, 0, 0, 0, time.UTC); d.Before(end); d = time.Date(d.Year(), d.Month()+2, 0, 0, 0, 0, 0, time.UTC) {
			if !d.Before(start) {
				dates = append(dates, d.Format(time.DateOnly))
			}
			if len(dates) >= MaxMonthPoints {
				return nil, ledger.ErrTooManyItems
			}
		}
		dates = append(dates, to)
	}
	l := s.st.LedgerRead()
	snaps, err := l.Snapshots(ctx, t.scope, t.scopeID, t.currency, from, to)
	if err != nil {
		return nil, err
	}
	stored := map[string]store.SnapshotRow{}
	for _, sn := range snaps {
		stored[sn.Date] = sn
	}
	var invIDs []string
	for _, a := range t.accounts {
		if a.Type == string(ledger.Investment) {
			invIDs = append(invIDs, a.ID)
		}
	}
	hist, err := newHistory(ctx, l, invIDs, to, t.today)
	if err != nil {
		return nil, err
	}
	if err := hist.loadKnown(ctx, invIDs); err != nil {
		return nil, err
	}
	out := make([]NetWorth, 0, len(dates))
	for _, d := range dates {
		nw, err := s.netWorthOf(ctx, l, t, d, hist)
		if err != nil {
			return nil, err
		}
		if sn, ok := stored[d]; ok && d < t.today && hist.onlyKnownToSnapshot(d) {
			inv, err := money.New(sn.InvestmentsMinor, t.currency)
			if err != nil {
				return nil, err
			}
			total, err := nw.Assets.Add(inv)
			if err == nil {
				total, err = total.Sub(nw.Liabilities)
			}
			if err == nil { // out of range: the value computed above stays
				nw.Investments, nw.Total = inv, total
			}
		}
		out = append(out, nw)
	}
	return out, nil
}

// Snapshot stores what every investment Account fed by a Connector is worth today, in its own currency: the part of a
// Net worth or gain history that cannot be computed later, since past Positions are not kept. Idempotent per day: it replaces.
func (s *Service) Snapshot(ctx context.Context) error {
	l := s.st.LedgerRead()
	hs, err := l.HouseholdIDs(ctx)
	if err != nil {
		return err
	}
	us, err := l.UserIDs(ctx)
	if err != nil {
		return err
	}
	var trees []tree
	for _, h := range hs {
		row, err := l.Household(ctx, h)
		if err != nil {
			return err
		}
		rows, err := l.Accounts(ctx, "", []string{h})
		if err != nil {
			return err
		}
		trees = append(trees, treeOfRows(tree{scope: "household", scopeID: h, householdID: h, currency: row.ReferenceCurrency,
			today: s.led.TodayInHousehold(row)}, rows))
	}
	for _, u := range us {
		cur, err := ledger.PersonalCurrency(ctx, l, u)
		if err != nil {
			return err
		}
		rows, err := l.Accounts(ctx, u, nil)
		if err != nil {
			return err
		}
		day, err := s.led.Today(ctx, u, "")
		if err != nil {
			return err
		}
		trees = append(trees, treeOfRows(tree{scope: "user", scopeID: u, currency: cur, today: day}, rows))
	}
	now := s.now().Unix()
	var failed []error
	for _, t := range trees {
		if len(t.accounts) == 0 {
			continue
		}
		if err := s.snapshotTree(ctx, l, t, now); err != nil {
			slog.ErrorContext(ctx, "account value snapshot failed", "scope", t.scope, "id", t.scopeID, "date", t.today, "err", err)
			failed = append(failed, fmt.Errorf("%s %s: %w", t.scope, t.scopeID, err))
		}
	}
	return errors.Join(failed...)
}

func (s *Service) snapshotTree(ctx context.Context, l store.Ledger, t tree, now int64) error {
	feeds, err := l.Feeds(ctx, ids(t.accounts))
	if err != nil {
		return err
	}
	var rows []store.AccountValueRow
	for _, a := range t.accounts {
		f, fed := feeds[a.ID]
		if !fed || s.staleFeed(f) {
			continue
		}
		v, err := s.valueAccount(ctx, l, newConverter(ctx, l, t.householdID, a.Currency, t.today), nil, a, t.today)
		if err != nil {
			return err
		}
		if v.Incomplete == 0 {
			cost, gain := v.Cost.Minor(), v.Gain.Minor()
			rows = append(rows, store.AccountValueRow{AccountID: a.ID, Date: t.today, Currency: a.Currency, Minor: v.Value.Minor(),
				Cost: &cost, Gain: &gain, CreatedAt: now})
		}
	}
	if len(rows) == 0 {
		return nil
	}
	return s.st.LedgerWrite(ctx, func(w store.Ledger) error {
		for _, r := range rows {
			if err := w.PutAccountValue(ctx, r); err != nil {
				return err
			}
		}
		return nil
	})
}

func treeOfRows(t tree, rows []store.AccountRow) tree {
	for _, r := range rows {
		if !r.Archived {
			t.accounts = append(t.accounts, acctOfRow(r))
		}
	}
	return t
}
