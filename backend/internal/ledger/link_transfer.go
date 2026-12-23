package ledger

import (
	"context"
	"sort"
	"time"

	"github.com/shopspring/decimal"

	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Windows of TransferCandidates, in days either side, and how many it answers.
const (
	linkWindowDays        = 10 // same currency, opposite amount
	linkWindowForeignDays = 5  // another currency: any amount the other way
	maxLinkCandidates     = 20
	maxLinkRows           = 2000
)

// linkable is nil when the actor may make t a Transfer leg: an ordinary line of theirs, or a Shared one on a joint
// Account, that is nobody's Personal charge and settles nothing. A Shared line on a personal Account is an expense
// paid for the Household, not a move of money.
func (sc scope) linkable(ctx context.Context, t store.TransactionRow) (store.AccountRow, error) {
	acc, err := sc.account(ctx, t.AccountID, false)
	if err != nil {
		return acc, err
	}
	switch {
	case t.TransferID != "":
		return acc, conflict("already a transfer leg")
	case t.AmountMinor == 0:
		return acc, conflict("a line of zero moves nothing")
	case t.ChargedUserID != "":
		return acc, conflict("a personal charge cannot be a transfer")
	case t.OwnerUserID != sc.actor && (t.OwnerUserID != "" || acc.HouseholdID == "" || acc.HouseholdID != t.HouseholdID):
		return acc, conflict("a shared expense on a personal account cannot be a transfer")
	}
	busy, err := sc.l.SettlesSomething(ctx, t.ID)
	if err == nil && busy {
		err = conflict("the line settles a due item or a settlement")
	}
	return acc, err
}

// LinkTransfer makes two ordinary lines the legs of one Transfer: on two Accounts the actor sees, one out and one in,
// of the same amount when the currencies are the same (the rate is the one the two amounts imply otherwise). Their
// categories are cleared, unlinking gives them back. With otherID "" the other leg is on an Account that is not
// followed here: the line alone stops counting as income or spending, and actor's own lines of the same description follow.
func (s *Service) LinkTransfer(ctx context.Context, actor, id, otherID string) error {
	err := s.write(ctx, actor, func(sc scope) error {
		t, err := sc.line(ctx, id, false)
		if err != nil {
			return err
		}
		if _, err := sc.linkable(ctx, t); err != nil {
			return err
		}
		legs, rate := []store.TransactionRow{t}, ""
		if otherID != "" {
			o, err := sc.line(ctx, otherID, false)
			if err != nil {
				return err
			}
			if _, err := sc.linkable(ctx, o); err != nil {
				return err
			}
			switch {
			case o.AccountID == t.AccountID:
				return invalid("otherTransactionId: on the same account")
			case (o.AmountMinor < 0) == (t.AmountMinor < 0):
				return invalid("otherTransactionId: both lines go the same way")
			case o.Currency == t.Currency && o.AmountMinor != -t.AmountMinor:
				return invalid("otherTransactionId: another amount")
			case o.Currency != t.Currency:
				out, in := t, o
				if out.AmountMinor > 0 {
					out, in = o, t
				}
				if rate, err = impliedRate(out, in); err != nil {
					return err
				}
			}
			legs = append(legs, o)
		}
		transfer, now := newID(), s.now().Unix()
		for _, before := range legs {
			after := before
			after.TransferID, after.Rate, after.CategoryID, after.CategorySource, after.UpdatedAt = transfer, rate, "", "", now
			if err := sc.l.SetTransferID(ctx, after.ID, transfer, now); err != nil {
				return err
			}
			if rate != "" {
				if err := sc.l.SetTransferRate(ctx, after.ID, rate); err != nil {
					return err
				}
			}
			if before.CategoryID != "" {
				if err := sc.l.UpdateTransaction(ctx, after); err != nil {
					return err
				}
			}
			if err := s.audit(ctx, sc, "transaction", after.ID, "update", lineSnap(before), lineSnap(after)); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil && otherID == "" {
		s.sortQuietly(ctx, actor)
	}
	return err
}

// impliedRate is how many units of in's currency one unit of out's became, to 12 decimals.
func impliedRate(out, in store.TransactionRow) (string, error) {
	major := func(t store.TransactionRow) (decimal.Decimal, error) {
		c, err := money.ParseCurrency(t.Currency)
		return decimal.New(t.AmountMinor, -int32(c.Digits())).Abs(), err
	}
	a, err := major(out)
	if err != nil {
		return "", err
	}
	b, err := major(in)
	if err != nil {
		return "", err
	}
	r, err := money.ParseRate(b.DivRound(a, 12).String())
	if err != nil {
		return "", invalid("otherTransactionId: the two amounts give no usable rate")
	}
	return r.String(), nil
}

// TransferCandidates are the lines that could be the other leg of line id, likeliest first: the opposite amount in
// the same currency within linkWindowDays, then any amount the other way in another currency within
// linkWindowForeignDays, the closest dates first. Only lines LinkTransfer takes; none for a line that cannot be a leg.
func (s *Service) TransferCandidates(ctx context.Context, actor, id string) ([]Transaction, error) {
	out := []Transaction{}
	err := s.read(ctx, actor, func(sc scope) error {
		t, err := sc.line(ctx, id, false)
		if err != nil {
			return err
		}
		if _, err := sc.linkable(ctx, t); err != nil {
			return err
		}
		accs, err := sc.l.Accounts(ctx, sc.actor, sc.householdIDs())
		if err != nil {
			return err
		}
		var pool []string
		for _, a := range accs {
			if a.DeletedAt == 0 && sc.seesAccount(a.OwnerUserID, a.HouseholdID) {
				pool = append(pool, a.ID)
			}
		}
		day, err := time.Parse(time.DateOnly, t.Date)
		if err != nil {
			return err
		}
		rows, err := sc.l.TransferPartners(ctx, sc.actor, pool, t.AccountID, t.AmountMinor < 0,
			day.AddDate(0, 0, -linkWindowDays).Format(time.DateOnly), day.AddDate(0, 0, linkWindowDays).Format(time.DateOnly), maxLinkRows)
		if err != nil {
			return err
		}
		gap := func(r store.TransactionRow) int {
			d, _ := time.Parse(time.DateOnly, r.Date)
			n := int(d.Sub(day).Hours() / 24)
			return max(n, -n)
		}
		var kept []store.TransactionRow
		for _, r := range rows {
			if r.Currency == t.Currency && r.AmountMinor == -t.AmountMinor || r.Currency != t.Currency && gap(r) <= linkWindowForeignDays {
				kept = append(kept, r)
			}
		}
		sort.SliceStable(kept, func(i, j int) bool {
			if a, b := kept[i].Currency == t.Currency, kept[j].Currency == t.Currency; a != b {
				return a
			}
			return gap(kept[i]) < gap(kept[j])
		})
		for _, r := range kept[:min(len(kept), maxLinkCandidates)] {
			out = append(out, transactionOf(r))
		}
		return nil
	})
	return out, err
}
