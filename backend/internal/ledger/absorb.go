package ledger

import (
	"context"

	"github.com/Rombond/budgestify/backend/internal/store"
)

// Two lines on two Accounts are the same movement of one bank account when their date and amount are equal; that many
// of them, and that share of those of the common period, prove the two Accounts are the same one.
const (
	absorbMinLines   = 3
	absorbMinPercent = 90
)

// AbsorbAccount removes actor's personal Account id when it is the same bank account as the joint Account into, which
// another Member's connection feeds (ADR 0021): both would count the same money. It answers false, and changes nothing,
// when the lines do not prove it or when something of actor's holds the Account (Shared lines, a Personal charge, a
// matched Due item or Settlement, a Recurring charge, a rule). Its lines are deleted with their History kept, a category
// only they had goes to the joint Account's, and the Transfers they were a leg of are free to find the joint Account's
// line instead (see Sort). commit runs in the same transaction, with the Account gone.
func (s *Service) AbsorbAccount(ctx context.Context, actor, id, into string, commit func(store.Ledger) error) (bool, error) {
	done := false
	err := s.write(ctx, actor, func(sc scope) error {
		done = false
		acc, err := sc.account(ctx, id, false)
		if err != nil {
			return err
		}
		joint, err := sc.account(ctx, into, false)
		if err != nil {
			return err
		}
		if acc.OwnerUserID != actor || joint.HouseholdID == "" || acc.Currency != joint.Currency || acc.Type != joint.Type {
			return nil
		}
		facts, err := sc.l.AccountMoveFacts(ctx, id, actor, "")
		if err != nil {
			return err
		}
		charges, err := sc.l.ChargesOnAccount(ctx, id)
		if err != nil {
			return err
		}
		rules, err := sc.l.RulesOnAccount(ctx, id)
		if err != nil {
			return err
		}
		if facts.SharedLines+facts.PersonalCharge+facts.Connections+len(charges)+len(rules) > 0 {
			return nil
		}
		mine, err := sc.l.AccountLines(ctx, id)
		if err != nil {
			return err
		}
		theirs, err := sc.l.AccountLines(ctx, into)
		if err != nil {
			return err
		}
		twins, same := sameLines(live(mine), live(theirs))
		if !same {
			return nil
		}
		for _, t := range live(mine) {
			if busy, err := sc.l.SettlesSomething(ctx, t.ID); err != nil || busy {
				return err
			}
		}
		now := s.now().Unix()
		for _, before := range live(mine) {
			if before.TransferID != "" {
				if err := s.unlinkTransferOf(ctx, sc, before, now); err != nil {
					return err
				}
				if before, err = sc.l.Transaction(ctx, before.ID); err != nil {
					return err
				}
			}
			if twin, ok := twins[before.ID]; ok && before.CategoryID != "" && twin.CategoryID == "" && twin.TransferID == "" {
				if err := s.lendCategory(ctx, sc, before, twin, now); err != nil {
					return err
				}
			}
			after := before
			after.DeletedAt, after.UpdatedAt = now, now
			if err := sc.l.UpdateTransaction(ctx, after); err != nil {
				return err
			}
			if err := s.audit(ctx, sc, "transaction", after.ID, "delete", lineSnap(before), lineSnap(after)); err != nil {
				return err
			}
		}
		if err := commit(sc.l); err != nil {
			return err
		}
		if err := sc.l.SoftDeleteAccount(ctx, id, now); err != nil {
			return err
		}
		gone := acc
		gone.DeletedAt, gone.UpdatedAt = now, now
		done = true
		return s.audit(ctx, sc, "account", id, "delete", accountSnap(acc), accountSnap(gone))
	})
	if err == nil && done {
		s.sortQuietly(ctx, actor)
	}
	return done && err == nil, err
}

// lendCategory gives twin the category of from, when the Household has the same default one.
func (s *Service) lendCategory(ctx context.Context, sc scope, from, twin store.TransactionRow, now int64) error {
	cat, err := sc.twinCategory(ctx, from.CategoryID, twin.HouseholdID)
	if err != nil || cat == "" {
		return err
	}
	after := twin
	after.CategoryID, after.CategorySource, after.UpdatedAt = cat, from.CategorySource, now
	if err := sc.l.UpdateTransaction(ctx, after); err != nil {
		return err
	}
	return s.audit(ctx, sc, "transaction", twin.ID, "update", lineSnap(twin), lineSnap(after))
}

func live(rows []store.TransactionRow) []store.TransactionRow {
	out := make([]store.TransactionRow, 0, len(rows))
	for _, r := range rows {
		if r.DeletedAt == 0 {
			out = append(out, r)
		}
	}
	return out
}

// sameLines pairs the lines of two Accounts by date and amount, and reports whether they prove to be one bank account:
// over the days both cover, nearly every line of each has its twin on the other.
func sameLines(a, b []store.TransactionRow) (map[string]store.TransactionRow, bool) {
	if len(a) == 0 || len(b) == 0 {
		return nil, false
	}
	span := func(rows []store.TransactionRow) (from, to string) {
		from, to = rows[0].Date, rows[0].Date
		for _, r := range rows {
			from, to = min(from, r.Date), max(to, r.Date)
		}
		return from, to
	}
	af, at := span(a)
	bf, bt := span(b)
	from, to := max(af, bf), min(at, bt)
	type key struct {
		date  string
		minor int64
	}
	free, inB := map[key][]store.TransactionRow{}, 0
	for _, r := range b {
		if r.Date >= from && r.Date <= to {
			k := key{r.Date, r.AmountMinor}
			free[k] = append(free[k], r)
			inB++
		}
	}
	twins, inA := map[string]store.TransactionRow{}, 0
	for _, r := range a {
		if r.Date < from || r.Date > to {
			continue
		}
		inA++
		if k := (key{r.Date, r.AmountMinor}); len(free[k]) > 0 {
			twins[r.ID] = free[k][0]
			free[k] = free[k][1:]
		}
	}
	n := len(twins)
	return twins, n >= absorbMinLines && 100*n >= absorbMinPercent*max(inA, inB)
}
