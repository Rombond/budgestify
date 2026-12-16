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
// a Price or an exchange rate.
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
	bal := map[string]int64{}
	for _, b := range bals {
		bal[b.AccountID] = b.Minor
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
	for _, a := range t.accounts {
		a := a
		incomplete := func() { nw.Incomplete = append(nw.Incomplete, a.ID) }
		if a.Type == string(ledger.Investment) && traded[a.ID] {
			v, err := s.valueAccount(ctx, l, conv, hist, a, date)
			if err != nil {
				return nw, err
			}
			if f, fed := feeds[a.ID]; v.Incomplete > 0 || (fed && date >= t.today && s.staleFeed(f)) {
				incomplete() // (a snapshot older than StaleFeedAfter is not trusted as complete)
			}
			if nw.Investments, err = nw.Investments.Add(v.Value); err != nil {
				return nw, wrapMoney(err)
			}
			continue
		}
		own, err := money.New(bal[a.ID], a.Currency)
		if err != nil {
			return nw, err
		}
		liability := isLiabilityType(a.Type) && own.Minor() < 0
		if liability {
			own, err = money.New(-own.Minor(), a.Currency)
			if err != nil {
				return nw, wrapMoney(err)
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
		switch {
		case liability:
			nw.Liabilities, err = nw.Liabilities.Add(c)
		case a.Type == string(ledger.Investment):
			nw.Investments, err = nw.Investments.Add(c)
		default:
			nw.Assets, err = nw.Assets.Add(c)
		}
		if err != nil {
			return nw, wrapMoney(err)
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
// ("" to = today, "" from = a year earlier), plus the last day itself. A day with a stored snapshot (taken by
// the daily job, in that currency) uses it, except today; any other day is computed from the ledger as it is
// now. At most MaxDayPoints (day) or MaxMonthPoints (month) points (ErrTooManyItems). The Operations and Prices are loaded once and replayed in memory.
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
	out := make([]NetWorth, 0, len(dates))
	for _, d := range dates {
		if sn, ok := stored[d]; ok && d < t.today {
			out = append(out, snapshotNetWorth(sn))
			continue
		}
		nw, err := s.netWorthOf(ctx, l, t, d, hist)
		if err != nil {
			return nil, err
		}
		out = append(out, nw)
	}
	return out, nil
}

func snapshotNetWorth(sn store.SnapshotRow) NetWorth {
	a, _ := money.New(sn.AssetsMinor, sn.Currency) // stored currencies were validated on write
	i, _ := money.New(sn.InvestmentsMinor, sn.Currency)
	li, _ := money.New(sn.LiabilitiesMinor, sn.Currency)
	t, _ := money.New(sn.AssetsMinor+sn.InvestmentsMinor-sn.LiabilitiesMinor, sn.Currency)
	return NetWorth{Currency: sn.Currency, Date: sn.Date, Assets: a, Investments: i, Liabilities: li, Total: t, Incomplete: []string{}}
}

// Snapshot stores today's Net worth of every Household (joint Accounts, its Reference currency) and of every
// User with Accounts (personal Accounts, see Portfolio for the currency). Idempotent per day: it replaces.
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
		cur, err := defaultCurrency(ctx, l, u)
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
		today := t.today
		day, _ := time.Parse(time.DateOnly, today)
		yesterday := day.AddDate(0, 0, -1).Format(time.DateOnly)
		// the first run of a day also covers the day before, which the job may have missed (down, or not yet
		// started): computed from the ledger as it is now
		dates := []string{today}
		if have, err := l.Snapshots(ctx, t.scope, t.scopeID, t.currency, yesterday, yesterday); err == nil && len(have) == 0 {
			dates = []string{yesterday, today}
		}
		for _, date := range dates {
			if err := s.snapshotOne(ctx, l, t, date, now); err != nil {
				slog.ErrorContext(ctx, "net worth snapshot failed", "scope", t.scope, "id", t.scopeID, "date", date, "err", err)
				failed = append(failed, fmt.Errorf("%s %s: %w", t.scope, t.scopeID, err))
			}
		}
	}
	return errors.Join(failed...)
}

func (s *Service) snapshotOne(ctx context.Context, l store.Ledger, t tree, date string, now int64) error {
	nw, err := s.netWorthOf(ctx, l, t, date, nil)
	if err != nil {
		return err
	}
	sn := store.SnapshotRow{Scope: t.scope, ScopeID: t.scopeID, Date: date, Currency: t.currency,
		AssetsMinor: nw.Assets.Minor(), InvestmentsMinor: nw.Investments.Minor(), LiabilitiesMinor: nw.Liabilities.Minor(), CreatedAt: now}
	return s.st.LedgerWrite(ctx, func(w store.Ledger) error { return w.PutSnapshot(ctx, sn) })
}

func treeOfRows(t tree, rows []store.AccountRow) tree {
	for _, r := range rows {
		if !r.Archived {
			t.accounts = append(t.accounts, acctOfRow(r))
		}
	}
	return t
}
