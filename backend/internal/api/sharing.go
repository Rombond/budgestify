package api

import (
	"context"

	"github.com/Rombond/budgestify/backend/internal/ledger"
)

// Sharing (ADR 0013): Split rules, Guests, balances and Settlements. Every rule lives in internal/ledger.

func splitRuleJSON(r ledger.SplitRule) SplitRule {
	out := SplitRule{Kind: SplitKind(r.Kind)}
	if r.MemberIDs != nil {
		ps := append([]string{}, r.MemberIDs...)
		out.MemberIds = &ps
	}
	if r.Shares != nil {
		shares := make([]SplitShare, 0, len(r.Shares))
		for _, s := range r.Shares {
			sh := SplitShare{MemberId: s.MemberID, Amount: s.Amount}
			if s.BasisPoints != nil {
				bp := int(*s.BasisPoints)
				sh.BasisPoints = &bp
			}
			shares = append(shares, sh)
		}
		out.Shares = &shares
	}
	return out
}

func splitRuleInput(b *SplitRule) ledger.SplitRule {
	out := ledger.SplitRule{Kind: ledger.SplitKind(b.Kind)}
	if b.MemberIds != nil {
		out.MemberIDs = append([]string{}, *b.MemberIds...)
	}
	if b.Shares != nil {
		out.Shares = []ledger.SplitShare{}
		for _, s := range *b.Shares {
			sh := ledger.SplitShare{MemberID: s.MemberId, Amount: s.Amount}
			if s.BasisPoints != nil {
				bp := int64(*s.BasisPoints)
				sh.BasisPoints = &bp
			}
			out.Shares = append(out.Shares, sh)
		}
	}
	return out
}

func ruleJSONPtr(r *ledger.SplitRule) *SplitRule {
	if r == nil {
		return nil
	}
	out := splitRuleJSON(*r)
	return &out
}

