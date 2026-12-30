package ledger

import (
	"context"
	"time"

	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// PaymentDays is how long the two sides of a payment between two Accounts may take to be posted: a card payment often
// lowers what the bank says is owed days before its line comes.
const PaymentDays = 5

// inTransit reports whether a payment on its way explains why an Account's balance (ledger) differs from its Bank
// balance (bank), so the Drift is only timing (ADR 0018). Either:
//   - a card payment is posted on the other Account only, and the bank already counts it here;
//   - a leg of a Transfer typed by hand is not posted by the bank yet.
//
// Both only hold for PaymentDays. (A payment the bank announces as pending is in the balance, see CountedPending.)
func (s *Service) inTransit(ctx context.Context, sc scope, acc Account, ledger, bank money.Amount) (bool, error) {
	gap, err := bank.Sub(ledger)
	if err != nil || gap.Minor() == 0 {
		return false, err
	}
	today := sc.clock.in(acc.HouseholdID)
	day, err := time.Parse(time.DateOnly, today)
	if err != nil {
		return false, err
	}
	from := day.AddDate(0, 0, -PaymentDays).Format(time.DateOnly)

	missing, err := money.MulRatio(gap, -1, 1)
	if err != nil {
		return false, err
	}
	typed, err := sc.l.AdoptionCandidates(ctx, acc.ID, missing.Minor(), from, today, nil)
	if err != nil {
		return false, err
	}
	for _, t := range typed {
		said, err := sc.l.ConnectorDescription(ctx, t.ID)
		if err != nil {
			return false, err
		}
		if typedLeg(t, said) {
			return true, nil
		}
	}

	rows, err := sc.l.Accounts(ctx, sc.actor, sc.householdIDs())
	if err != nil {
		return false, err
	}
	var pool []string
	for _, a := range rows {
		card := acc.Type == CreditCard || a.Type == string(CreditCard)
		if card && a.DeletedAt == 0 && sc.seesAccount(a.OwnerUserID, a.HouseholdID) {
			pool = append(pool, a.ID)
		}
	}
	others, err := sc.l.TransferCandidates(ctx, sc.actor, pool, acc.ID, gap.Minor(), gap.Currency().Code(), from, today)
	if err != nil {
		return false, err
	}
	for _, o := range others {
		said, err := sc.l.ConnectorDescription(ctx, o.ID)
		if err != nil {
			return false, err
		}
		if said == "" {
			continue // typed: says nothing of what a bank posted
		}
		kind, err := moves(ctx, sc.l, o)
		if err != nil {
			return false, err
		}
		if kind != movesNot {
			return true, nil
		}
	}
	return false, nil
}

// CountedPending is, for each Account on day (its today), what of its pending lines the Bank balance already counts: some
// banks move the balance the moment a card is paid, days before they post the line. Known only from the figures: the Bank
// balance differs from the Account's lines by exactly its pending lines, all of them, those going one way, or one alone;
// lines typed by hand in the last days may be missing from it (see anchorCutoff). That amount belongs in the Account's
// balance. Accounts with none are left out.
func CountedPending(ctx context.Context, l store.Ledger, accountIDs []string, day string, now time.Time) (map[string]money.Amount, error) {
	out := map[string]money.Amount{}
	rows, err := l.Pending(ctx, accountIDs, pendingSince(now))
	if err != nil || len(rows) == 0 {
		return out, err
	}
	pending := map[string][]money.Amount{}
	var ids []string
	for _, r := range rows {
		amt, err := money.New(r.AmountMinor, r.Currency)
		if err != nil {
			return nil, err
		}
		if pending[r.AccountID] == nil {
			ids = append(ids, r.AccountID)
		}
		pending[r.AccountID] = append(pending[r.AccountID], amt)
	}
	banks, err := l.LiveBankBalances(ctx, ids)
	if err != nil || len(banks) == 0 {
		return out, err
	}
	bals, err := l.AccountBalances(ctx, ids, day)
	if err != nil {
		return nil, err
	}
	full := map[string]store.BalanceRow{}
	for _, b := range bals {
		full[b.AccountID] = b
	}
	for _, b := range banks {
		// a balance closed on an earlier day counts nothing that is still pending
		if !b.HistoryComplete || full[b.AccountID].Overflow || comparedOn(day, b.ClosedOn) != day {
			continue
		}
		all, ok, err := l.AccountLiveSum(ctx, b.AccountID, day)
		if err != nil {
			return nil, err
		}
		known, ok2, err := l.AccountAnchorSum(ctx, b.AccountID, day, anchorCutoff(b.AsOf))
		if err != nil {
			return nil, err
		}
		if !ok || !ok2 {
			continue
		}
		var amts [4]money.Amount
		for i, m := range []int64{b.CurrentMinor, full[b.AccountID].Minor, all, known} {
			if amts[i], err = money.New(m, b.Currency); err != nil {
				return nil, err
			}
		}
		gap, err := amts[0].Sub(amts[1])
		if err != nil {
			continue
		}
		recent, err := amts[2].Sub(amts[3])
		if err != nil {
			continue
		}
		for _, g := range []func() (money.Amount, error){
			func() (money.Amount, error) { return gap, nil },
			func() (money.Amount, error) { return gap.Add(recent) },
		} {
			if want, err := g(); err == nil && want.Minor() != 0 && addsUp(pending[b.AccountID], want) {
				out[b.AccountID] = want
				break
			}
		}
	}
	return out, nil
}

// addsUp: want is the sum of all the amounts, of those going one way, or one of them.
func addsUp(amts []money.Amount, want money.Amount) bool {
	zero, err := money.New(0, want.Currency().Code())
	if err != nil {
		return false
	}
	all, in, out := zero, zero, zero
	for _, a := range amts {
		if a == want {
			return true
		}
		way := &in
		if a.Minor() < 0 {
			way = &out
		}
		if *way, err = way.Add(a); err != nil {
			return false
		}
		if all, err = all.Add(a); err != nil {
			return false
		}
	}
	return want == all || want == in || want == out
}

// typedLeg: t is a live leg of a Transfer, typed by hand, that no bank line was matched to yet (said is the description
// a Connector gave it, "" when none did).
func typedLeg(t store.TransactionRow, said string) bool {
	return t.DeletedAt == 0 && t.TransferID != "" && t.CreatedBy != "" && said == ""
}
