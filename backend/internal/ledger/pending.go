package ledger

import (
	"context"
	"time"

	"github.com/Rombond/budgestify/backend/internal/merchant"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// PendingDays is how long a pending line is shown: a bank that neither posts nor removes it by then has forgotten it.
const PendingDays = 10

// PendingLine is a purchase a bank announced and has not posted yet. It is shown beside the figures, never counted in
// them: its amount may still change (a tip, a fuel authorisation), and the Bank balance is the posted one.
type PendingLine struct {
	ID, AccountID, Description, CategoryID string
	Amount                                 money.Amount
	Date                                   Date
}

// applyPending updates a connection's pending lines with a sync: what the bank announces, posts and removes.
func (s *Service) applyPending(ctx context.Context, sc scope, imp *importer, b ImportBatch, accounts map[string]store.AccountRow) error {
	for _, in := range b.Lines { // posted under the same id
		if err := sc.l.DeletePending(ctx, in.ExternalID); err != nil {
			return err
		}
	}
	for _, id := range b.Removed {
		if err := sc.l.DeletePending(ctx, id); err != nil {
			return err
		}
	}
	gone := map[string]bool{}
	for _, id := range b.Removed {
		gone[id] = true
	}
	for _, in := range b.Pending {
		acc, ok := accounts[in.AccountID]
		if !ok || gone[in.ExternalID] || !in.Date.valid() || in.Amount.Minor() == 0 || in.Amount.TooLarge() || in.Amount.Currency().Code() != acc.Currency {
			continue
		}
		desc := truncate(in.Description, 500)
		// the category the import would give
		row := store.TransactionRow{AccountID: acc.ID, AmountMinor: in.Amount.Minor(), Currency: acc.Currency, Date: string(in.Date), Description: desc,
			HouseholdID: acc.HouseholdID, OwnerUserID: acc.OwnerUserID, MerchantKey: merchant.KeyFor(desc, in.MerchantName)}
		rule, err := imp.book.pick(ctx, row)
		if err != nil {
			return err
		}
		p := store.PendingRow{ExternalID: in.ExternalID, ConnectionID: b.ConnectionID, AccountID: acc.ID, AmountMinor: row.AmountMinor,
			Currency: row.Currency, Date: row.Date, Description: desc}
		if rule != nil {
			p.CategoryID = rule.CategoryID
		}
		if err := sc.l.PutPending(ctx, p); err != nil {
			return err
		}
	}
	return sc.l.ExpirePending(ctx, b.ConnectionID, pendingSince(s.now()))
}

func pendingSince(now time.Time) string {
	return now.UTC().AddDate(0, 0, -PendingDays).Format(time.DateOnly)
}

// Pending lists the pending lines of the actor's personal Accounts (householdID ""), or of the joint Accounts of one of
// their Households; with accountID, of that Account only.
func (s *Service) Pending(ctx context.Context, actor, householdID, accountID string) ([]PendingLine, error) {
	out := []PendingLine{}
	err := s.read(ctx, actor, func(sc scope) error {
		var ids []string
		if accountID != "" {
			a, err := sc.account(ctx, accountID, false)
			if err != nil {
				return err
			}
			ids = []string{a.ID}
		} else {
			if householdID != "" {
				if err := sc.member(householdID); err != nil {
					return err
				}
			}
			accs, err := sc.l.Accounts(ctx, actor, sc.householdIDs())
			if err != nil {
				return err
			}
			for _, a := range accs {
				if a.DeletedAt == 0 && a.HouseholdID == householdID {
					ids = append(ids, a.ID)
				}
			}
		}
		rows, err := sc.l.Pending(ctx, ids, pendingSince(s.now()))
		for _, r := range rows {
			a, merr := money.New(r.AmountMinor, r.Currency)
			if merr != nil {
				return merr
			}
			out = append(out, PendingLine{ID: r.ExternalID, AccountID: r.AccountID, Description: r.Description, CategoryID: r.CategoryID, Amount: a, Date: Date(r.Date)})
		}
		return err
	})
	return out, err
}
