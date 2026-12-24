package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/portfolio"
)

// Ledger handlers: map JSON to ledger inputs and ledger errors to the spec's Error. Every rule lives in
// internal/ledger.

func actor(ctx context.Context) string {
	u, _ := currentUser(ctx) // requireSession guarantees one
	return u.ID
}

// ledgerError maps the ledger's errors to a status and Error; unknown errors are returned as is (500).
func ledgerError(err error) (int, Error, error) {
	switch {
	case errors.Is(err, ledger.ErrNotFound):
		return http.StatusNotFound, Error{Code: "not_found", Message: "not found"}, nil
	case errors.Is(err, ledger.ErrForbidden):
		return http.StatusForbidden, Error{Code: "forbidden", Message: "not allowed"}, nil
	case errors.Is(err, ledger.ErrCurrencyMismatch):
		return http.StatusBadRequest, Error{Code: "currency_mismatch", Message: "the amount's currency is not the account's"}, nil
	case errors.Is(err, ledger.ErrBalanceNotSettled):
		return http.StatusConflict, Error{Code: "balance_not_settled", Message: err.Error()}, nil
	case errors.Is(err, ledger.ErrRuleBeforeDeparture):
		return http.StatusConflict, Error{Code: "rule_before_departure", Message: err.Error()}, nil
	case errors.Is(err, ledger.ErrNamedInRule):
		return http.StatusConflict, Error{Code: "named_in_rule", Message: err.Error()}, nil
	case errors.Is(err, ledger.ErrCapsExist):
		return http.StatusConflict, Error{Code: "caps_exist", Message: "remove the household's caps before changing its reference currency"}, nil
	case errors.Is(err, ledger.ErrAccountMoveBlocked):
		out := Error{Code: "account_move_blocked", Message: err.Error()}
		var blocked *ledger.MoveBlockedError
		if errors.As(err, &blocked) {
			reason := ErrorReason(blocked.Reason)
			out.Reason = &reason
		}
		return http.StatusConflict, out, nil
	case errors.Is(err, portfolio.ErrConnectorPositions):
		return http.StatusConflict, Error{Code: "positions_from_connector", Message: err.Error()}, nil
	case errors.Is(err, ledger.ErrTooManyItems):
		return http.StatusBadRequest, Error{Code: "too_many_items", Message: "too many items: narrow the request"}, nil
	case errors.Is(err, ledger.ErrInvalid):
		return http.StatusBadRequest, Error{Code: "bad_request", Message: err.Error()}, nil
	case errors.Is(err, money.ErrOverflow): // lines recorded before money.MaxEntry, on a screen with no "incomplete" mark
		return http.StatusBadRequest, Error{Code: "bad_request", Message: "the amounts are too large to add up"}, nil
	case errors.Is(err, ledger.ErrKeyReused):
		return http.StatusConflict, Error{Code: "key_reused", Message: err.Error()}, nil
	case errors.Is(err, ledger.ErrAlreadyRecorded):
		return http.StatusConflict, Error{Code: "already_recorded", Message: err.Error()}, nil
	case errors.Is(err, ledger.ErrConflict):
		return http.StatusConflict, Error{Code: "conflict", Message: err.Error()}, nil
	case errors.Is(err, ledger.ErrRateLimited):
		return http.StatusTooManyRequests, Error{Code: "rate_limited", Message: "too many requests, try again later"}, nil
	}
	return 0, Error{}, err
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func ptr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func flag(p *bool) bool { return p != nil && *p }

func householdJSON(h ledger.Household) Household {
	return Household{Id: h.ID, Name: h.Name, ReferenceCurrency: h.ReferenceCurrency, Kind: HouseholdKind(h.Kind), Timezone: h.Timezone, Archived: h.Archived, CreatedAt: h.CreatedAt, UpdatedAt: h.UpdatedAt}
}

func memberJSON(m ledger.Member) Member {
	return Member{UserId: m.UserID, Login: m.Login, DisplayName: m.DisplayName, Role: Role(m.Role), JoinedAt: m.JoinedAt}
}

func accountJSON(a ledger.Account, incomplete bool) Account {
	out := Account{Id: a.ID, OwnerUserId: ptr(a.OwnerUserID), HouseholdId: ptr(a.HouseholdID), Name: a.Name,
		Type: AccountType(a.Type), Currency: a.Currency(), OpeningBalance: a.OpeningBalance, Balance: a.Balance, BalanceIncomplete: incomplete, Hidden: a.Hidden,
		Archived: a.Archived, Color: a.Color, Icon: AccountIcon(a.Icon), CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt}
	if !a.BankUpdatedAt.IsZero() {
		out.BankUpdatedAt = &a.BankUpdatedAt
	}
	if a.InvestmentSubtype != "" {
		st := InvestmentSubtype(a.InvestmentSubtype)
		out.InvestmentSubtype = &st
	}
	if b := a.Bank; b != nil {
		out.BankBalance, out.BankBalanceAsOf, out.Drift, out.DriftPersistent = &b.Balance, &b.AsOf, &b.Drift, &b.Persistent
		out.AlignOpeningBalance, out.HistoryLoading = &b.AlignOpening, &b.HistoryLoading
	}
	return out
}

func accountInput(b *AccountInput) ledger.AccountInput {
	in := ledger.AccountInput{HouseholdID: str(b.HouseholdId), Name: b.Name, Type: ledger.AccountType(b.Type),
		Currency: b.Currency, OpeningBalance: b.OpeningBalance, Hidden: flag(b.Hidden), Archived: flag(b.Archived)}
	if b.InvestmentSubtype != nil {
		in.InvestmentSubtype = ledger.InvestmentSubtype(*b.InvestmentSubtype)
	}
	in.Color = str(b.Color)
	if b.Icon != nil {
		in.Icon = string(*b.Icon)
	}
	return in
}

func categoryJSON(c ledger.Category) Category {
	out := Category{Id: c.ID, HouseholdId: ptr(c.HouseholdID), ParentId: ptr(c.ParentID), Key: ptr(c.SeedKey),
		Name: c.Name, NameCustom: c.NameCustom || c.SeedKey == "", Kind: CategoryKind(c.Kind), Children: make([]Category, 0, len(c.Children))}
	for _, k := range c.Children {
		out.Children = append(out.Children, categoryJSON(k))
	}
	return out
}

func categoryInput(b *CategoryInput) ledger.CategoryInput {
	in := ledger.CategoryInput{HouseholdID: str(b.HouseholdId), ParentID: str(b.ParentId), Name: b.Name}
	if b.Kind != nil {
		in.Kind = ledger.CategoryKind(*b.Kind)
	}
	return in
}

func categorySource(s string) *TransactionCategorySource {
	if s == "" {
		return nil
	}
	v := TransactionCategorySource(s)
	return &v
}

func transactionJSON(t ledger.Transaction) Transaction {
	return Transaction{Id: t.ID, AccountId: t.AccountID, Amount: t.Amount, Date: string(t.Date),
		Description: t.Description, HouseholdId: ptr(t.HouseholdID), Shared: t.OwnerUserID == "",
		OwnerUserId: ptr(t.OwnerUserID), PersonalChargeUserId: ptr(t.PersonalChargeUserID), CategoryId: ptr(t.CategoryID), CategorySource: categorySource(t.CategorySource), MerchantKey: ptr(t.MerchantKey), Merchant: ptr(t.Merchant), BankDescription: ptr(t.BankDescription), Note: t.Note, Tags: t.Tags,
		TransferId: ptr(t.TransferID), Rate: ptr(t.Rate), CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt}
}

func transactionInput(b *TransactionInput) ledger.TransactionInput {
	in := ledger.TransactionInput{AccountID: b.AccountId, Amount: b.Amount, Date: ledger.Date(b.Date),
		Description: str(b.Description), HouseholdID: str(b.HouseholdId), Shared: b.Shared,
		PersonalChargeUserID: b.PersonalChargeUserId,
		CategoryID:           str(b.CategoryId), Note: str(b.Note)}
	if b.Tags != nil {
		in.Tags = *b.Tags
	}
	return in
}

// --- Households and Members

// ListHouseholds lists the current User's Households.
func (s Server) ListHouseholds(ctx context.Context, _ ListHouseholdsRequestObject) (ListHouseholdsResponseObject, error) {
	hs, err := s.ledger.Households(ctx, actor(ctx))
	if err != nil {
		code, body, err := ledgerError(err)
		return ListHouseholdsdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := ListHouseholds200JSONResponse{}
	for _, h := range hs {
		out = append(out, householdJSON(h))
	}
	return out, nil
}

// CreateHousehold creates a Household with the current User as admin.
func (s Server) CreateHousehold(ctx context.Context, req CreateHouseholdRequestObject) (CreateHouseholdResponseObject, error) {
	h, err := s.ledger.CreateHousehold(ctx, actor(ctx), householdInput(req.Body))
	if err != nil {
		code, body, err := ledgerError(err)
		return CreateHouseholddefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return CreateHousehold201JSONResponse(householdJSON(h)), nil
}

// GetHousehold is one Household of the current User.
func (s Server) GetHousehold(ctx context.Context, req GetHouseholdRequestObject) (GetHouseholdResponseObject, error) {
	h, err := s.ledger.Household(ctx, actor(ctx), req.HouseholdId)
	if err != nil {
		code, body, err := ledgerError(err)
		return GetHouseholddefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return GetHousehold200JSONResponse(householdJSON(h)), nil
}

// UpdateHousehold renames a Household or changes its Reference currency.
func (s Server) UpdateHousehold(ctx context.Context, req UpdateHouseholdRequestObject) (UpdateHouseholdResponseObject, error) {
	h, err := s.ledger.UpdateHousehold(ctx, actor(ctx), req.HouseholdId,
		householdInput(req.Body))
	if err != nil {
		code, body, err := ledgerError(err)
		return UpdateHouseholddefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return UpdateHousehold200JSONResponse(householdJSON(h)), nil
}

// DeleteHousehold deletes an unused Household.
func (s Server) DeleteHousehold(ctx context.Context, req DeleteHouseholdRequestObject) (DeleteHouseholdResponseObject, error) {
	if err := s.ledger.DeleteHousehold(ctx, actor(ctx), req.HouseholdId); err != nil {
		code, body, err := ledgerError(err)
		return DeleteHouseholddefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return DeleteHousehold204Response{}, nil
}

// ListMembers lists a Household's Members.
func (s Server) ListMembers(ctx context.Context, req ListMembersRequestObject) (ListMembersResponseObject, error) {
	ms, err := s.ledger.Members(ctx, actor(ctx), req.HouseholdId)
	if err != nil {
		code, body, err := ledgerError(err)
		return ListMembersdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := ListMembers200JSONResponse{}
	for _, m := range ms {
		out = append(out, memberJSON(m))
	}
	return out, nil
}

// InviteMember invites a User by login; the answer never says whether the login exists.
func (s Server) InviteMember(ctx context.Context, req InviteMemberRequestObject) (InviteMemberResponseObject, error) {
	role := ledger.RoleMember
	if req.Body.Role != nil {
		role = ledger.Role(*req.Body.Role)
	}
	var from ledger.Date
	if req.Body.From != nil {
		from = ledger.Date(*req.Body.From)
	}
	if err := s.ledger.InviteMember(ctx, actor(ctx), req.HouseholdId, req.Body.Login, role, from); err != nil {
		code, body, err := ledgerError(err)
		return InviteMemberdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return InviteMember202Response{}, nil
}

// ListHouseholdInvitations lists a Household's live invitations (admins).
func (s Server) ListHouseholdInvitations(ctx context.Context, req ListHouseholdInvitationsRequestObject) (ListHouseholdInvitationsResponseObject, error) {
	invs, err := s.ledger.SentInvitations(ctx, actor(ctx), req.HouseholdId)
	if err != nil {
		code, body, err := ledgerError(err)
		return ListHouseholdInvitationsdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := ListHouseholdInvitations200JSONResponse{}
	for _, i := range invs {
		status := SentHouseholdInvitationStatusPending
		if i.Undelivered {
			status = SentHouseholdInvitationStatusUndelivered
		}
		var from *Date
		if i.From != "" {
			d := Date(i.From)
			from = &d
		}
		out = append(out, SentHouseholdInvitation{Id: i.ID, From: from, InviteeLogin: i.InviteeLogin, Status: status,
			InvitedByName: i.InvitedByName, Role: Role(i.Role), CreatedAt: i.CreatedAt, ExpiresAt: i.ExpiresAt})
	}
	return out, nil
}

// RevokeHouseholdInvitation withdraws a live invitation (admins).
func (s Server) RevokeHouseholdInvitation(ctx context.Context, req RevokeHouseholdInvitationRequestObject) (RevokeHouseholdInvitationResponseObject, error) {
	if err := s.ledger.RevokeHouseholdInvitation(ctx, actor(ctx), req.HouseholdId, req.InvitationId); err != nil {
		code, body, err := ledgerError(err)
		return RevokeHouseholdInvitationdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return RevokeHouseholdInvitation204Response{}, nil
}

// ListMyHouseholdInvitations lists the current User's pending Household invitations.
func (s Server) ListMyHouseholdInvitations(ctx context.Context, _ ListMyHouseholdInvitationsRequestObject) (ListMyHouseholdInvitationsResponseObject, error) {
	invs, err := s.ledger.HouseholdInvitations(ctx, actor(ctx))
	if err != nil {
		code, body, err := ledgerError(err)
		return ListMyHouseholdInvitationsdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := ListMyHouseholdInvitations200JSONResponse{}
	for _, i := range invs {
		out = append(out, HouseholdInvitation{Id: i.ID, HouseholdId: i.HouseholdID, HouseholdName: i.HouseholdName,
			InvitedByName: i.InvitedByName, Role: Role(i.Role), CreatedAt: i.CreatedAt, ExpiresAt: i.ExpiresAt})
	}
	return out, nil
}

// AcceptHouseholdInvitation joins a Household.
func (s Server) AcceptHouseholdInvitation(ctx context.Context, req AcceptHouseholdInvitationRequestObject) (AcceptHouseholdInvitationResponseObject, error) {
	h, err := s.ledger.AcceptHouseholdInvitation(ctx, actor(ctx), req.InvitationId)
	if err != nil {
		code, body, err := ledgerError(err)
		return AcceptHouseholdInvitationdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	if s.conns != nil { // the joint Account of the Household may be one they connected on their own side
		s.conns.RecogniseShared(ctx, actor(ctx))
	}
	return AcceptHouseholdInvitation200JSONResponse(householdJSON(h)), nil
}

// DeclineHouseholdInvitation refuses an invitation.
func (s Server) DeclineHouseholdInvitation(ctx context.Context, req DeclineHouseholdInvitationRequestObject) (DeclineHouseholdInvitationResponseObject, error) {
	if err := s.ledger.DeclineHouseholdInvitation(ctx, actor(ctx), req.InvitationId); err != nil {
		code, body, err := ledgerError(err)
		return DeclineHouseholdInvitationdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return DeclineHouseholdInvitation204Response{}, nil
}

// SetMemberRole changes a Member's role.
func (s Server) SetMemberRole(ctx context.Context, req SetMemberRoleRequestObject) (SetMemberRoleResponseObject, error) {
	m, err := s.ledger.SetMemberRole(ctx, actor(ctx), req.HouseholdId, req.UserId, ledger.Role(req.Body.Role))
	if err != nil {
		code, body, err := ledgerError(err)
		return SetMemberRoledefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return SetMemberRole200JSONResponse(memberJSON(m)), nil
}

// RemoveMember removes a Member, or the current User leaves.
func (s Server) RemoveMember(ctx context.Context, req RemoveMemberRequestObject) (RemoveMemberResponseObject, error) {
	if err := s.ledger.RemoveMember(ctx, actor(ctx), req.HouseholdId, req.UserId); err != nil {
		code, body, err := ledgerError(err)
		return RemoveMemberdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return RemoveMember204Response{}, nil
}

// --- Accounts

// ListAccounts lists the Accounts the current User can see.
func (s Server) ListAccounts(ctx context.Context, _ ListAccountsRequestObject) (ListAccountsResponseObject, error) {
	as, err := s.ledger.AccountsWithBalance(ctx, actor(ctx))
	if err == nil {
		var out []Account
		if out, err = s.accountsJSON(ctx, as); err == nil {
			return ListAccounts200JSONResponse(out), nil
		}
	}
	code, body, err := ledgerError(err)
	return ListAccountsdefaultJSONResponse{StatusCode: code, Body: body}, err
}

// accountsJSON renders Accounts that carry their ledger Balance, swapping in the value of the investment ones
// that have traded (one batch for all of them).
func (s Server) accountsJSON(ctx context.Context, as []ledger.Account) ([]Account, error) {
	var vals map[string]portfolio.AccountValue
	if s.portfolio != nil {
		var err error
		if vals, err = s.portfolio.AccountValues(ctx, as); err != nil {
			return nil, err
		}
	}
	out := make([]Account, 0, len(as))
	for _, a := range as {
		incomplete := a.BalanceIncomplete
		if v, ok := vals[a.ID]; ok {
			a.Balance, incomplete = v.Value, v.Incomplete
		}
		out = append(out, accountJSON(a, incomplete))
	}
	return out, nil
}

// CreateAccount creates a personal or joint Account.
func (s Server) CreateAccount(ctx context.Context, req CreateAccountRequestObject) (CreateAccountResponseObject, error) {
	a, err := s.ledger.CreateAccount(ctx, actor(ctx), accountInput(req.Body))
	if err != nil {
		code, body, err := ledgerError(err)
		return CreateAccountdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return CreateAccount201JSONResponse(accountJSON(a, false)), nil
}

// GetAccount is one visible Account.
func (s Server) GetAccount(ctx context.Context, req GetAccountRequestObject) (GetAccountResponseObject, error) {
	a, err := s.ledger.AccountWithBalance(ctx, actor(ctx), req.AccountId)
	if err == nil {
		var out []Account
		if out, err = s.accountsJSON(ctx, []ledger.Account{a}); err == nil {
			return GetAccount200JSONResponse(out[0]), nil
		}
	}
	code, body, err := ledgerError(err)
	return GetAccountdefaultJSONResponse{StatusCode: code, Body: body}, err
}

// MoveAccount moves an Account into a Household, or back to personal.
func (s Server) MoveAccount(ctx context.Context, req MoveAccountRequestObject) (MoveAccountResponseObject, error) {
	_, err := s.ledger.MoveAccount(ctx, actor(ctx), req.AccountId, str(req.Body.HouseholdId))
	if err == nil {
		var a ledger.Account
		if a, err = s.ledger.AccountWithBalance(ctx, actor(ctx), req.AccountId); err == nil {
			var out []Account
			if out, err = s.accountsJSON(ctx, []ledger.Account{a}); err == nil {
				return MoveAccount200JSONResponse(out[0]), nil
			}
		}
	}
	code, body, err := ledgerError(err)
	return MoveAccountdefaultJSONResponse{StatusCode: code, Body: body}, err
}

// AlignAccountBalance anchors an Account on its bank balance (ADR 0018).
func (s Server) AlignAccountBalance(ctx context.Context, req AlignAccountBalanceRequestObject) (AlignAccountBalanceResponseObject, error) {
	err := s.ledger.AlignBalance(ctx, actor(ctx), req.AccountId)
	if err == nil {
		var a ledger.Account
		if a, err = s.ledger.AccountWithBalance(ctx, actor(ctx), req.AccountId); err == nil {
			var out []Account
			if out, err = s.accountsJSON(ctx, []ledger.Account{a}); err == nil {
				return AlignAccountBalance200JSONResponse(out[0]), nil
			}
		}
	}
	code, body, err := ledgerError(err)
	return AlignAccountBalancedefaultJSONResponse{StatusCode: code, Body: body}, err
}

// UpdateAccount updates an Account.
func (s Server) UpdateAccount(ctx context.Context, req UpdateAccountRequestObject) (UpdateAccountResponseObject, error) {
	_, err := s.ledger.UpdateAccount(ctx, actor(ctx), req.AccountId, accountInput(req.Body))
	if err == nil {
		var a ledger.Account
		if a, err = s.ledger.AccountWithBalance(ctx, actor(ctx), req.AccountId); err == nil {
			var out []Account
			if out, err = s.accountsJSON(ctx, []ledger.Account{a}); err == nil {
				return UpdateAccount200JSONResponse(out[0]), nil
			}
		}
	}
	code, body, err := ledgerError(err)
	return UpdateAccountdefaultJSONResponse{StatusCode: code, Body: body}, err
}

// DeleteAccount deletes an unused Account.
func (s Server) DeleteAccount(ctx context.Context, req DeleteAccountRequestObject) (DeleteAccountResponseObject, error) {
	if err := s.ledger.DeleteAccount(ctx, actor(ctx), req.AccountId); err != nil {
		code, body, err := ledgerError(err)
		return DeleteAccountdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return DeleteAccount204Response{}, nil
}

// --- Categories

// ListCategories is a category tree.
func (s Server) ListCategories(ctx context.Context, req ListCategoriesRequestObject) (ListCategoriesResponseObject, error) {
	cs, err := s.ledger.Categories(ctx, actor(ctx), str(req.Params.HouseholdId))
	if err != nil {
		code, body, err := ledgerError(err)
		return ListCategoriesdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := ListCategories200JSONResponse{}
	for _, c := range cs {
		out = append(out, categoryJSON(c))
	}
	return out, nil
}

// CreateCategory adds a category.
func (s Server) CreateCategory(ctx context.Context, req CreateCategoryRequestObject) (CreateCategoryResponseObject, error) {
	c, err := s.ledger.CreateCategory(ctx, actor(ctx), categoryInput(req.Body))
	if err != nil {
		code, body, err := ledgerError(err)
		return CreateCategorydefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return CreateCategory201JSONResponse(categoryJSON(c)), nil
}

// UpdateCategory renames or moves a category.
func (s Server) UpdateCategory(ctx context.Context, req UpdateCategoryRequestObject) (UpdateCategoryResponseObject, error) {
	c, err := s.ledger.UpdateCategory(ctx, actor(ctx), req.CategoryId, categoryInput(req.Body))
	if err != nil {
		code, body, err := ledgerError(err)
		return UpdateCategorydefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return UpdateCategory200JSONResponse(categoryJSON(c)), nil
}

// DeleteCategory deletes a leaf category.
func (s Server) DeleteCategory(ctx context.Context, req DeleteCategoryRequestObject) (DeleteCategoryResponseObject, error) {
	if err := s.ledger.DeleteCategory(ctx, actor(ctx), req.CategoryId); err != nil {
		code, body, err := ledgerError(err)
		return DeleteCategorydefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return DeleteCategory204Response{}, nil
}

// GetCategoryUsage counts what deleting a category would change.
func (s Server) GetCategoryUsage(ctx context.Context, req GetCategoryUsageRequestObject) (GetCategoryUsageResponseObject, error) {
	u, err := s.ledger.CategoryUsage(ctx, actor(ctx), req.CategoryId)
	if err != nil {
		code, body, err := ledgerError(err)
		return GetCategoryUsagedefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return GetCategoryUsage200JSONResponse{Transactions: u.Transactions, RecurringCharges: u.Charges, Rules: u.Rules, Capped: u.Capped}, nil
}

// --- Transactions and Transfers

// ListTransactions is one page of visible Transactions.
func (s Server) ListTransactions(ctx context.Context, req ListTransactionsRequestObject) (ListTransactionsResponseObject, error) {
	p := req.Params
	f := ledger.Filter{AccountID: str(p.AccountId), HouseholdID: str(p.HouseholdId), CategoryID: str(p.CategoryId),
		MerchantKey: str(p.MerchantKey), Uncategorised: p.Uncategorised != nil && *p.Uncategorised,
		From: ledger.Date(str(p.From)), To: ledger.Date(str(p.To)), Cursor: str(p.Cursor), ExcludeTransfers: flag(p.ExcludeTransfers), Search: str(p.Q), Tag: str(p.Tag)}
	if p.Owner != nil {
		f.Owner = ledger.Owner(*p.Owner)
	}
	if p.Sign != nil {
		f.Sign = ledger.Sign(*p.Sign)
	}
	if p.Limit != nil {
		f.Limit = *p.Limit
	}
	page, err := s.ledger.Transactions(ctx, actor(ctx), f)
	if err != nil {
		code, body, err := ledgerError(err)
		return ListTransactionsdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := ListTransactions200JSONResponse{Transactions: make([]Transaction, 0, len(page.Transactions)), NextCursor: ptr(page.NextCursor)}
	for _, t := range page.Transactions {
		out.Transactions = append(out.Transactions, transactionJSON(t))
	}
	return out, nil
}

// CreateTransaction records a Transaction.
func (s Server) CreateTransaction(ctx context.Context, req CreateTransactionRequestObject) (CreateTransactionResponseObject, error) {
	in := transactionInput(req.Body)
	in.IdempotencyKey = str(req.Params.IdempotencyKey)
	t, err := s.ledger.Record(ctx, actor(ctx), in)
	if err != nil {
		code, body, err := ledgerError(err)
		return CreateTransactiondefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return CreateTransaction201JSONResponse(transactionJSON(t)), nil
}

// ListPending lists purchases not posted yet.
func (s Server) ListPending(ctx context.Context, req ListPendingRequestObject) (ListPendingResponseObject, error) {
	ps, err := s.ledger.Pending(ctx, actor(ctx), str(req.Params.HouseholdId), str(req.Params.AccountId))
	if err != nil {
		code, body, err := ledgerError(err)
		return ListPendingdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := ListPending200JSONResponse{}
	for _, p := range ps {
		out = append(out, PendingLine{Id: p.ID, AccountId: p.AccountID, Description: p.Description, CategoryId: ptr(p.CategoryID), Amount: p.Amount, Date: Date(p.Date)})
	}
	return out, nil
}

// ListTags lists the tags in use.
func (s Server) ListTags(ctx context.Context, req ListTagsRequestObject) (ListTagsResponseObject, error) {
	tags, err := s.ledger.Tags(ctx, actor(ctx), str(req.Params.HouseholdId))
	if err != nil {
		code, body, err := ledgerError(err)
		return ListTagsdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return ListTags200JSONResponse(tags), nil
}

// GetTransaction is one visible Transaction.
func (s Server) GetTransaction(ctx context.Context, req GetTransactionRequestObject) (GetTransactionResponseObject, error) {
	t, err := s.ledger.Transaction(ctx, actor(ctx), req.TransactionId)
	if err != nil {
		code, body, err := ledgerError(err)
		return GetTransactiondefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return GetTransaction200JSONResponse(transactionJSON(t)), nil
}

// UpdateTransaction replaces a Transaction.
func (s Server) UpdateTransaction(ctx context.Context, req UpdateTransactionRequestObject) (UpdateTransactionResponseObject, error) {
	t, err := s.ledger.Update(ctx, actor(ctx), req.TransactionId, transactionInput(req.Body))
	if err != nil {
		code, body, err := ledgerError(err)
		return UpdateTransactiondefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return UpdateTransaction200JSONResponse(transactionJSON(t)), nil
}

// DeleteTransaction soft-deletes a Transaction (both legs of a Transfer).
func (s Server) DeleteTransaction(ctx context.Context, req DeleteTransactionRequestObject) (DeleteTransactionResponseObject, error) {
	if err := s.ledger.Delete(ctx, actor(ctx), req.TransactionId); err != nil {
		code, body, err := ledgerError(err)
		return DeleteTransactiondefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return DeleteTransaction204Response{}, nil
}

// GetTransactionHistory is a Transaction's audit trail.
func (s Server) GetTransactionHistory(ctx context.Context, req GetTransactionHistoryRequestObject) (GetTransactionHistoryResponseObject, error) {
	es, err := s.ledger.TransactionHistory(ctx, actor(ctx), req.TransactionId)
	if err != nil {
		code, body, err := ledgerError(err)
		return GetTransactionHistorydefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out, err := auditJSON(es)
	return GetTransactionHistory200JSONResponse(out), err
}

// GetAccountProjection is an Account's expected balance.
func (s Server) GetAccountProjection(ctx context.Context, req GetAccountProjectionRequestObject) (GetAccountProjectionResponseObject, error) {
	days := 0
	if req.Params.Days != nil {
		days = *req.Params.Days
	}
	p, err := s.ledger.ProjectAccount(ctx, actor(ctx), req.AccountId, days)
	if err != nil {
		code, body, err := ledgerError(err)
		return GetAccountProjectiondefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	point := func(x ledger.ProjectionPoint) ProjectionPoint {
		return ProjectionPoint{Date: Date(x.Date), Balance: x.Balance}
	}
	out := GetAccountProjection200JSONResponse{Lowest: point(p.Lowest), NotIncluded: p.NotIncluded, Overdue: p.Overdue, Points: []ProjectionPoint{}, Items: []DueItem{}}
	for _, x := range p.Points {
		out.Points = append(out.Points, point(x))
	}
	for _, it := range p.Items {
		out.Items = append(out.Items, dueJSON(it))
	}
	return out, nil
}

// GetAccountHistory is an Account's audit trail.
func (s Server) GetAccountHistory(ctx context.Context, req GetAccountHistoryRequestObject) (GetAccountHistoryResponseObject, error) {
	es, err := s.ledger.AccountHistory(ctx, actor(ctx), req.AccountId)
	if err != nil {
		code, body, err := ledgerError(err)
		return GetAccountHistorydefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out, err := auditJSON(es)
	return GetAccountHistory200JSONResponse(out), err
}

func auditJSON(es []ledger.AuditEntry) ([]AuditEntry, error) {
	out := []AuditEntry{}
	for _, e := range es {
		a := AuditEntry{Id: e.ID, EntityType: AuditEntryEntityType(e.EntityType), EntityId: e.EntityID,
			Action: AuditEntryAction(e.Action), ActorId: ptr(e.ActorID), At: e.At}
		var err error
		if a.Before, err = snapshot(e.Before); err == nil {
			a.After, err = snapshot(e.After)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

func snapshot(raw json.RawMessage) (*map[string]any, error) {
	if raw == nil {
		return nil, nil
	}
	var m map[string]any
	return &m, json.Unmarshal(raw, &m)
}

// CreateTransfer records both legs of a Transfer.
func (s Server) CreateTransfer(ctx context.Context, req CreateTransferRequestObject) (CreateTransferResponseObject, error) {
	b := req.Body
	tr, err := s.ledger.Transfer(ctx, actor(ctx), ledger.TransferInput{FromAccountID: b.FromAccountId,
		ToAccountID: b.ToAccountId, Amount: b.Amount, Rate: str(b.Rate), Date: ledger.Date(b.Date),
		Description: str(b.Description), Note: str(b.Note), IdempotencyKey: str(req.Params.IdempotencyKey)})
	if err != nil {
		code, body, err := ledgerError(err)
		return CreateTransferdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return CreateTransfer201JSONResponse{Id: tr.ID, Out: transactionJSON(tr.Out), In: transactionJSON(tr.In)}, nil
}

func householdInput(b *HouseholdInput) ledger.HouseholdInput {
	in := ledger.HouseholdInput{Name: b.Name, ReferenceCurrency: b.ReferenceCurrency, Timezone: str(b.Timezone), Archived: b.Archived}
	if b.Kind != nil {
		in.Kind = ledger.HouseholdKind(*b.Kind)
	}
	return in
}
