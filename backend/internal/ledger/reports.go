package ledger

import (
	"context"
	"slices"
	"sort"

	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/reports"
	"github.com/Rombond/budgestify/backend/internal/schedule"
	"github.com/Rombond/budgestify/backend/internal/split"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Reports (ADR 0015): the ledger decides which lines the actor sees, gathers them with the Household's
// categories, Recurring charges, Caps and Split rules, and hands them to the pure internal/reports. A report is
// always about one Household (any Member may read it) and covers its Shared lines; the actor's own private lines
// of that Household enter only the actor's own row of the Savings report.

// reportData is everything the reports of a Household need.
type reportData struct {
	t     tree
	input reports.Input
}

func (sc scope) reportInput(ctx context.Context, householdID string, from, to Month, savings bool) (reportData, error) {
	var d reportData
	if householdID == "" {
		return d, invalid("householdId")
	}
	for _, m := range []Month{from, to} {
		if _, _, err := m.parse(); err != nil {
			return d, err
		}
	}
	if _, err := reports.Months(string(from), string(to)); err != nil {
		return d, invalid("%v", err)
	}
	t, err := sc.tree(ctx, householdID)
	if err != nil {
		return d, err
	}
	d.t = t
	d.input = reports.Input{Currency: t.currency, From: string(from), To: string(to), Viewer: sc.actor}
	cats, err := sc.l.Categories(ctx, householdID, "")
	if err != nil {
		return d, err
	}
	for _, c := range cats {
		d.input.Categories = append(d.input.Categories, reports.Category{ID: c.ID, Parent: c.ParentID, Kind: reports.Kind(c.Kind)})
	}
	conv := sc.converter(ctx, t)
	d.input.Convert = func(a money.Amount, date string) (money.Amount, bool, error) { return conv.convert(a, date) }

	start, _ := from.bounds()
	_, end := to.bounds()
	rows, err := sc.l.SpendingRows(ctx, store.TransactionFilter{OwnerUserID: sc.actor, SharedHouseholdIDs: []string{householdID},
		HouseholdID: householdID, From: start, To: end})
	if err != nil {
		return d, err
	}
	var weights map[string]map[string]int64
	var members []reports.Member
	if savings {
		// the actor's own row counts all their private lines, not only those recorded in this Household: a salary on a
		// personal Account belongs to none. Their categories may be the personal ones.
		shared := rows[:0]
		for _, r := range rows {
			if r.OwnerUserID == "" {
				shared = append(shared, r)
			}
		}
		own, err := sc.l.SpendingRows(ctx, store.TransactionFilter{OwnerUserID: sc.actor, From: start, To: end})
		if err != nil {
			return d, err
		}
		for _, r := range own {
			if r.HouseholdID == "" || r.HouseholdID == householdID {
				shared = append(shared, r)
			}
		}
		rows = shared
		mine, err := sc.l.Categories(ctx, "", sc.actor)
		if err != nil {
			return d, err
		}
		for _, c := range mine {
			d.input.Categories = append(d.input.Categories, reports.Category{ID: c.ID, Parent: c.ParentID, Kind: reports.Kind(c.Kind)})
		}
		inRange := map[string]bool{}
		for _, r := range rows {
			if r.OwnerUserID == "" {
				inRange[r.ID] = true
			}
		}
		if weights, members, err = sc.shareWeights(ctx, householdID, conv, inRange); err != nil {
			return d, err
		}
		d.input.Members = members
	}
	for _, r := range rows {
		a, err := money.New(r.AmountMinor, r.Currency)
		if err != nil {
			return d, err
		}
		l := reports.Line{ID: r.ID, Date: r.Date, CategoryID: r.CategoryID, Amount: a, Transfer: r.TransferID != "",
			Personal: r.OwnerUserID != "", Charged: r.OwnerUserID == "" && r.ChargedUserID != ""}
		if !l.Personal {
			l.Weights = weights[r.ID]
		} else if !savings {
			continue // the other reports cover the Household only
		}
		d.input.Lines = append(d.input.Lines, l)
	}
	return d, nil
}

// shareWeights is, for each Shared line of the Household, how it divides between Members (the split shares in
// the line's own currency); a line whose rule cannot be resolved has none. It also lists the people lines may
// be attributed to: current Members and Guests, and former ones with a share. Only the lines in only (those
// of the report's range) are resolved, so an old line with a broken rule cannot fail a report.
func (sc scope) shareWeights(ctx context.Context, householdID string, conv *converter, only map[string]bool) (map[string]map[string]int64, []reports.Member, error) {
	people, err := sc.people(ctx, householdID, true)
	if err != nil {
		return nil, nil, err
	}
	byID := map[string]person{}
	guests := map[string]bool{}
	var members []reports.Member
	for _, p := range people {
		byID[p.ID] = p
		guests[p.ID] = p.Guest
		members = append(members, reports.Member{ID: p.ID, Name: p.Name, Keep: p.Active})
	}
	versions, err := sc.l.SplitVersions(ctx, householdID)
	if err != nil {
		return nil, nil, err
	}
	lines, err := sc.l.SharingLines(ctx, householdID)
	if err != nil {
		return nil, nil, err
	}
	inc := &incomes{sc: sc, conv: conv, ref: conv.ref, cache: map[[2]string]money.Amount{}, err: map[[2]string]error{}}
	out := map[string]map[string]int64{}
	for _, l := range lines {
		if !only[l.ID] {
			continue
		}
		if l.Charged != "" && l.AccountOwner == "" {
			out[l.ID] = map[string]int64{l.Charged: 1} // a Personal charge is the charged Member's alone
			continue
		}
		abs, err := absAmount(l.AmountMinor, l.Currency)
		if err != nil {
			continue
		}
		def, err := defaultAt(versions, l.Date)
		if err != nil {
			return nil, nil, err
		}
		sr, ps, err := inc.lineRule(ctx, l, def, people, byID, guests, "")
		if err != nil {
			continue // unresolved: counted for the Household only
		}
		shares, err := split.Shares(sr, abs, memberIDs(ps))
		if err != nil {
			continue
		}
		w := map[string]int64{}
		for id, a := range shares {
			if a.Minor() > 0 {
				w[string(id)] = a.Minor()
			}
		}
		out[l.ID] = w
	}
	return out, members, nil
}

// SpendingReport is the Household's spending and income by category per month of from..to (any Member).
func (s *Service) SpendingReport(ctx context.Context, actor, householdID string, from, to Month) (reports.Spending, error) {
	var out reports.Spending
	err := s.readTx(ctx, actor, func(sc scope) error {
		d, err := sc.reportInput(ctx, householdID, from, to, false)
		if err != nil {
			return err
		}
		out, err = reports.SpendingByCategory(d.input)
		return reportError(err)
	})
	return out, err
}

// PlannedVsActualReport compares the Household's Recurring charges (their Due items falling in each month) and
// Caps with its Shared lines (any Member).
func (s *Service) PlannedVsActualReport(ctx context.Context, actor, householdID string, from, to Month) (reports.PlanReport, error) {
	var out reports.PlanReport
	err := s.readTx(ctx, actor, func(sc scope) error {
		d, err := sc.reportInput(ctx, householdID, from, to, false)
		if err != nil {
			return err
		}
		planned, err := sc.plannedItems(ctx, d.t, d.input.Categories, d.input.From, d.input.To)
		if err != nil {
			return err
		}
		capRows, err := sc.l.Caps(ctx, householdID, "")
		if err != nil {
			return err
		}
		caps := map[string]money.Amount{}
		for _, c := range capRows {
			caps[c.CategoryID] = capOf(c).Amount
		}
		out, err = reports.PlannedVsActual(d.input, planned, caps)
		return reportError(err)
	})
	return out, err
}

// plannedItems are the Household's active Recurring charges' Due items per month and category.
func (sc scope) plannedItems(ctx context.Context, t tree, cats []reports.Category, from, to string) ([]reports.Planned, error) {
	months, err := reports.Months(from, to)
	if err != nil {
		return nil, invalid("%v", err)
	}
	rows, err := sc.l.RecurringCharges(ctx, treeChargeFilter(sc, t))
	if err != nil {
		return nil, err
	}
	first, _ := Month(from).bounds()
	_, last := Month(to).bounds()
	items, err := sc.l.DueItems(ctx, treeChargeFilter(sc, t), first, last)
	if err != nil {
		return nil, err
	}
	skipped := map[string]bool{} // not happening: never planned
	for _, d := range items {
		if d.Skipped {
			skipped[d.ChargeID+"|"+d.Date] = true
		}
	}
	kinds := map[string]reports.Kind{}
	for _, c := range cats {
		kinds[c.ID] = c.Kind
	}
	var out []reports.Planned
	for _, c := range rows {
		if c.Archived || !t.ownsLine(c.OwnerUserID, c.HouseholdID) {
			continue
		}
		// a charge's kind follows its category; uncategorised, its sign
		isIncome := c.AmountMinor > 0
		if k, ok := kinds[c.CategoryID]; ok {
			isIncome = k == reports.Income
		}
		for _, m := range months {
			first, _ := Month(m).bounds()
			_, last := Month(m).bounds()
			a, _ := schedule.ParseDate(first)
			b, _ := schedule.ParseDate(last)
			dates, err := schedule.Occurrences(ruleOf(c), a, b)
			if err != nil {
				return nil, forecastError(err)
			}
			dates = slices.DeleteFunc(dates, func(d schedule.Date) bool { return skipped[c.ID+"|"+d.String()] })
			if len(dates) == 0 {
				continue
			}
			total, err := money.New(0, c.Currency)
			if err != nil {
				return nil, err
			}
			for _, d := range dates {
				abs, err := absAmount(c.AmountOn(d.String()), c.Currency)
				if err == nil {
					total, err = total.Add(abs)
				}
				if err != nil {
					return nil, forecastError(err)
				}
			}
			out = append(out, reports.Planned{Month: m, CategoryID: c.CategoryID, Income: isIncome, Amount: total})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Month < out[j].Month })
	return out, nil
}

// SavingsReport is the Household's and each Member's income minus spending per month (any Member). Only the
// actor's own row includes private lines.
func (s *Service) SavingsReport(ctx context.Context, actor, householdID string, from, to Month) (reports.SavingsReport, error) {
	var out reports.SavingsReport
	err := s.readTx(ctx, actor, func(sc scope) error {
		d, err := sc.reportInput(ctx, householdID, from, to, true)
		if err != nil {
			return err
		}
		out, err = reports.Savings(d.input)
		return reportError(err)
	})
	return out, err
}

func reportError(err error) error {
	if err == nil {
		return nil
	}
	return invalid("%v", err)
}
