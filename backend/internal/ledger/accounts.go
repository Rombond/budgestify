package ledger

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// AccountType is the kind of an Account.
type AccountType string

// Account types.
const (
	Checking     AccountType = "checking"
	Savings      AccountType = "savings"
	CreditCard   AccountType = "credit_card"
	Loan         AccountType = "loan"
	LineOfCredit AccountType = "line_of_credit"
	Investment   AccountType = "investment"
	Cash         AccountType = "cash"
	OtherAccount AccountType = "other"
)

// InvestmentSubtype is the kind of an investment Account.
type InvestmentSubtype string

// Investment subtypes.
const (
	TFSA            InvestmentSubtype = "tfsa"
	RRSP            InvestmentSubtype = "rrsp"
	FHSA            InvestmentSubtype = "fhsa"
	NonRegistered   InvestmentSubtype = "non_registered"
	Crypto          InvestmentSubtype = "crypto"
	OtherInvestment InvestmentSubtype = "other"
)

var accountTypes = map[AccountType]bool{Checking: true, Savings: true, CreditCard: true, Loan: true,
	LineOfCredit: true, Investment: true, Cash: true, OtherAccount: true}

var investmentSubtypes = map[InvestmentSubtype]bool{TFSA: true, RRSP: true, FHSA: true, NonRegistered: true,
	Crypto: true, OtherInvestment: true}

