package ledger

import (
	"context"
	"errors"
	"log/slog"
	"sort"

	"github.com/Rombond/budgestify/backend/internal/matching"
	"github.com/Rombond/budgestify/backend/internal/schedule"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// settleDays is how far back an automatic pass looks for the payment of a Due item.
const settleDays = 400

// sortDue settles the Due items whose payment is there and unmistakable (matching.Settles). Until then a paid charge counts
// twice in the Left to live: as planned, and as spent. A line that could pay two charges, or a Due item with two equal
// payments, is left to the User. With only, it looks at the charges and the days that line could settle, nothing else.
func (s *Service) sortDue(ctx context.Context, sc scope, only *store.TransactionRow) (int, error) {
	charges, err := sc.l.RecurringCharges(ctx, chargeFilter(sc))
	if err != nil {
		return 0, err
	}
	type pair struct {
		charge store.RecurringChargeRow
		date   string
		line   store.TransactionRow
		score  int
		like   matching.Likeness
	}
	var pairs []pair
	for _, c := range charges {
		if c.Archived || c.DeletedAt != 0 {
			continue
		}
		if only != nil && (only.OwnerUserID != c.OwnerUserID || only.OwnerUserID == "" && only.HouseholdID != c.HouseholdID ||
			only.Currency != c.Currency || only.AmountMinor < 0 != (c.AmountMinor < 0)) {
			continue
		}
		today, ok := civil(Date(sc.clock.in(c.HouseholdID)))
		if !ok {
			continue
		}
		from, to := today.AddDays(-settleDays), today.AddDays(c.GraceDays)
		if only != nil {
			day, ok := civil(Date(only.Date))
			if !ok {
				continue
			}
			if d := day.AddDays(-c.GraceDays); d.String() > from.String() {
				from = d
			}
			if d := day.AddDays(c.GraceDays); d.String() < to.String() {
				to = d
			}
			if from.String() > to.String() {
				continue
			}
		}
		dates, err := schedule.Occurrences(ruleOf(c), from, to)
		if err != nil || len(dates) == 0 {
			continue
		}
		stored, err := sc.l.AllDueItems(ctx, c.ID)
		if err != nil {
			return 0, err
		}
		taken, payers := map[string]bool{}, map[string]bool{}
		for i := range stored {
			d := stored[i]
			taken[d.Date] = d.Skipped || matched(&d, c)
			if matched(&d, c) && d.Tx.MerchantKey != "" {
				payers[d.Tx.MerchantKey] = true
			}
		}
		lines, err := sc.l.MatchCandidates(ctx, sc.filter(), c.OwnerUserID, c.HouseholdID, c.Currency, c.AmountMinor < 0, today.String(),
			dates[0].AddDays(-c.GraceDays).String(), dates[len(dates)-1].AddDays(c.GraceDays).String())
		if err != nil {
			return 0, err
		}
		for _, t := range lines {
			day, ok := civil(Date(t.Date))
			if !ok {
				continue
			}
			if t.ChargedUserID != "" {
				continue // a Member's own expense on a joint Account is not the Household's bill
			}
			like := matching.Names(c.Name, t.Description)
			if payers[t.MerchantKey] {
				like = matching.Known
			}
			for _, d := range dates {
				if taken[d.String()] {
					continue
				}
				e := matching.Expected{Minor: c.AmountOn(d.String()), Date: d, GraceDays: c.GraceDays, AccountID: c.AccountID, CategoryID: c.CategoryID}
				x := matching.Candidate{ID: t.ID, Minor: t.AmountMinor, Date: day, AccountID: t.AccountID, CategoryID: t.CategoryID}
				if e.Minor != 0 && matching.Settles(e, x, like) {
					pairs = append(pairs, pair{c, d.String(), t, matching.Score(e, x), like})
				}
			}
		}
	}
	// strongest first; two pairs of the same strength for one line or one Due item decide nothing
	sort.SliceStable(pairs, func(i, j int) bool {
		if pairs[i].like != pairs[j].like {
			return pairs[i].like > pairs[j].like
		}
		return pairs[i].score > pairs[j].score
	})
	im, bot := &importer{owner: sc}, sc
	bot.actor = ConnectorActor
	n, line, due := 0, map[string]bool{}, map[string]bool{}
	for i, p := range pairs {
		key := p.charge.ID + p.date
		if line[p.line.ID] || due[key] {
			continue
		}
		clear := true
		for _, o := range pairs[i+1:] {
			if o.like != p.like || o.score != p.score {
				break
			}
			sameLine, sameDue := o.line.ID == p.line.ID, o.charge.ID+o.date == key
			clear = clear && (sameLine == sameDue || line[o.line.ID] || due[o.charge.ID+o.date])
		}
		if !clear {
			line[p.line.ID], due[key] = true, true
			continue
		}
		off, err := sc.l.NoMatch(ctx, p.line.ID)
		if err != nil {
			return n, err
		}
		if off {
			continue
		}
		if late, err := im.isClosed(ctx, p.line); err != nil {
			return n, err
		} else if late {
			continue
		}
		if moved, err := reopens(ctx, sc, p.charge, p.line); err != nil {
			return n, err
		} else if moved {
			continue
		}
		line[p.line.ID], due[key] = true, true
		before, err := sc.l.DueItemOfTransaction(ctx, p.line.ID)
		if err == nil && before.ChargeID != "" {
			continue // a stale link on another charge: the User's to sort out
		}
		if err := s.putDue(ctx, bot, p.charge, nil, store.DueItemRow{ChargeID: p.charge.ID, Date: p.date, TransactionID: p.line.ID}, "match"); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// reopens reports whether matching t to c would move money between Members who settled up since t was recorded: a
// matched line takes its charge's own Split rule. That is for them to do by hand.
func reopens(ctx context.Context, sc scope, c store.RecurringChargeRow, t store.TransactionRow) (bool, error) {
	if t.HouseholdID == "" {
		return false, nil
	}
	if _, err := sc.l.SplitRule(ctx, "charge", c.ID); errors.Is(err, store.ErrNotFound) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	if _, err := sc.l.SplitRule(ctx, "transaction", t.ID); err == nil {
		return false, nil // the line keeps its own
	} else if !errors.Is(err, store.ErrNotFound) {
		return false, err
	}
	settled, err := sc.l.Settlements(ctx, t.HouseholdID)
	if err != nil {
		return false, err
	}
	for _, x := range settled {
		if x.CreatedAt >= t.CreatedAt {
			return true, nil
		}
	}
	return false, nil
}

// settleQuietly is sortDue alone, after a new line (only) or a changed charge: a failure is only logged.
func (s *Service) settleQuietly(ctx context.Context, actor string, only *store.TransactionRow) {
	ctx = context.WithoutCancel(ctx)
	if err := s.write(ctx, actor, func(sc scope) error {
		_, err := s.sortDue(ctx, sc, only)
		return err
	}); err != nil {
		slog.Warn("settling due items", "err", err)
	}
}
