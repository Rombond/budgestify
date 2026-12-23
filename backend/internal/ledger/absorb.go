package ledger

import (
	"context"
	"errors"
	"slices"

	"github.com/Rombond/budgestify/backend/internal/store"
)

// Two lines on two Accounts are the same movement of one bank account when their amount is equal and their dates are at
// most absorbDays apart (one of them was read while pending). absorbMinLines of them prove two Accounts are the same.
const (
	absorbMinLines = 3
	absorbDays     = 3
)

// AbsorbAccount removes actor's personal Account id when it is the same bank account as the joint Account into, which
// another Member's connection feeds (ADR 0021): both would count the same money. It answers false, and changes nothing,
// when a single line has no twin there (it would be lost), or when something of actor's holds the Account (Shared lines, a
// Personal charge, a matched Due item or Settlement, a Recurring charge, a rule, a note or tags). An investment Account is
// never absorbed. Its lines are deleted with their History kept, a category actor gave them goes to the joint Account's
// that nobody gave one, and the Transfers they were a leg of are free to find the joint Account's
// line instead (see Sort). commit runs in the same transaction, with the Account gone.
func (s *Service) AbsorbAccount(ctx context.Context, actor, id, into string, commit func(store.Ledger) error) (bool, error) {
	done := false
	err := s.write(ctx, actor, func(sc scope) error {
		done = false
		acc, err := sc.account(ctx, id, false)
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrForbidden) {
			return nil // a mapping to an Account that is gone: the import has it chosen again
		}
		if err != nil {
			return err
		}
		joint, err := sc.account(ctx, into, false)
		if err != nil {
			return err
		}
		if acc.OwnerUserID != actor || joint.HouseholdID == "" || acc.Currency != joint.Currency || acc.Type != joint.Type || acc.Type == string(Investment) {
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
			if t.Note != "" || len(t.Tags) > 0 {
				return nil
			}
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
			twin := twins[before.ID]
			chosen := func(t store.TransactionRow) bool {
				return t.CategorySource == store.SourceUser || t.CategorySource == store.SourceRule
			}
			if before.CategoryID != "" && twin.TransferID == "" && (twin.CategoryID == "" || chosen(before) && !chosen(twin)) {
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

// sameLines pairs every line of a with one of b by amount and date, the same day first, and reports whether each has
// one, enough of them to prove that both Accounts are one bank account.
func sameLines(a, b []store.TransactionRow) (map[string]store.TransactionRow, bool) {
	free := map[int64][]store.TransactionRow{}
	for _, r := range b {
		free[r.AmountMinor] = append(free[r.AmountMinor], r)
	}
	twins := map[string]store.TransactionRow{}
	for days := range absorbDays + 1 {
		for _, r := range a {
			if _, done := twins[r.ID]; done {
				continue
			}
			left := free[r.AmountMinor]
			if i := slices.IndexFunc(left, func(o store.TransactionRow) bool { return daysApart(o.Date, r.Date) == days }); i >= 0 {
				twins[r.ID] = left[i]
				free[r.AmountMinor] = slices.Delete(left, i, i+1)
			}
		}
	}
	return twins, len(twins) == len(a) && len(a) >= absorbMinLines
}
