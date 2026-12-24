package portfolio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// OperationInput records or replaces an Operation. Quantity and Price are decimal text. Amount is required for
// every kind but buy, sale and split (a buy or sale's amount is quantity x price, computed); Fees only for a buy
// or sale. Currency rules: with a Security, amounts are in its currency; without one, in the Account's.
type OperationInput struct {
	Kind       OpKind
	Date       string
	SecurityID string
	Quantity   string
	Price      string
	Amount     *money.Amount
	Fees       *money.Amount
	ExternalID string
}

func operationOf(r store.OperationRow) Operation {
	amt, _ := money.New(r.AmountMinor, r.Currency) // stored currencies were validated on write
	fees, _ := money.New(r.FeesMinor, r.Currency)
	return Operation{ID: r.ID, AccountID: r.AccountID, SecurityID: r.SecurityID, Kind: OpKind(r.Kind), Date: r.Date,
		Quantity: r.Quantity, Price: r.Price, Amount: amt, Fees: fees, ExternalID: r.ExternalID}
}

// build validates in against its Account and Security and returns the row to store.
func (s *Service) build(ctx context.Context, l store.Ledger, a acct, actor string, in OperationInput) (store.OperationRow, error) {
	row := store.OperationRow{AccountID: a.ID, Kind: string(in.Kind), Date: in.Date,
		ExternalID: in.ExternalID, Currency: a.Currency}
	today, err := s.todayOf(ctx, a.OwnerUserID, a.HouseholdID)
	if err != nil {
		return row, err
	}
	switch {
	case !opKinds[in.Kind]:
		return row, invalid("kind")
	case !validDate(in.Date) || in.Date > today:
		return row, invalid("date: a past or current date YYYY-MM-DD")
	case len(in.ExternalID) > 191:
		return row, invalid("externalId")
	}
	needsSecurity := in.Kind == Buy || in.Kind == Sell || in.Kind == Dividend || in.Kind == Split
	forbidsSecurity := in.Kind == Contribution || in.Kind == Withdrawal
	switch {
	case needsSecurity && in.SecurityID == "":
		return row, invalid("securityId is required for a %s", in.Kind)
	case forbidsSecurity && in.SecurityID != "":
		return row, invalid("securityId: a %s concerns the Account, not a Security", in.Kind)
	}
	if in.SecurityID != "" {
		sec, err := accountSecurity(ctx, l, a, actor, in.SecurityID)
		if err != nil {
			return row, err
		}
		row.SecurityID, row.Currency = sec.ID, sec.Currency
	}
	if in.Fees != nil && in.Kind != Buy && in.Kind != Sell {
		return row, invalid("fees are only for a buy or a sale")
	}
	trade := in.Kind == Buy || in.Kind == Sell
	if !trade && in.Kind != Split && (in.Quantity != "" || in.Price != "") {
		return row, invalid("quantity and price are only for a buy, a sale or a split")
	}
	switch in.Kind {
	case Buy, Sell:
		q, err := parsePositive("quantity", in.Quantity)
		if err != nil {
			return row, err
		}
		p, err := parsePositive("price", in.Price)
		if err != nil {
			return row, err
		}
		if in.Amount != nil {
			return row, invalid("amount is computed from quantity and price")
		}
		gross, err := roundMinor(q.Mul(p), row.Currency)
		if err != nil || tooLarge(gross) {
			return row, invalid("amount too large")
		}
		row.AmountMinor, row.Quantity, row.Price = gross, q.String(), p.String()
	case Split:
		r, err := parsePositive("quantity (the split ratio)", in.Quantity)
		if err != nil {
			return row, err
		}
		if r.GreaterThan(maxSplitRatio) || r.Mul(maxSplitRatio).LessThan(decimal.NewFromInt(1)) {
			return row, invalid("quantity (the split ratio): at most %s for one, either way", maxSplitRatio)
		}
		if in.Price != "" || in.Amount != nil {
			return row, invalid("a split has a ratio only")
		}
		row.Quantity = r.String()
	default:
		if in.Amount == nil || in.Amount.Minor() <= 0 {
			return row, invalid("amount: required and positive for a %s", in.Kind)
		}
		if in.Amount.Currency().Code() != row.Currency {
			return row, ledger.ErrCurrencyMismatch
		}
		if tooLarge(in.Amount.Minor()) {
			return row, invalid("amount too large")
		}
		row.AmountMinor = in.Amount.Minor()
	}
	if in.Fees != nil {
		if in.Fees.Minor() < 0 {
			return row, invalid("fees: not negative")
		}
		if in.Fees.Currency().Code() != row.Currency {
			return row, ledger.ErrCurrencyMismatch
		}
		if tooLarge(in.Fees.Minor()) {
			return row, invalid("fees: too large")
		}
		row.FeesMinor = in.Fees.Minor()
	}
	return row, nil
}