// Account is owned by a User (personal: OwnerUserID) or a Household (joint: HouseholdID), never both.
type Account struct {
	ID                string
	OwnerUserID       string
	HouseholdID       string
	Name              string
	Type              AccountType
	InvestmentSubtype InvestmentSubtype // only for Investment
	OpeningBalance    money.Amount      // in the Account's currency, which never changes
	// Balance is the opening balance plus the Transactions the reader sees, up to today; only AccountsWithBalance
	// and AccountWithBalance fill it (elsewhere it equals the opening balance).
	Balance   money.Amount
	Hidden    bool
	Archived  bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Currency is the Account's currency code.
func (a Account) Currency() string { return a.OpeningBalance.Currency().Code() }

// AccountInput creates or updates an Account. HouseholdID ("" = personal) and Currency are only read on
// create; on update the OpeningBalance must stay in the Account's currency.
type AccountInput struct {
	HouseholdID       string
	Name              string
	Type              AccountType
	InvestmentSubtype InvestmentSubtype
	Currency          string
	OpeningBalance    money.Amount
	Hidden            bool
	Archived          bool
}

func accountOf(r store.AccountRow) Account {
	ob, _ := money.New(r.OpeningBalanceMinor, r.Currency) // stored currencies were validated on write
	return Account{ID: r.ID, OwnerUserID: r.OwnerUserID, HouseholdID: r.HouseholdID, Name: r.Name,
		Type: AccountType(r.Type), InvestmentSubtype: InvestmentSubtype(r.InvestmentSubtype), OpeningBalance: ob, Balance: ob,
		Hidden: r.Hidden, Archived: r.Archived, CreatedAt: time.Unix(r.CreatedAt, 0).UTC(), UpdatedAt: time.Unix(r.UpdatedAt, 0).UTC()}
}

func (in AccountInput) validate(currency string) error {
	switch {
	case utf8.RuneCountInString(strings.TrimSpace(in.Name)) < 1 || utf8.RuneCountInString(in.Name) > 100:
		return invalid("name")
	case !accountTypes[in.Type]:
		return invalid("type")
	case in.Type == Investment && in.InvestmentSubtype != "" && !investmentSubtypes[in.InvestmentSubtype]:
		return invalid("investmentSubtype")
	case in.Type != Investment && in.InvestmentSubtype != "":
		return invalid("investmentSubtype is only for investment accounts")
	case in.OpeningBalance.Currency().Code() != currency:
		return ErrCurrencyMismatch
	}
	return nil
}

// CreateAccount creates a personal Account of actor, or a joint one (HouseholdID set; Household admins).
func (s *Service) CreateAccount(ctx context.Context, actor string, in AccountInput) (Account, error) {
	if _, err := money.ParseCurrency(in.Currency); err != nil {
		return Account{}, invalid("currency")
	}
	if err := in.validate(in.Currency); err != nil {
		return Account{}, err
	}
	now := s.now().Unix()
	row := store.AccountRow{ID: newID(), Name: strings.TrimSpace(in.Name), Type: string(in.Type),
		InvestmentSubtype: string(in.InvestmentSubtype), Currency: in.Currency, OpeningBalanceMinor: in.OpeningBalance.Minor(),
		Hidden: in.Hidden, Archived: in.Archived, CreatedAt: now, UpdatedAt: now}
	if in.HouseholdID == "" {
		row.OwnerUserID = actor
	} else {
		row.HouseholdID = in.HouseholdID
	}
	err := s.write(ctx, actor, func(sc scope) error {
		if row.HouseholdID != "" {
			if err := sc.admin(row.HouseholdID); err != nil {
				return err
			}
		}
		if err := sc.l.InsertAccount(ctx, row); err != nil {
			return err
		}
		return s.audit(ctx, sc, "account", row.ID, "create", nil, accountSnap(row))
	})
	return accountOf(row), err
}

// Accounts lists actor's personal Accounts and the joint Accounts of their Households, by name.
func (s *Service) Accounts(ctx context.Context, actor string) ([]Account, error) {
	var out []Account
	err := s.read(ctx, actor, func(sc scope) error {
		rows, err := sc.l.Accounts(ctx, actor, sc.householdIDs())
		for _, r := range rows {
			out = append(out, accountOf(r))
		}
		return err
	})
	return out, err
}

// AccountsWithBalance is Accounts with each Balance: the opening balance plus the Transactions actor sees, up to
// today (an investment Account's value is the portfolio's business).
func (s *Service) AccountsWithBalance(ctx context.Context, actor string) ([]Account, error) {
	var out []Account
	err := s.read(ctx, actor, func(sc scope) error {
		rows, err := sc.l.Accounts(ctx, actor, sc.householdIDs())
		if err != nil {
			return err
		}
		out, err = s.withBalances(ctx, sc, actor, rows)
		return err
	})
	return out, err
}

// Account is one Account actor can see.
func (s *Service) Account(ctx context.Context, actor, id string) (Account, error) {
	var r store.AccountRow
	err := s.read(ctx, actor, func(sc scope) error {
		var err error
		r, err = sc.account(ctx, id, false)
		return err
	})
	return accountOf(r), err
}

// AccountWithBalance is Account with its Balance (see AccountsWithBalance).
func (s *Service) AccountWithBalance(ctx context.Context, actor, id string) (Account, error) {
	var out Account
	err := s.read(ctx, actor, func(sc scope) error {
		r, err := sc.account(ctx, id, false)
		if err != nil {
			return err
		}
		as, err := s.withBalances(ctx, sc, actor, []store.AccountRow{r})
		if err == nil {
			out = as[0]
		}
		return err
	})
	return out, err
}

func (s *Service) withBalances(ctx context.Context, sc scope, actor string, rows []store.AccountRow) ([]Account, error) {
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	bs, err := sc.l.AccountBalancesFor(ctx, actor, sc.householdIDs(), ids, s.now().UTC().Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	bal := make(map[string]int64, len(bs))
	for _, b := range bs {
		bal[b.AccountID] = b.Minor
	}
	out := make([]Account, len(rows))
	for i, r := range rows {
		out[i] = accountOf(r)
		if m, err := money.New(bal[r.ID], r.Currency); err == nil {
			out[i].Balance = m
		}
	}
	return out, nil
}

// manageAccount reads an Account actor may change: their own, or a joint one of a Household they administer.
func manageAccount(ctx context.Context, sc scope, id string) (store.AccountRow, error) {
	a, err := sc.account(ctx, id, false)
	if err == nil && a.HouseholdID != "" {
		err = sc.admin(a.HouseholdID)
	}
	return a, err
}

// UpdateAccount changes an Account (its User, or a Household admin). Owner and currency never change.
func (s *Service) UpdateAccount(ctx context.Context, actor, id string, in AccountInput) (Account, error) {
	var row store.AccountRow
	err := s.write(ctx, actor, func(sc scope) error {
		before, err := manageAccount(ctx, sc, id)
		if err != nil {
			return err
		}
		if err := in.validate(before.Currency); err != nil {
			return err
		}
		row = before
		row.Name, row.Type, row.InvestmentSubtype = strings.TrimSpace(in.Name), string(in.Type), string(in.InvestmentSubtype)
		row.OpeningBalanceMinor, row.Hidden, row.Archived, row.UpdatedAt = in.OpeningBalance.Minor(), in.Hidden, in.Archived, s.now().Unix()
		if err := sc.l.UpdateAccount(ctx, row); err != nil {
			return err
		}
		return s.audit(ctx, sc, "account", id, "update", accountSnap(before), accountSnap(row))
	})
	return accountOf(row), err
}

// DeleteAccount deletes (softly: its History stays) an Account with no Transaction ever recorded on it
// (ErrConflict otherwise: archive it).
func (s *Service) DeleteAccount(ctx context.Context, actor, id string) error {
	return s.write(ctx, actor, func(sc scope) error {
		before, err := manageAccount(ctx, sc, id)
		if err != nil {
			return err
		}
		if used, err := sc.l.AccountHasTransactions(ctx, id); err != nil || used {
			if err == nil {
				err = conflict("the account has transactions: archive it instead")
			}
			return err
		}
		now := s.now().Unix()
		if err := sc.l.SoftDeleteAccount(ctx, id, now); err != nil {
			return err
		}
		after := before
		after.DeletedAt, after.UpdatedAt = now, now
		return s.audit(ctx, sc, "account", id, "delete", accountSnap(before), accountSnap(after))
	})
}
