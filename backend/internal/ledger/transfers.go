package ledger

import (
	"context"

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
		return nil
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
// Cashflow counts them). Transfer legs are excluded; a category netting to zero or less is left out. Used by the
// Cashflow; any view of a month's income should use it too.
func netIncomeByCategory(rows []store.SpendingRow) (map[spendKey]money.Amount, error) {
	out := map[spendKey]money.Amount{}
	for _, r := range rows {
		isIncome := r.CategoryKind == string(KindIncome) || (r.CategoryID == "" && r.AmountMinor > 0)
		if r.TransferID != "" || !isIncome {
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