// recompute rebuilds the stored Positions of an Account from its Operations; ErrOversell when they no longer
// add up.
func (s *Service) recompute(ctx context.Context, l store.Ledger, accountID string) error {
	if _, err := l.Feed(ctx, accountID); err == nil {
		return nil // the Positions of a Connector-fed Account come from its snapshot, never from Operations
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	rows, err := l.Operations(ctx, store.OperationFilter{AccountIDs: []string{accountID}})
	if err != nil {
		return err
	}
	ops := make([]Operation, len(rows))
	for i, r := range rows {
		ops[i] = operationOf(r)
	}
	hs, err := Replay(ops)
	if err != nil {
		return err
	}
	now := s.now().Unix()
	out := make([]store.PositionRow, 0, len(hs))
	for _, h := range hs {
		out = append(out, store.PositionRow{AccountID: accountID, SecurityID: h.SecurityID, Quantity: h.Quantity.String(),
			CostBasisMinor: h.CostBasis.Minor(), RealizedMinor: h.Realized.Minor(), Currency: h.CostBasis.Currency().Code(), UpdatedAt: now})
	}
	return l.ReplacePositions(ctx, accountID, out)
}

// refuseTooLarge is an ErrInvalid when what the Account now holds of one of the Securities cannot be valued. Only
// what an Operation touches is checked, and never on a delete: that is the way back from a Position already too large.
func (s *Service) refuseTooLarge(ctx context.Context, l store.Ledger, a acct, securityIDs ...string) error {
	hs, err := storedHoldings(ctx, l, a.ID)
	if err != nil {
		return err
	}
	today, err := s.todayOf(ctx, a.OwnerUserID, a.HouseholdID)
	if err != nil {
		return err
	}
	for _, h := range hs {
		if !slices.Contains(securityIDs, h.SecurityID) {
			continue
		}
		if h.Quantity.GreaterThanOrEqual(maxMagnitude) || tooLarge(h.CostBasis.Minor()) {
			return errTooLarge
		}
		sec, err := l.Security(ctx, h.SecurityID)
		if err != nil {
			return err
		}
		price, ok, err := priceOn(ctx, l, sec, []string{a.ID}, today)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		p, err := decimal.NewFromString(price.Price)
		if err != nil {
			return fmt.Errorf("stored price of %s is corrupt", sec.Symbol)
		}
		if v, err := roundMinor(h.Quantity.Mul(p), sec.Currency); err != nil || tooLarge(v) {
			return errTooLarge
		}
	}
	return nil
}

// ErrConnectorPositions: the Account's Positions come from its bank connection (ADR 0017), so an Operation that
// would change them (buy, sale, split) is refused; the others (dividend, interest, fee, contribution,
// withdrawal) are recorded as usual.
var ErrConnectorPositions = fmt.Errorf("%w: this account's positions come from its bank connection", ledger.ErrConflict)

func movesPositions(k OpKind) bool { return k == Buy || k == Sell || k == Split }

// refuseIfFed is ErrConnectorPositions when the Account is Connector-fed and one of kinds moves Positions.
func refuseIfFed(ctx context.Context, l store.Ledger, accountID string, kinds ...OpKind) error {
	moves := false
	for _, k := range kinds {
		moves = moves || movesPositions(k)
	}
	if !moves {
		return nil
	}
	if _, err := l.Feed(ctx, accountID); err == nil {
		return ErrConnectorPositions
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	return nil
}

// RecordOperation records an Operation on an investment Account the actor can see and recomputes its Positions.
func (s *Service) RecordOperation(ctx context.Context, actor, accountID string, in OperationInput) (Operation, error) {
	a, err := s.writableAccount(ctx, actor, accountID)
	if err != nil {
		return Operation{}, err
	}
	var row store.OperationRow
	err = s.st.LedgerWrite(ctx, func(l store.Ledger) error {
		var err error
		if err = refuseIfFed(ctx, l, a.ID, in.Kind); err != nil {
			return err
		}
		if row, err = s.build(ctx, l, a, actor, in); err != nil {
			return err
		}
		if row.ExternalID != "" {
			if dup, err := l.HasExternalOperation(ctx, a.ID, row.ExternalID); err != nil || dup {
				if err == nil {
					err = conflict("externalId already recorded on this account")
				}
				return err
			}
		}
		now := s.now().Unix()
		row.ID, row.CreatedBy, row.CreatedAt, row.UpdatedAt = newID(), actor, now, now
		if err := l.InsertOperation(ctx, row); err != nil {
			return err
		}
		if err := s.audit(ctx, l, actor, row.ID, "create", nil, &row); err != nil {
			return err
		}
		if err := s.recompute(ctx, l, a.ID); err != nil || !movesPositions(in.Kind) {
			return err
		}
		return s.refuseTooLarge(ctx, l, a, row.SecurityID)
	})
	return s.withSecurity(ctx, operationOf(row)), err
}

// operation reads a live Operation of an Account the actor can see.
func (s *Service) operation(ctx context.Context, l store.Ledger, accountID, id string) (store.OperationRow, error) {
	r, err := l.Operation(ctx, id)
	if err != nil {
		return r, notFound(err)
	}
	if r.AccountID != accountID || r.DeletedAt != 0 {
		return r, ledger.ErrNotFound
	}
	return r, nil
}

// UpdateOperation replaces an Operation (kind, date, Security, quantity, price, amounts) and recomputes the
// Positions; ErrConflict (ErrOversell) when the history would no longer add up.
func (s *Service) UpdateOperation(ctx context.Context, actor, accountID, id string, in OperationInput) (Operation, error) {
	a, err := s.writableAccount(ctx, actor, accountID)
	if err != nil {
		return Operation{}, err
	}
	var out store.OperationRow
	err = s.st.LedgerWrite(ctx, func(l store.Ledger) error {
		before, err := s.operation(ctx, l, accountID, id)
		if err != nil {
			return err
		}
		if err := refuseIfFed(ctx, l, a.ID, in.Kind, OpKind(before.Kind)); err != nil {
			return err
		}
		in.ExternalID = before.ExternalID
		row, err := s.build(ctx, l, a, actor, in)
		if err != nil {
			return err
		}
		row.ID, row.CreatedAt, row.CreatedBy, row.UpdatedAt = id, before.CreatedAt, before.CreatedBy, s.now().Unix()
		if err := l.UpdateOperation(ctx, row); err != nil {
			return err
		}
		if err := s.audit(ctx, l, actor, id, "update", &before, &row); err != nil {
			return err
		}
		out = row
		if err := s.recompute(ctx, l, a.ID); err != nil || (!movesPositions(in.Kind) && !movesPositions(OpKind(before.Kind))) {
			return err
		}
		return s.refuseTooLarge(ctx, l, a, before.SecurityID, row.SecurityID)
	})
	return s.withSecurity(ctx, operationOf(out)), err
}

// DeleteOperation deletes an Operation (soft) and recomputes the Positions; ErrConflict when later sales
// depended on it.
func (s *Service) DeleteOperation(ctx context.Context, actor, accountID, id string) error {
	a, err := s.writableAccount(ctx, actor, accountID)
	if err != nil {
		return err
	}
	return s.st.LedgerWrite(ctx, func(l store.Ledger) error {
		before, err := s.operation(ctx, l, accountID, id)
		if err != nil {
			return err
		}
		now := s.now().Unix()
		if err := l.SoftDeleteOperation(ctx, id, now); err != nil {
			return notFound(err)
		}
		after := before
		after.DeletedAt = now
		if err := s.audit(ctx, l, actor, id, "delete", &before, &after); err != nil {
			return err
		}
		return s.recompute(ctx, l, a.ID)
	})
}

// OperationQuery narrows an Account's Operations (zero fields do not filter; dates inclusive).
type OperationQuery struct {
	SecurityID, From, To string
}

// Operations lists an investment Account's Operations oldest first.
func (s *Service) Operations(ctx context.Context, actor, accountID string, q OperationQuery) ([]Operation, error) {
	if _, err := s.investmentAccount(ctx, actor, accountID); err != nil {
		return nil, err
	}
	if (q.From != "" && !validDate(q.From)) || (q.To != "" && !validDate(q.To)) {
		return nil, invalid("from and to are dates YYYY-MM-DD")
	}
	rows, err := s.st.LedgerRead().Operations(ctx, store.OperationFilter{AccountIDs: []string{accountID},
		SecurityID: q.SecurityID, From: q.From, To: q.To})
	out := make([]Operation, 0, len(rows))
	known := map[string]*Security{}
	for _, r := range rows {
		o := operationOf(r)
		if o.SecurityID != "" {
			sec, ok := known[o.SecurityID]
			if !ok {
				if row, e := s.st.LedgerRead().Security(ctx, o.SecurityID); e == nil {
					v := securityOf(row)
					sec = &v
				}
				known[o.SecurityID] = sec
			}
			o.Security = sec
		}
		out = append(out, o)
	}
	return out, err
}

// withSecurity embeds the Operation's Security (left nil when it cannot be read).
func (s *Service) withSecurity(ctx context.Context, o Operation) Operation {
	if o.SecurityID == "" {
		return o
	}
	if row, err := s.st.LedgerRead().Security(ctx, o.SecurityID); err == nil {
		v := securityOf(row)
		o.Security = &v
	}
	return o
}

// --- Plaid Investments hook (ADR 0014: pending, never called against Plaid)

// ImportedOperation is an Operation as an investments Connector reports it.
type ImportedOperation struct {
	ExternalID                                       string
	Kind                                             OpKind
	Date                                             string
	SecuritySymbol, SecurityName, SecurityKind, Curr string
	Quantity, Price                                  string
	Amount, Fees                                     *money.Amount
}

// InvestmentFeed is the seam of an investments Connector (Plaid Investments later): the Operations of one
// account at the provider since a date.
type InvestmentFeed interface {
	Operations(ctx context.Context, externalAccountID, since string) ([]ImportedOperation, error)
}

// FakeFeed is an in-memory InvestmentFeed for tests and development.
type FakeFeed struct {
	Ops  map[string][]ImportedOperation
	Fail error
}

// Operations implements InvestmentFeed.
func (f *FakeFeed) Operations(_ context.Context, externalAccountID, since string) ([]ImportedOperation, error) {
	if f.Fail != nil {
		return nil, f.Fail
	}
	var out []ImportedOperation
	for _, o := range f.Ops[externalAccountID] {
		if o.Date >= since {
			out = append(out, o)
		}
	}
	return out, nil
}

// ImportOperations records what feed reports for externalAccountID into an investment Account, creating
// unknown Securities and skipping Operations already imported (same external id). It returns how many were new.
func (s *Service) ImportOperations(ctx context.Context, actor, accountID string, feed InvestmentFeed, externalAccountID, since string) (int, error) {
	a, err := s.investmentAccount(ctx, actor, accountID)
	if err != nil {
		return 0, err
	}
	imported, err := feed.Operations(ctx, externalAccountID, since)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, o := range imported {
		if o.ExternalID == "" {
			return n, invalid("imported operation without external id")
		}
		in := OperationInput{Kind: o.Kind, Date: o.Date, Quantity: o.Quantity, Price: o.Price, Amount: o.Amount,
			Fees: o.Fees, ExternalID: o.ExternalID}
		if o.SecuritySymbol != "" {
			sec, err := s.securityFor(ctx, actor, o, a.Currency)
			if err != nil {
				return n, err
			}
			in.SecurityID = sec.ID
		}
		if _, err := s.RecordOperation(ctx, actor, a.ID, in); err != nil {
			if errors.Is(err, ledger.ErrConflict) && !errors.Is(err, ErrOversell) && !errors.Is(err, ErrConnectorPositions) {
				continue // already imported
			}
			return n, err
		}
		n++
	}
	return n, nil
}

// securityFor is actor's own Security for an imported Operation (recording it makes it the Account's).
func (s *Service) securityFor(ctx context.Context, actor string, o ImportedOperation, fallbackCurrency string) (Security, error) {
	cur := o.Curr
	if cur == "" {
		cur = fallbackCurrency
	}
	have, err := s.st.LedgerRead().SecuritiesBySymbol(ctx, actor, "", upper(o.SecuritySymbol), cur)
	if err != nil {
		return Security{}, err
	}
	for _, r := range have {
		if o.SecurityKind == "" || o.SecurityKind == r.Kind {
			return securityOf(r), nil
		}
	}
	name, kind := o.SecurityName, o.SecurityKind
	if name == "" {
		name = o.SecuritySymbol
	}
	if kind == "" {
		kind = KindStock
	}
	return s.CreateSecurity(ctx, actor, SecurityInput{Symbol: o.SecuritySymbol, Name: name, Currency: cur, Kind: kind})
}

func upper(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

// opSnapshot is the stored form of an Operation in the audit trail (ADR 0004: History of who changed what, and
// when, kept after a delete). Never change a field's meaning: add fields, or bump V.
type opSnapshot struct {
	V          int          `json:"v"`
	AccountID  string       `json:"accountId"`
	SecurityID string       `json:"securityId,omitempty"`
	Kind       string       `json:"kind"`
	Date       string       `json:"date"`
	Quantity   string       `json:"quantity,omitempty"`
	Price      string       `json:"price,omitempty"`
	Amount     money.Amount `json:"amount"`
	Fees       money.Amount `json:"fees"`
	ExternalID string       `json:"externalId,omitempty"`
	DeletedAt  int64        `json:"deletedAt,omitempty"`
}

func snapOf(r *store.OperationRow) string {
	if r == nil {
		return ""
	}
	amt, _ := money.New(r.AmountMinor, r.Currency)
	fees, _ := money.New(r.FeesMinor, r.Currency)
	b, err := json.Marshal(opSnapshot{V: 1, AccountID: r.AccountID, SecurityID: r.SecurityID, Kind: r.Kind, Date: r.Date,
		Quantity: r.Quantity, Price: r.Price, Amount: amt, Fees: fees, ExternalID: r.ExternalID, DeletedAt: r.DeletedAt})
	if err != nil {
		panic(err) // snapshots always marshal
	}
	return string(b)
}

func (s *Service) audit(ctx context.Context, l store.Ledger, actor, id, action string, before, after *store.OperationRow) error {
	return l.InsertAudit(ctx, store.AuditRow{ID: newID(), EntityType: "operation", EntityID: id, Action: action, ActorID: actor,
		At: s.now().Unix(), Before: snapOf(before), After: snapOf(after)})
}
