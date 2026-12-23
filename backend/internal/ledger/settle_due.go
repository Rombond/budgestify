package ledger

import (
	"context"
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
// payments, is left to the User.
func (s *Service) sortDue(ctx context.Context, sc scope) (int, error) {
	charges, err := sc.l.RecurringCharges(ctx, chargeFilter(sc))
	if err != nil {
		return 0, err
	}
	type pair struct {
		charge store.RecurringChargeRow
		date   string
		line   store.TransactionRow
		score  int
		known  bool
	}
	var pairs []pair
	for _, c := range charges {
		if c.Archived || c.DeletedAt != 0 {
			continue
		}
		today, ok := civil(Date(sc.clock.in(c.HouseholdID)))
		if !ok {
			continue
		}
		from, to := today.AddDays(-settleDays), today.AddDays(c.GraceDays)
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
			dates[0].AddDays(-c.GraceDays).String(), to.String())
		if err != nil {
			return 0, err
		}
		for _, t := range lines {
			day, ok := civil(Date(t.Date))
			if !ok {
				continue
			}
			known := payers[t.MerchantKey] || matching.Names(c.Name, t.Description)
			for _, d := range dates {
				if taken[d.String()] {
					continue
				}
				e := matching.Expected{Minor: c.AmountOn(d.String()), Date: d, GraceDays: c.GraceDays, AccountID: c.AccountID, CategoryID: c.CategoryID}
				x := matching.Candidate{ID: t.ID, Minor: t.AmountMinor, Date: day, AccountID: t.AccountID, CategoryID: t.CategoryID}
				if e.Minor != 0 && matching.Settles(e, x, known) {
					pairs = append(pairs, pair{c, d.String(), t, matching.Score(e, x), known})
				}
			}
		}
	}
	// strongest first; two pairs of the same strength for one line or one Due item decide nothing
	sort.SliceStable(pairs, func(i, j int) bool {
		if pairs[i].known != pairs[j].known {
			return pairs[i].known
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
			if o.known != p.known || o.score != p.score {
				break
			}
			sameLine, sameDue := o.line.ID == p.line.ID, o.charge.ID+o.date == key
			clear = clear && (sameLine == sameDue || line[o.line.ID] || due[o.charge.ID+o.date])
		}
		if !clear {
			line[p.line.ID], due[key] = true, true
			continue
		}
		off, err := sc.l.HandsOff(ctx, p.line.ID)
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

// settleQuietly is sortDue alone, after a new line or a changed charge: a failure is only logged.
func (s *Service) settleQuietly(ctx context.Context, actor string) {
	ctx = context.WithoutCancel(ctx)
	if err := s.write(ctx, actor, func(sc scope) error {
		_, err := s.sortDue(ctx, sc)
		return err
	}); err != nil {
		slog.Warn("settling due items", "err", err)
	}
}
