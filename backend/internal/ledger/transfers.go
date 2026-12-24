package ledger

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Transfer is a movement between two Accounts: an outgoing leg on From and an incoming leg on To, linked by
// ID. Transfers are neither income nor spending.
type Transfer struct {
	ID  string
	Out Transaction
	In  Transaction
}

// TransferInput records a Transfer. Amount is positive, in the From Account's currency. Between two
// currencies Rate is required (To units per From unit, an exact decimal such as "1.10"); between the same
// currency it must be empty.
type TransferInput struct {
	FromAccountID string
	ToAccountID   string
	Amount        money.Amount
	Rate          string
	Date          Date
	Description   string
	Note          string
	// IdempotencyKey is the client's key for this entry ("" for none): a second Record or Transfer with it records nothing.
	IdempotencyKey string
}

// Transfer records both legs of a Transfer between two Accounts actor can see. Each leg takes its Account's
// owner: a personal Account's leg is the actor's own line outside any Household, a joint Account's leg is
// Shared. ErrCurrencyMismatch: Amount is not in From's currency, or the currencies differ and Rate is empty.
// The rate is stored normalised ("162.50" → "162.5"); a converted amount of zero is ErrInvalid.
func (s *Service) Transfer(ctx context.Context, actor string, in TransferInput) (Transfer, error) {
	if in.Amount.Minor() <= 0 {
		return Transfer{}, invalid("amount: must be positive")
	}
	if in.FromAccountID == in.ToAccountID {
		return Transfer{}, invalid("toAccountId: same account")
	}
	tr := Transfer{ID: newID()}
	err := s.write(ctx, actor, func(sc scope) error {
		id, err := recorded(ctx, sc, in.IdempotencyKey, "transfer", in)
		if err != nil {
			return err
		}
		if id != "" {
			tr, err = replayedTransfer(ctx, sc, id)
			return err
		}
		from, err := sc.account(ctx, in.FromAccountID, false)
		if err != nil {
			return err
		}
		to, err := sc.account(ctx, in.ToAccountID, false)
		if err != nil {
			return err
		}
		inAmount, rate := in.Amount, ""
		switch {
		case in.Amount.Currency().Code() != from.Currency:
			return ErrCurrencyMismatch
		case from.Currency == to.Currency && in.Rate != "":
			return invalid("rate: only between two currencies")
		case from.Currency != to.Currency && in.Rate == "":
			return ErrCurrencyMismatch
		case from.Currency != to.Currency:
			r, err := money.ParseRate(in.Rate)
			if err != nil {
				return invalid("%v", err)
			}
			if inAmount, err = in.Amount.Convert(r, to.Currency); err != nil {
				return invalid("%v", err)
			}
			if inAmount.Minor() == 0 {
				return invalid("amount: converts to zero at this rate")
			}
			rate = r.String()
		}
		outAmount, err := money.MulRatio(in.Amount, -1, 1)
		if err != nil {
			return err
		}
		legs := []struct {
			acc string
			amt money.Amount
			out *Transaction
		}{{from.ID, outAmount, &tr.Out}, {to.ID, inAmount, &tr.In}}
		now := s.now().Unix()
		for _, leg := range legs {
			row, err := s.row(ctx, sc, TransactionInput{AccountID: leg.acc, Amount: leg.amt, Date: in.Date,
				Description: in.Description, Note: in.Note}, nil)
			if err != nil {
				return err
			}
			row.ID, row.TransferID, row.Rate, row.CreatedBy, row.CreatedAt, row.UpdatedAt = newID(), tr.ID, rate, actor, now, now
			if err := sc.l.InsertTransaction(ctx, row); err != nil {
				return err
			}
			*leg.out = transactionOf(row)
			if err := s.audit(ctx, sc, "transaction", row.ID, "create", nil, lineSnap(row)); err != nil {
				return err
			}
		}
		return keep(ctx, sc, in.IdempotencyKey, "transfer", in, tr.ID, now)
	})
	return tr, err
}

// Spending is what was spent per currency (positive minor units) in the Transactions actor can see that match
// f (Cursor and Limit ignored). Lines in income categories are excluded, outflows included. Lines in expense
// categories are netted per category, so a refund lowers its category's spending, floored at zero.
// Uncategorised outflows count gross (an uncategorised inflow may be income, so it nets nothing). Transfer
// legs are excluded: a Transfer is neither income nor spending.
func (s *Service) Spending(ctx context.Context, actor string, f Filter) (map[string]money.Amount, error) {
	out := map[string]money.Amount{}
	err := s.read(ctx, actor, func(sc scope) error {
		q, err := query(ctx, sc, f)
		if err != nil {
			return err
		}
		rows, err := sc.l.SpendingRows(ctx, q)
		if err != nil {
			return err
		}
		net, err := netByCategory(rows)
		if err != nil {
			return err
		}
		for k, n := range net {
			sum, ok := out[k.currency]
			if !ok {
				sum, _ = money.New(0, k.currency)
			}
			if sum, err = sum.Add(n); err != nil {
				return err
			}
			out[k.currency] = sum
		}
		return nil
	})
	return out, err
}

// spendKey is one category ("" when uncategorised) in one currency.
type spendKey struct{ category, currency string }

