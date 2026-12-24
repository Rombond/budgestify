package ledger

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Settlements (ADR 0013): a debtor records a payment (paid), the creditor confirms it (confirmed), either
// party may cancel it while paid. Paid and confirmed ones reduce the balances; cancelled ones do not. A
// Transaction on the creditor's personal Account that shows the payment confirms it at once.

// SettlementStatus is where a Settlement stands.
type SettlementStatus string

// Settlement statuses.
const (
	SettlementPaid      SettlementStatus = "paid"
	SettlementConfirmed SettlementStatus = "confirmed"
	SettlementCancelled SettlementStatus = "cancelled"
)

// SettlementMatchDays is how far a Transaction's date may be from the Settlement's to confirm it.
const SettlementMatchDays = 5

// Settlement is a payment between two Members of a Household.
type Settlement struct {
	ID            string
	HouseholdID   string
	From, To      string // Member ids
	Amount        money.Amount
	Date          Date
	Status        SettlementStatus
	TransactionID string // the creditor's line that received it
	// PaidTransactionID is the debtor's line that paid it.
	PaidTransactionID string
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// SettlementInput records a Settlement. From defaults to the actor; Date to today (not in the future).
type SettlementInput struct {
	From, To      string
	Amount        money.Amount
	Date          Date
	TransactionID string
}

func settlementOf(r store.SettlementRow) Settlement {
	a, _ := money.New(r.AmountMinor, r.Currency)
	return Settlement{ID: r.ID, HouseholdID: r.HouseholdID, From: r.From, To: r.To, Amount: a, Date: Date(r.Date),
		Status: SettlementStatus(r.Status), TransactionID: r.TransactionID, PaidTransactionID: r.PaidTransactionID,
		CreatedAt: time.Unix(r.CreatedAt, 0).UTC(), UpdatedAt: time.Unix(r.UpdatedAt, 0).UTC()}
}

func settlementSnap(r store.SettlementRow) map[string]any {
	return map[string]any{"v": 1, "subject": "settlement", "settlementId": r.ID, "from": r.From, "to": r.To,
		"amount": map[string]any{"minor": r.AmountMinor, "currency": r.Currency}, "date": r.Date, "status": r.Status,
		"transactionId": r.TransactionID, "paidTransactionId": r.PaidTransactionID}
}

// Settlements lists a Household's Settlements, newest first (Members).
func (s *Service) Settlements(ctx context.Context, actor, householdID string) ([]Settlement, error) {
	out := []Settlement{}
	err := s.read(ctx, actor, func(sc scope) error {
		if err := sc.member(householdID); err != nil {
			return err
		}
		rows, err := sc.l.Settlements(ctx, householdID)
		for _, r := range rows {
			out = append(out, settlementOf(r))
		}
		return err
	})
	return out, err
}

func findPerson(ps []person, id string) (person, bool) {
	for _, p := range ps {
		if p.ID == id {
			return p, true
		}
	}
	return person{}, false
}

// mayAct: the actor is one of the parties who can log in and are Members, or an admin when a party is a
// Guest or someone who left. An admin never proxies for a party against the counterparties they themselves are
// (they could settle with a person who cannot answer): acting lists who acts, counter the other side.
func (sc scope) mayAct(householdID string, ps []person, acting []string, counter ...string) bool {
	needsAdmin := false
	for _, id := range acting {
		p, _ := findPerson(ps, id)
		if p.Guest || !p.Active {
			needsAdmin = true
		} else if id == sc.actor {
			return true
		}
	}
	return needsAdmin && !slices.Contains(counter, sc.actor) && sc.admin(householdID) == nil
}

// reduces refuses (ErrInvalid) a Settlement with a Guest or former Member unless it reduces what that person
// is already owed or owes: they owe and pay (from), or are owed and are paid (to), no more than the balance.
func (sc scope) reduces(ctx context.Context, row store.SettlementRow, ps []person) error {
	var res Balances
	var amount money.Amount
	check := func(id string, wantOwed bool) error {
		p, _ := findPerson(ps, id)
		if !p.Guest && p.Active {
			return nil
		}
		if res.ReferenceCurrency == "" {
			var err error
			if res, err = sc.balances(ctx, row.HouseholdID); err != nil {
				return err
			}
			a, _ := money.New(row.AmountMinor, row.Currency)
			conv := sc.converter(ctx, tree{householdID: row.HouseholdID, currency: res.ReferenceCurrency})
			c, ok, err := conv.convert(a, row.Date)
			if err != nil {
				return err
			}
			if !ok {
				return invalid("amount: no exchange rate to check it against the balance")
			}
			amount = c
		}
		for _, m := range res.Members {
			if m.ID != id {
				continue
			}
			if net := m.Net.Minor(); (wantOwed && net >= amount.Minor()) || (!wantOwed && -net >= amount.Minor()) {
				return nil
			}
		}
		return invalid("a Settlement with a Guest or former Member must reduce their balance")
	}
	if err := check(row.From, false); err != nil {
		return err
	}
	return check(row.To, true)
}

// CreateSettlement records a payment from a debtor to a creditor, `paid`, or `confirmed` at once when
// TransactionID proves it. The debtor records it (a Guest or former Member debtor: a Household admin). The
// creditor may instead record one from the debtor to themselves: forgiving the debt, `confirmed` directly.
func (s *Service) CreateSettlement(ctx context.Context, actor, householdID string, in SettlementInput) (Settlement, error) {
	var row store.SettlementRow
	err := s.write(ctx, actor, func(sc scope) error {
		if err := sc.member(householdID); err != nil {
			return err
		}
		if in.From == "" {
			in.From = actor
		}
		ps, err := sc.people(ctx, householdID, true)
		if err != nil {
			return err
		}
		from, fromKnown := findPerson(ps, in.From)
		_, toKnown := findPerson(ps, in.To)
		switch {
		case !fromKnown || !toKnown:
			return invalid("fromMemberId, toMemberId: not Members of the Household")
		case in.From == in.To:
			return invalid("a Member cannot pay themselves")
		case in.Amount.Minor() <= 0:
			return invalid("amount: positive")
		case in.Amount.TooLarge():
			return errTooLarge
		case in.Date != "" && (!in.Date.valid() || string(in.Date) > sc.clock.in(householdID)):
			return invalid("date: not in the future")
		}
		forgive := in.To == actor && in.From != actor
		switch {
		case forgive:
		case from.Guest || !from.Active:
			if err := sc.admin(householdID); err != nil {
				return err
			}
		case in.From != actor:
			return ErrForbidden
		}
		date := string(in.Date)
		if date == "" {
			date = sc.clock.in(householdID)
		}
		now := s.now().Unix()
		row = store.SettlementRow{ID: newID(), HouseholdID: householdID, From: in.From, To: in.To,
			AmountMinor: in.Amount.Minor(), Currency: in.Amount.Currency().Code(), Date: date,
			Status: string(SettlementPaid), CreatedBy: actor, CreatedAt: now, UpdatedAt: now}
		if err := sc.reduces(ctx, store.SettlementRow{HouseholdID: householdID, From: in.From, To: in.To,
			AmountMinor: in.Amount.Minor(), Currency: in.Amount.Currency().Code(), Date: date}, ps); err != nil {
			return err
		}
		switch {
		case forgive:
			if in.TransactionID != "" {
				return invalid("transactionId: a forgiven debt has no payment")
			}
			row.Status = string(SettlementConfirmed)
		case in.TransactionID != "":
			if err := sc.proves(ctx, row, in.TransactionID); err != nil {
				return err
			}
			row.Status, row.TransactionID = string(SettlementConfirmed), in.TransactionID
		}
		if err := settlementConflict(sc.l.InsertSettlement(ctx, row)); err != nil {
			return err
		}
		return s.auditSharing(ctx, sc, householdID, "create", nil, settlementSnap(row))
	})
	return settlementOf(row), err
}

func settlementConflict(err error) error {
	if errors.Is(err, store.ErrConflict) {
		return conflict("the Transaction already confirms a Settlement")
	}
	return err
}

// settlement reads a Settlement of a Household the actor belongs to (404 otherwise).
func (sc scope) settlement(ctx context.Context, id string) (store.SettlementRow, []person, error) {
	r, err := sc.l.Settlement(ctx, id)
	if err != nil {
		return r, nil, notFound(err)
	}
	if err := sc.member(r.HouseholdID); err != nil {
		return r, nil, err
	}
	ps, err := sc.people(ctx, r.HouseholdID, true)
	return r, ps, err
}

// ConfirmSettlement: the creditor confirms they were paid (a Guest or former creditor: a Household admin).
func (s *Service) ConfirmSettlement(ctx context.Context, actor, id string) (Settlement, error) {
	return s.changeSettlement(ctx, actor, id, func(sc scope, r *store.SettlementRow, ps []person) error {
		if !sc.mayAct(r.HouseholdID, ps, []string{r.To}, r.From) {
			return ErrForbidden
		}
		if r.Status != string(SettlementPaid) {
			return conflict("the Settlement is %s", r.Status)
		}
		r.Status = string(SettlementConfirmed)
		return nil
	})
}

// CancelSettlement: either party cancels a paid Settlement; only the creditor reopens a confirmed one (a Guest
// or former party: a Household admin).
func (s *Service) CancelSettlement(ctx context.Context, actor, id string) (Settlement, error) {
	return s.changeSettlement(ctx, actor, id, func(sc scope, r *store.SettlementRow, ps []person) error {
		parties, counter := []string{r.From, r.To}, []string(nil)
		if r.Status == string(SettlementConfirmed) {
			parties, counter = parties[1:], []string{r.From}
		}
		if !sc.mayAct(r.HouseholdID, ps, parties, counter...) {
			return ErrForbidden
		}
		if r.Status != string(SettlementPaid) && r.Status != string(SettlementConfirmed) {
			return conflict("the Settlement is %s", r.Status)
		}
		r.Status = string(SettlementCancelled)
		// its lines go back to income and spending, and can be linked again (#150)
		r.TransactionID, r.PaidTransactionID = "", ""
		return nil
	})
}

// MatchSettlement links a line of the actor's own to a Settlement, which takes it out of income and spending. The
// creditor's shows they were paid: a paid Settlement becomes confirmed. The debtor's shows which line paid, and changes
// no status: only the creditor can say the money arrived.
func (s *Service) MatchSettlement(ctx context.Context, actor, id, transactionID string) (Settlement, error) {
	return s.changeSettlement(ctx, actor, id, func(sc scope, r *store.SettlementRow, ps []person) error {
		if !sc.mayAct(r.HouseholdID, ps, []string{r.From, r.To}) {
			return ErrForbidden
		}
		if r.Status == string(SettlementCancelled) {
			return conflict("the Settlement is %s", r.Status)
		}
		// a link whose Transaction was deleted frees its slot: another line can replace it (#150)
		if (r.From == sc.actor && r.PaidTransactionID != "") || (r.From != sc.actor && r.TransactionID != "") {
			side := r.PaidTransactionID
			if r.From != sc.actor {
				side = r.TransactionID
			}
			if t, err := sc.line(ctx, side, true); err != nil || t.DeletedAt != 0 {
				if r.From == sc.actor {
					r.PaidTransactionID = ""
				} else {
					r.TransactionID = ""
				}
			} else {
				return conflict("the Settlement already has this side's Transaction")
			}
		}
		if r.From == sc.actor {
			if err := sc.matches(ctx, *r, transactionID, r.From, -r.AmountMinor); err != nil {
				return err
			}
			r.PaidTransactionID = transactionID
			return nil
		}
		if err := sc.proves(ctx, *r, transactionID); err != nil {
			return err
		}
		r.Status, r.TransactionID = string(SettlementConfirmed), transactionID
		return nil
	})
}

// UnlinkSettlement removes the actor's own Transaction link from a Settlement: the line goes back to income and
// spending, while the Settlement keeps its status and the other side's link. Each side unlinks the line it linked.
func (s *Service) UnlinkSettlement(ctx context.Context, actor, id string) (Settlement, error) {
	return s.changeSettlement(ctx, actor, id, func(sc scope, r *store.SettlementRow, _ []person) error {
		if sc.actor != r.From && sc.actor != r.To {
			return ErrForbidden // a line is its party's own: not even an admin acts for them here
		}
		if r.From == sc.actor {
			if r.PaidTransactionID == "" {
				return conflict("the Settlement has no Transaction on this side")
			}
			r.PaidTransactionID = ""
			return nil
		}
		if r.TransactionID == "" {
			return conflict("the Settlement has no Transaction on this side")
		}
		r.TransactionID = ""
		return nil
	})
}

// dropStaleSettlementLink unlinks a Transaction from the Settlement it proved or paid once an edit means the line
// no longer shows that payment (#150): the line goes back to income and spending, and the Settlement keeps the old
// link in its History, and the other side's link. A line that still shows the payment keeps its link.
func (s *Service) dropStaleSettlementLink(ctx context.Context, sc scope, t store.TransactionRow) error {
	st, err := sc.l.SettlementOf(ctx, t.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	party, minor := st.To, st.AmountMinor
	if st.PaidTransactionID == t.ID {
		party, minor = st.From, -st.AmountMinor
	}
	err = sc.shows(ctx, st, t, party, minor)
	if !errors.Is(err, ErrInvalid) {
		return err // nil: the edit still shows the payment
	}
	before := st
	if st.PaidTransactionID == t.ID {
		st.PaidTransactionID = ""
	} else {
		st.TransactionID = ""
	}
	st.UpdatedAt = s.now().Unix()
	if err := sc.l.UpdateSettlement(ctx, st); err != nil {
		return err
	}
	return s.auditSharing(ctx, sc, st.HouseholdID, "update", settlementSnap(before), settlementSnap(st))
}

func (s *Service) changeSettlement(ctx context.Context, actor, id string, fn func(scope, *store.SettlementRow, []person) error) (Settlement, error) {
	var row store.SettlementRow
	err := s.write(ctx, actor, func(sc scope) error {
		var ps []person
		var err error
		if row, ps, err = sc.settlement(ctx, id); err != nil {
			return err
		}
		before := row
		if err := fn(sc, &row, ps); err != nil {
			return err
		}
		row.UpdatedAt = s.now().Unix()
		if err := settlementConflict(sc.l.UpdateSettlement(ctx, row)); err != nil {
			return err
		}
		return s.auditSharing(ctx, sc, row.HouseholdID, "update", settlementSnap(before), settlementSnap(row))
	})
	return settlementOf(row), err
}

// proves checks that the Transaction (visible to the actor, 404) shows the Settlement paid: a line of the
// creditor's own (their personal line: not a Shared one, which the balances count, and not another User's),
// recorded outside any Household or in this one, on one of their personal Accounts, an inflow of exactly the
// Settlement's amount and currency, dated within SettlementMatchDays of the Settlement's date (an incoming
// Transfer leg qualifies). ErrInvalid otherwise.
func (sc scope) proves(ctx context.Context, r store.SettlementRow, transactionID string) error {
	return sc.matches(ctx, r, transactionID, r.To, r.AmountMinor)
}

// matches is proves for either party: party's own line of exactly minor (an outflow for the debtor).
func (sc scope) matches(ctx context.Context, r store.SettlementRow, transactionID, party string, minor int64) error {
	t, err := sc.line(ctx, transactionID, false)
	if err != nil {
		return err
	}
	return sc.shows(ctx, r, t, party, minor)
}

// shows is matches for a line already read, whoever the actor is.
func (sc scope) shows(ctx context.Context, r store.SettlementRow, t store.TransactionRow, party string, minor int64) error {
	acc, err := sc.l.Account(ctx, t.AccountID)
	if err != nil {
		return notFound(err)
	}
	d1, e1 := time.Parse("2006-01-02", t.Date)
	d2, e2 := time.Parse("2006-01-02", r.Date)
	switch {
	case e1 != nil || e2 != nil:
		return invalid("transactionId: date")
	case t.OwnerUserID == "" || t.OwnerUserID != party || acc.OwnerUserID != party:
		return invalid("transactionId: not their own line on a personal Account")
	case t.HouseholdID != "" && t.HouseholdID != r.HouseholdID:
		return invalid("transactionId: a line of another Household")
	case t.AmountMinor != minor || t.Currency != r.Currency:
		return invalid("transactionId: not the Settlement's amount")
	case d1.Sub(d2).Abs() > SettlementMatchDays*24*time.Hour:
		return invalid("transactionId: more than %d days from the Settlement", SettlementMatchDays)
	}
	return nil
}