// GetHouseholdSplitRule is the Household's default Split rule.
func (s Server) GetHouseholdSplitRule(ctx context.Context, req GetHouseholdSplitRuleRequestObject) (GetHouseholdSplitRuleResponseObject, error) {
	r, err := s.ledger.HouseholdSplitRule(ctx, actor(ctx), req.HouseholdId, ledger.Date(dateStr(req.Params.Date)))
	if err != nil {
		code, body, err := ledgerError(err)
		return GetHouseholdSplitRuledefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return GetHouseholdSplitRule200JSONResponse(splitRuleJSON(r)), nil
}

// SetHouseholdSplitRule sets the default Split rule (admins).
func (s Server) SetHouseholdSplitRule(ctx context.Context, req SetHouseholdSplitRuleRequestObject) (SetHouseholdSplitRuleResponseObject, error) {
	r, err := s.ledger.SetHouseholdSplitRule(ctx, actor(ctx), req.HouseholdId, splitRuleInput(req.Body), ledger.Date(dateStr(req.Params.EffectiveFrom)))
	if err != nil {
		code, body, err := ledgerError(err)
		return SetHouseholdSplitRuledefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return SetHouseholdSplitRule200JSONResponse(splitRuleJSON(r)), nil
}

// GetChargeSplitRule is the override of a Shared Recurring charge.
func (s Server) GetChargeSplitRule(ctx context.Context, req GetChargeSplitRuleRequestObject) (GetChargeSplitRuleResponseObject, error) {
	r, err := s.ledger.ChargeSplitRule(ctx, actor(ctx), req.ChargeId)
	if err != nil {
		code, body, err := ledgerError(err)
		return GetChargeSplitRuledefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return GetChargeSplitRule200JSONResponse(SplitOverride{Rule: ruleJSONPtr(r)}), nil
}

// SetChargeSplitRule overrides the Split rule of a Shared Recurring charge.
func (s Server) SetChargeSplitRule(ctx context.Context, req SetChargeSplitRuleRequestObject) (SetChargeSplitRuleResponseObject, error) {
	r, err := s.ledger.SetChargeSplitRule(ctx, actor(ctx), req.ChargeId, splitRuleInput(req.Body))
	if err != nil {
		code, body, err := ledgerError(err)
		return SetChargeSplitRuledefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return SetChargeSplitRule200JSONResponse(SplitOverride{Rule: ruleJSONPtr(&r)}), nil
}

// ClearChargeSplitRule goes back to the Household default.
func (s Server) ClearChargeSplitRule(ctx context.Context, req ClearChargeSplitRuleRequestObject) (ClearChargeSplitRuleResponseObject, error) {
	if err := s.ledger.ClearChargeSplitRule(ctx, actor(ctx), req.ChargeId); err != nil {
		code, body, err := ledgerError(err)
		return ClearChargeSplitRuledefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return ClearChargeSplitRule204Response{}, nil
}

func sharingJSON(sh ledger.Sharing) TransactionSharing {
	return TransactionSharing{SplitRule: ruleJSONPtr(sh.Rule), PaidByMemberId: ptr(sh.PaidBy)}
}

// GetTransactionSharing is the override and payer of a Shared Transaction.
func (s Server) GetTransactionSharing(ctx context.Context, req GetTransactionSharingRequestObject) (GetTransactionSharingResponseObject, error) {
	sh, err := s.ledger.TransactionSharing(ctx, actor(ctx), req.TransactionId)
	if err != nil {
		code, body, err := ledgerError(err)
		return GetTransactionSharingdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return GetTransactionSharing200JSONResponse(sharingJSON(sh)), nil
}

// SetTransactionSharing replaces the override and payer of a Shared Transaction.
func (s Server) SetTransactionSharing(ctx context.Context, req SetTransactionSharingRequestObject) (SetTransactionSharingResponseObject, error) {
	in := ledger.Sharing{PaidBy: str(req.Body.PaidByMemberId)}
	if req.Body.SplitRule != nil {
		r := splitRuleInput(req.Body.SplitRule)
		in.Rule = &r
	}
	sh, err := s.ledger.SetTransactionSharing(ctx, actor(ctx), req.TransactionId, in)
	if err != nil {
		code, body, err := ledgerError(err)
		return SetTransactionSharingdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return SetTransactionSharing200JSONResponse(sharingJSON(sh)), nil
}

// ClearTransactionSharing removes the override and payer.
func (s Server) ClearTransactionSharing(ctx context.Context, req ClearTransactionSharingRequestObject) (ClearTransactionSharingResponseObject, error) {
	if err := s.ledger.ClearTransactionSharing(ctx, actor(ctx), req.TransactionId); err != nil {
		code, body, err := ledgerError(err)
		return ClearTransactionSharingdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return ClearTransactionSharing204Response{}, nil
}

func guestJSON(g ledger.Guest) Guest {
	return Guest{Id: g.ID, HouseholdId: g.HouseholdID, Name: g.Name, CreatedAt: g.CreatedAt}
}

// ListGuests lists a trip Household's Guests.
func (s Server) ListGuests(ctx context.Context, req ListGuestsRequestObject) (ListGuestsResponseObject, error) {
	gs, err := s.ledger.Guests(ctx, actor(ctx), req.HouseholdId)
	if err != nil {
		code, body, err := ledgerError(err)
		return ListGuestsdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := ListGuests200JSONResponse{}
	for _, g := range gs {
		out = append(out, guestJSON(g))
	}
	return out, nil
}

// CreateGuest adds a Guest to a trip Household.
func (s Server) CreateGuest(ctx context.Context, req CreateGuestRequestObject) (CreateGuestResponseObject, error) {
	g, err := s.ledger.CreateGuest(ctx, actor(ctx), req.HouseholdId, req.Body.Name, ledger.Date(str(req.Body.From)))
	if err != nil {
		code, body, err := ledgerError(err)
		return CreateGuestdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return CreateGuest201JSONResponse(guestJSON(g)), nil
}

// RemoveGuest removes a Guest whose balance is zero.
func (s Server) RemoveGuest(ctx context.Context, req RemoveGuestRequestObject) (RemoveGuestResponseObject, error) {
	if err := s.ledger.RemoveGuest(ctx, actor(ctx), req.HouseholdId, req.GuestId); err != nil {
		code, body, err := ledgerError(err)
		return RemoveGuestdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return RemoveGuest204Response{}, nil
}

func issuesJSON(is []ledger.BalanceIssue) []BalanceIssue {
	out := []BalanceIssue{}
	for _, i := range is {
		a := i.Amount
		out = append(out, BalanceIssue{TransactionId: ptr(i.TransactionID), SettlementId: ptr(i.SettlementID), Amount: &a,
			Reason: BalanceIssueReason(i.Reason)})
	}
	return out
}

// GetBalances are the Member balances of a Household and the suggested Settlements.
func (s Server) GetBalances(ctx context.Context, req GetBalancesRequestObject) (GetBalancesResponseObject, error) {
	b, err := s.ledger.Balances(ctx, actor(ctx), req.HouseholdId)
	if err != nil {
		code, body, err := ledgerError(err)
		return GetBalancesdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := Balances{ReferenceCurrency: b.ReferenceCurrency, Complete: b.Complete, Members: []MemberBalance{},
		Suggestions: []SuggestedSettlement{}, Unconverted: issuesJSON(b.Unconverted), Unresolved: issuesJSON(b.Unresolved)}
	for _, m := range b.Members {
		out.Members = append(out.Members, MemberBalance{MemberId: m.ID, Name: m.Name, Guest: m.Guest, Former: m.Former, Overpaid: m.Overpaid, Net: m.Net})
	}
	for _, sg := range b.Suggestions {
		out.Suggestions = append(out.Suggestions, SuggestedSettlement{FromMemberId: sg.From, ToMemberId: sg.To, Amount: sg.Amount})
	}
	return GetBalances200JSONResponse(out), nil
}

func settlementJSON(st ledger.Settlement) Settlement {
	return Settlement{Id: st.ID, HouseholdId: st.HouseholdID, FromMemberId: st.From, ToMemberId: st.To, Amount: st.Amount,
		Date: Date(st.Date), Status: SettlementStatus(st.Status), TransactionId: ptr(st.TransactionID), PaidTransactionId: ptr(st.PaidTransactionID),
		CreatedAt: st.CreatedAt, UpdatedAt: st.UpdatedAt}
}

// ListSettlements lists a Household's Settlements.
func (s Server) ListSettlements(ctx context.Context, req ListSettlementsRequestObject) (ListSettlementsResponseObject, error) {
	sts, err := s.ledger.Settlements(ctx, actor(ctx), req.HouseholdId)
	if err != nil {
		code, body, err := ledgerError(err)
		return ListSettlementsdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := ListSettlements200JSONResponse{}
	for _, st := range sts {
		out = append(out, settlementJSON(st))
	}
	return out, nil
}

// CreateSettlement records a payment that clears a balance.
func (s Server) CreateSettlement(ctx context.Context, req CreateSettlementRequestObject) (CreateSettlementResponseObject, error) {
	st, err := s.ledger.CreateSettlement(ctx, actor(ctx), req.HouseholdId, ledger.SettlementInput{
		From: str(req.Body.FromMemberId), To: req.Body.ToMemberId, Amount: req.Body.Amount, Date: ledger.Date(dateStr(req.Body.Date)), TransactionID: str(req.Body.TransactionId)})
	if err != nil {
		code, body, err := ledgerError(err)
		return CreateSettlementdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return CreateSettlement201JSONResponse(settlementJSON(st)), nil
}

// ConfirmSettlement: the creditor confirms they were paid.
func (s Server) ConfirmSettlement(ctx context.Context, req ConfirmSettlementRequestObject) (ConfirmSettlementResponseObject, error) {
	st, err := s.ledger.ConfirmSettlement(ctx, actor(ctx), req.SettlementId)
	if err != nil {
		code, body, err := ledgerError(err)
		return ConfirmSettlementdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return ConfirmSettlement200JSONResponse(settlementJSON(st)), nil
}

// CancelSettlement: either party cancels a paid Settlement.
func (s Server) CancelSettlement(ctx context.Context, req CancelSettlementRequestObject) (CancelSettlementResponseObject, error) {
	st, err := s.ledger.CancelSettlement(ctx, actor(ctx), req.SettlementId)
	if err != nil {
		code, body, err := ledgerError(err)
		return CancelSettlementdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return CancelSettlement200JSONResponse(settlementJSON(st)), nil
}

// MatchSettlement links a Transaction that proves the payment and confirms the Settlement.
func (s Server) MatchSettlement(ctx context.Context, req MatchSettlementRequestObject) (MatchSettlementResponseObject, error) {
	st, err := s.ledger.MatchSettlement(ctx, actor(ctx), req.SettlementId, req.Body.TransactionId)
	if err != nil {
		code, body, err := ledgerError(err)
		return MatchSettlementdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return MatchSettlement200JSONResponse(settlementJSON(st)), nil
}

// UnlinkSettlementTransaction removes the actor's own Transaction link from a Settlement: the line goes back to
// income and spending, the Settlement keeps its status.
func (s Server) UnlinkSettlementTransaction(ctx context.Context, req UnlinkSettlementTransactionRequestObject) (UnlinkSettlementTransactionResponseObject, error) {
	if _, err := s.ledger.UnlinkSettlement(ctx, actor(ctx), req.SettlementId); err != nil {
		code, body, err := ledgerError(err)
		return UnlinkSettlementTransactiondefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return UnlinkSettlementTransaction204Response{}, nil
}

func dateStr(d *Date) string {
	if d == nil {
		return ""
	}
	return string(*d)
}

// GetSharingHistory is the History of a Household's sharing.
func (s Server) GetSharingHistory(ctx context.Context, req GetSharingHistoryRequestObject) (GetSharingHistoryResponseObject, error) {
	es, err := s.ledger.SharingHistory(ctx, actor(ctx), req.HouseholdId)
	if err != nil {
		code, body, err := ledgerError(err)
		return GetSharingHistorydefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out, err := auditJSON(es)
	if err != nil {
		return nil, err
	}
	return GetSharingHistory200JSONResponse(out), nil
}