// netByCategory is the Spending rule per category and currency: positive amounts only (a category netting to a
// refund or zero is left out), income categories and Transfer legs excluded, uncategorised inflows ignored.
func netByCategory(rows []store.SpendingRow) (map[spendKey]money.Amount, error) {
	net := map[spendKey]money.Amount{}
	for _, r := range rows {
		switch {
		case r.TransferID != "", r.CategoryKind == string(KindIncome), r.CategoryID == "" && r.AmountMinor > 0:
			continue
		}
		k := spendKey{r.CategoryID, r.Currency}
		amt, err := money.New(r.AmountMinor, r.Currency)
		if err != nil {
			return nil, err
		}
		if sum, ok := net[k]; ok {
			if amt, err = sum.Add(amt); err != nil {
				return nil, err
			}
		}
		net[k] = amt
	}
	out := map[spendKey]money.Amount{}
	for k, n := range net {
		if n.Minor() >= 0 {
			continue
		}
		pos, err := money.MulRatio(n, -1, 1)
		if err != nil {
			return nil, err
		}
		out[k] = pos
	}
	return out, nil
}

// netIncomeByCategory is the income counterpart of netByCategory, per category and currency: the positive net
// of each income category, plus uncategorised inflows (Spending ignores them because they may be income, a
// Cashflow counts them), plus what an expense category took in beyond what it spent (cash paid in, a refund of an
// earlier month), which Spending floors at zero: no line is ever lost between the two. Transfer legs are excluded; a
// category netting to zero or less is left out. Any view of a month's income should use it.
func netIncomeByCategory(rows []store.SpendingRow) (map[spendKey]money.Amount, error) {
	out := map[spendKey]money.Amount{}
	for _, r := range rows {
		if r.TransferID != "" || r.CategoryID == "" && r.AmountMinor <= 0 {
			continue
		}
		k := spendKey{r.CategoryID, r.Currency}
		amt, err := money.New(r.AmountMinor, r.Currency)
		if err != nil {
			return nil, err
		}
		if sum, ok := out[k]; ok {
			if amt, err = sum.Add(amt); err != nil {
				return nil, err
			}
		}
		out[k] = amt
	}
	for k, a := range out {
		if a.Minor() <= 0 {
			delete(out, k)
		}
	}
	return out, nil
}

// UnlinkTransfer turns the two legs of the Transfer that line id belongs to back into ordinary lines (for a pair
// a Connector import recognised wrongly). Both legs must be visible to the actor (ErrForbidden when one is not);
// a line that is no Transfer leg is ErrConflict. No automatic pass links them again. Each leg gets an audit row.
func (s *Service) UnlinkTransfer(ctx context.Context, actor, id string) error {
	return s.write(ctx, actor, func(sc scope) error {
		t, err := sc.line(ctx, id, false)
		if err != nil {
			return err
		}
		if t.TransferID == "" {
			return conflict("the line is not a transfer leg")
		}
		legs, err := sc.l.TransferLegs(ctx, t.TransferID)
		if err != nil {
			return err
		}
		for _, leg := range legs {
			if _, err := sc.line(ctx, leg.ID, true); err != nil {
				return ErrForbidden
			}
		}
		for _, leg := range legs {
			if err := sc.l.SetHandsOff(ctx, leg.ID, true); err != nil {
				return err
			}
		}
		return s.unlinkLegs(ctx, sc, legs, s.now().Unix())
	})
}

// unlinkLegs makes the legs ordinary lines again (transfer link and rate cleared), with an audit row each. A leg
// still uncategorised gets back the category linking cleared (see clearedByLink), when that category still exists.
func (s *Service) unlinkLegs(ctx context.Context, sc scope, legs []store.TransactionRow, now int64) error {
	for _, before := range legs {
		after := before
		after.TransferID, after.Rate, after.UpdatedAt = "", "", now
		if err := sc.l.SetTransferID(ctx, before.ID, "", now); err != nil {
			return err
		}
		if before.CategoryID == "" {
			cat, source, err := s.clearedByLink(ctx, sc, before)
			if err != nil {
				return err
			}
			if cat != "" {
				after.CategoryID, after.CategorySource = cat, source
				if err := sc.l.UpdateTransaction(ctx, after); err != nil {
					return err
				}
			}
		}
		if err := s.audit(ctx, sc, "transaction", after.ID, "update", lineSnap(before), lineSnap(after)); err != nil {
			return err
		}
	}
	return nil
}

// clearedByLink is the category the audit trail shows t had just before it became a leg of its Transfer (cleared
// by import-time detection), "" when none or when that category no longer exists. A manually recorded Transfer's
// legs never had one.
func (s *Service) clearedByLink(ctx context.Context, sc scope, t store.TransactionRow) (string, string, error) {
	entries, err := sc.l.Audit(ctx, "transaction", t.ID) // newest first
	if err != nil {
		return "", "", err
	}
	for _, e := range entries {
		var after, before lineSnapshot
		if e.After == "" || json.Unmarshal([]byte(e.After), &after) != nil || after.TransferID != t.TransferID {
			continue
		}
		if e.Before == "" {
			return "", "", nil // created as a leg
		}
		if json.Unmarshal([]byte(e.Before), &before) != nil {
			return "", "", nil
		}
		if before.TransferID == t.TransferID {
			continue // a later change of a line that already was a leg (a provider update of its description)
		}
		if before.CategoryID == "" {
			return "", "", nil
		}
		if _, err := sc.l.Category(ctx, before.CategoryID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return "", "", nil
			}
			return "", "", err
		}
		source := before.CategorySource // absent in entries written before ADR 0016: a User's, the safe reading
		if source == "" {
			source = store.SourceUser
		}
		return before.CategoryID, source, nil
	}
	return "", "", nil
}
