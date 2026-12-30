package ledger

import (
	"context"
	"time"

	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// A Drift is flagged (BankInfo.Persistent) once it is non-zero, has survived DriftSyncsThreshold consecutive syncs
// and was first seen DriftFlagAfter ago: a line the bank has not posted yet, or one Budgestify has not imported
// yet, makes one appear for a day or so at most.
const (
	DriftSyncsThreshold = 2
	DriftFlagAfter      = 24 * time.Hour
)

// Sources recorded in the History of an Account whose opening balance was anchored (ADR 0018).
const (
	SourceAnchor = "bank_balance_anchor" // automatic, once the provider's history is complete
	SourceAlign  = "bank_balance_align"  // the explicit action
)

// ImportedBalance is the Bank balance a Connector reported for one bank account, for the Account it maps to.
// Current is in the Account's sign (a card's debt is negative). Absent: the mapped bank account reported none this
// time (the stored balance is cleared, so it is never shown stale). NoAutoAnchor: never anchor automatically
// (a provider loan account).
type ImportedBalance struct {
	AccountID, ConnectionID, ExternalID string
	Current                             money.Amount
	Available, Limit                    *money.Amount
	AsOf                                time.Time // zero: unknown, the sync time is used
	ClosedOn                            string    // the balance is of the close of that day, see comparedOn ("": of now)
	Absent, NoAutoAnchor                bool
}

// comparedOn is the last day whose lines a Bank balance holds: today, or the day it was closed on when that is earlier.
func comparedOn(today, closedOn string) string {
	if closedOn != "" && closedOn < today {
		return closedOn
	}
	return today
}

// BankInfo is what the bank says about an Account, for a reader who may manage it. Drift is the Account's
// balance (every live line, and the pending ones the bank counts) minus the Bank balance; Persistent: see DriftFlagAfter (never for a loan, whose
// balance does not follow its lines, nor while a payment on its way explains it, see inTransit). AlignOpening is the
// opening balance the align action would set.
type BankInfo struct {
	Balance      money.Amount
	AsOf         time.Time
	Drift        money.Amount
	AlignOpening money.Amount
	Persistent   bool
	// HistoryLoading: the provider was still loading the history at the last sync, so nothing is flagged and
	// the align action is refused.
	HistoryLoading bool
}

func optMinor(a *money.Amount) *int64 {
	if a == nil {
		return nil
	}
	m := a.Minor()
	return &m
}

// anchorCutoff is the date after which a line typed by hand is left out of an anchoring: the bank may not have
// posted it yet at asOf (AdoptWindowDays, like the adoption of such a line by the bank's own).
func anchorCutoff(asOf int64) string {
	return time.Unix(asOf, 0).UTC().AddDate(0, 0, -AdoptWindowDays).Format(time.DateOnly)
}

// applyBalances stores the Bank balances of a sync and anchors the Accounts that are due (inside the import's
// transaction, so the lines it sums are the ones just applied). An investment Account and a balance in another
// currency are ignored. A never-anchored Account (pending) with a zero opening balance is anchored automatically
// only when the provider's history is complete (historyComplete) and the opening balance computed (bank balance
// minus its lines, see anchor) is the same at two consecutive syncs; until then it stays pending. One whose
// opening balance was set by hand, a loan, and a legacy one are never touched automatically. Then the Drift is
// recorded.
func (s *Service) applyBalances(ctx context.Context, sc scope, accounts map[string]store.AccountRow, bs []ImportedBalance, historyComplete bool, importing map[string]bool, now int64) error {
	for _, b := range bs {
		acc, ok := accounts[b.AccountID]
		if !ok || acc.Type == string(Investment) {
			continue
		}
		prev, err := sc.l.BankBalanceState(ctx, acc.ID)
		if err != nil {
			return err
		}
		if b.Absent {
			if prev != nil {
				if err := sc.l.ClearBankBalance(ctx, acc.ID); err != nil {
					return err
				}
			}
			continue
		}
		if b.Current.Currency().Code() != acc.Currency || b.Current.TooLarge() {
			continue
		}
		asOf := b.AsOf.Unix()
		if b.AsOf.IsZero() {
			asOf = now
		}
		if err := sc.l.PutBankBalance(ctx, store.BankBalanceRow{AccountID: acc.ID, ConnectionID: b.ConnectionID,
			ExternalID: b.ExternalID, Currency: acc.Currency, CurrentMinor: b.Current.Minor(), AvailableMinor: optMinor(b.Available),
			LimitMinor: optMinor(b.Limit), AsOf: asOf, ObservedAt: now, HistoryComplete: historyComplete, ClosedOn: b.ClosedOn}); err != nil {
			return err
		}
		day := comparedOn(sc.clock.in(acc.HouseholdID), b.ClosedOn)
		if prev == nil || prev.AnchorState == store.AnchorPending {
			switch {
			case acc.Type == string(Loan) || b.NoAutoAnchor || acc.OpeningBalanceMinor != 0:
				if err := sc.l.SetAnchor(ctx, acc.ID, store.AnchorManual, now); err != nil {
					return err
				}
			case !historyComplete || importing[acc.ID]:
				if err := sc.l.SetAnchorCandidate(ctx, acc.ID, nil); err != nil {
					return err
				}
			default:
				opening, ok, err := anchorOpening(ctx, sc, acc, b.Current, day, asOf)
				if err != nil {
					return err
				}
				cand := opening.Minor()
				if !ok { // out of range: stays pending, the sync goes on
					if err := sc.l.SetAnchorCandidate(ctx, acc.ID, nil); err != nil {
						return err
					}
				} else if prev != nil && prev.CandidateMinor != nil && *prev.CandidateMinor == cand {
					if acc, err = s.anchor(ctx, sc, acc, b.Current, day, asOf, now, SourceAnchor); err != nil {
						return err
					}
				} else if err := sc.l.SetAnchorCandidate(ctx, acc.ID, &cand); err != nil {
					return err
				}
			}
		}
		var syncs int
		var since int64
		if prev != nil {
			syncs, since = prev.DriftSyncs, prev.DriftSince
		}
		if err := s.recordDrift(ctx, sc, acc, b.Current.Minor(), day, syncs, since, now); err != nil {
			return err
		}
	}
	return nil
}

// recordDrift updates the Drift counters of an Account after a sync: zero Drift clears them, a non-zero one counts
// one more sync and keeps the time it was first seen (now when it just appeared). day: see comparedOn.
func (s *Service) recordDrift(ctx context.Context, sc scope, acc store.AccountRow, bank int64, day string, syncs int, since, now int64) error {
	sum, ok, err := sc.l.AccountLiveSum(ctx, acc.ID, day)
	if err != nil || !ok { // a sum out of range says nothing about the Drift
		return err
	}
	counted, err := CountedPending(ctx, sc.l, []string{acc.ID}, sc.clock.in(acc.HouseholdID), s.now())
	if err != nil {
		return err
	}
	if acc.OpeningBalanceMinor+sum+counted[acc.ID].Minor() == bank {
		return sc.l.SetDrift(ctx, acc.ID, 0, 0)
	}
	if since == 0 {
		since = now
	}
	return sc.l.SetDrift(ctx, acc.ID, syncs+1, since)
}

// anchorOpening is the opening balance that makes the Account's balance equal bank (see anchor); ok is false when it is
// out of range.
func anchorOpening(ctx context.Context, sc scope, acc store.AccountRow, bank money.Amount, day string, asOf int64) (money.Amount, bool, error) {
	sum, ok, err := sc.l.AccountAnchorSum(ctx, acc.ID, day, anchorCutoff(asOf))
	if err != nil || !ok {
		return money.Amount{}, false, err
	}
	sumAmt, err := money.New(sum, acc.Currency)
	if err != nil {
		return money.Amount{}, false, err
	}
	opening, err := bank.Sub(sumAmt)
	return opening, err == nil && !opening.TooLarge(), nil
}

// anchor sets the Account's opening balance so its balance (lines up to day, see comparedOn, except the hand-typed lines of the
// last days at asOf, see AccountAnchorSum) equals bank, records it in the History with its source and marks the
// Account anchored. Nothing is written to the Account (nor the History) when the opening balance is already right.
func (s *Service) anchor(ctx context.Context, sc scope, acc store.AccountRow, bank money.Amount, day string, asOf, now int64, source string) (store.AccountRow, error) {
	opening, ok, err := anchorOpening(ctx, sc, acc, bank, day, asOf)
	if err != nil {
		return acc, err
	}
	if !ok {
		return acc, invalid("balance out of range")
	}
	after := acc
	if opening.Minor() != acc.OpeningBalanceMinor {
		after.OpeningBalanceMinor, after.UpdatedAt = opening.Minor(), now
		if err := sc.l.UpdateAccount(ctx, after); err != nil {
			return acc, err
		}
		snap := accountSnap(after)
		snap.Source = source
		if err := s.audit(ctx, sc, "account", acc.ID, "update", accountSnap(acc), snap); err != nil {
			return acc, err
		}
	}
	return after, sc.l.SetAnchor(ctx, acc.ID, store.AnchorAnchored, now)
}

// AlignBalance is the explicit action "Align with the bank's balance": the Account's opening balance becomes
// bank balance - sum of its live lines up to today (hand-typed lines of the last days left out, see
// AccountAnchorSum), recorded in the History under the actor. It is for the Account's User or a Household admin
// (ErrForbidden for another Member, ErrNotFound when not visible), for an Account with exactly one live mapping
// and a reported balance (ErrConflict otherwise, a shared Account included) that is not an investment Account
// (ErrInvalid). Idempotent: with the opening balance already right nothing is written, nor while a payment on its way
// explains the Drift (inTransit).
func (s *Service) AlignBalance(ctx context.Context, actor, id string) error {
	return s.write(ctx, actor, func(sc scope) error {
		acc, err := manageAccount(ctx, sc, id)
		if err != nil {
			return err
		}
		if acc.Type == string(Investment) {
			return invalid("an investment account is valued by its positions")
		}
		bb, err := sc.l.LiveBankBalance(ctx, id)
		if err != nil {
			return err
		}
		if bb == nil {
			return conflict("the account has no single bank balance: link it to one bank account and sync first")
		}
		if !bb.HistoryComplete {
			return conflict("the bank is still loading the account's history: try again later")
		}
		cur, err := money.New(bb.CurrentMinor, acc.Currency)
		if err != nil {
			return err
		}
		today := sc.clock.in(acc.HouseholdID)
		day := comparedOn(today, bb.ClosedOn)
		counted, err := CountedPending(ctx, sc.l, []string{acc.ID}, today, s.now())
		if err != nil {
			return err
		}
		if p, ok := counted[acc.ID]; ok { // its line will bring it: not part of the opening balance
			if cur, err = cur.Sub(p); err != nil {
				return invalid("balance out of range")
			}
		}
		sum, ok, err := sc.l.AccountLiveSum(ctx, acc.ID, day)
		if err != nil {
			return err
		}
		if ok {
			live, err := money.New(acc.OpeningBalanceMinor, acc.Currency)
			if err != nil {
				return err
			}
			lines, err := money.New(sum, acc.Currency)
			if err != nil {
				return err
			}
			if live, err = live.Add(lines); err != nil {
				return invalid("balance out of range")
			}
			// baking the payment into the opening balance would make a Drift the day its line comes
			if waiting, err := s.inTransit(ctx, sc, accountOf(acc), live, cur); err != nil || waiting {
				return err
			}
		}
		now := s.now().Unix()
		if acc, err = s.anchor(ctx, sc, acc, cur, day, bb.AsOf, now, SourceAlign); err != nil {
			return err
		}
		return s.recordDrift(ctx, sc, acc, bb.CurrentMinor, day, 0, 0, now)
	})
}

// bankInfos fills a.Bank for the Accounts the actor may manage and that have a live Bank balance. Drift is computed
// on every live line (not the reader's Balance), as applyBalances does.
func (s *Service) bankInfos(ctx context.Context, sc scope, out []Account, pending map[string]money.Amount) error {
	var ids []string
	idx := map[string]int{}
	for i, a := range out {
		if a.Type == Investment {
			continue
		}
		manages := a.OwnerUserID == sc.actor || (a.HouseholdID != "" && sc.roles[a.HouseholdID] == RoleAdmin)
		if manages {
			ids = append(ids, a.ID)
			idx[a.ID] = i
		}
	}
	rows, err := sc.l.LiveBankBalances(ctx, ids)
	if err != nil || len(rows) == 0 {
		return err
	}
	byDay := map[string][]string{}
	for _, r := range rows {
		day := comparedOn(sc.clock.in(out[idx[r.AccountID]].HouseholdID), r.ClosedOn)
		byDay[day] = append(byDay[day], r.AccountID)
	}
	full := map[string]store.BalanceRow{}
	for day, ids := range byDay {
		all, err := sc.l.AccountBalances(ctx, ids, day)
		if err != nil {
			return err
		}
		for _, r := range all {
			full[r.AccountID] = r
		}
	}
	now := s.now().Unix()
	for _, r := range rows {
		a := &out[idx[r.AccountID]]
		bank, err := money.New(r.CurrentMinor, r.Currency)
		if err != nil {
			continue
		}
		ledgerBal, err := money.New(full[r.AccountID].Minor, r.Currency)
		if err != nil || full[r.AccountID].Overflow {
			continue
		}
		posted := bank // the Bank balance without the pending lines it counts
		if p, ok := pending[r.AccountID]; ok {
			if posted, err = bank.Sub(p); err != nil {
				continue
			}
		}
		drift, err := ledgerBal.Sub(posted)
		if err != nil {
			continue
		}
		sum, ok, err := sc.l.AccountAnchorSum(ctx, r.AccountID, comparedOn(sc.clock.in(a.HouseholdID), r.ClosedOn), anchorCutoff(r.AsOf))
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		sumAmt, _ := money.New(sum, r.Currency)
		opening, err := posted.Sub(sumAmt)
		if err != nil {
			continue
		}
		waiting := false
		if r.HistoryComplete && a.Type != Loan {
			if waiting, err = s.inTransit(ctx, sc, *a, ledgerBal, posted); err != nil {
				return err
			}
			if waiting {
				opening = a.OpeningBalance
			}
		}
		a.Bank = &BankInfo{Balance: bank, AsOf: time.Unix(r.AsOf, 0).UTC(), Drift: drift, AlignOpening: opening, HistoryLoading: !r.HistoryComplete,
			Persistent: r.HistoryComplete && drift.Minor() != 0 && !waiting && a.Type != Loan && r.DriftSyncs >= DriftSyncsThreshold && r.DriftSince > 0 &&
				time.Duration(now-r.DriftSince)*time.Second >= DriftFlagAfter}
	}
	return nil
}
