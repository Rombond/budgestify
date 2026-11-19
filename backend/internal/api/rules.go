package api

import (
	"context"

	"github.com/Rombond/budgestify/backend/internal/ledger"
)

// Categorisation rules and Transfer unlinking: map JSON to ledger inputs; every rule lives in internal/ledger.

func ruleJSON(r ledger.Rule) CategorisationRule {
	return CategorisationRule{Id: r.ID, HouseholdId: ptr(r.HouseholdID), OwnerUserId: ptr(r.OwnerUserID), Name: r.Name,
		Position: r.Position, Contains: ptr(r.Contains), StartsWith: ptr(r.StartsWith), AccountId: ptr(r.AccountID),
		Sign: RuleSign(r.Sign), AmountMin: r.AmountMin, AmountMax: r.AmountMax, CategoryId: r.CategoryID,
		ChargeId: ptr(r.ChargeID), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

func ruleInput(b *CategorisationRuleInput) ledger.RuleInput {
	in := ledger.RuleInput{HouseholdID: str(b.HouseholdId), Name: b.Name, Contains: str(b.Contains), StartsWith: str(b.StartsWith),
		AccountID: str(b.AccountId), AmountMin: b.AmountMin, AmountMax: b.AmountMax, CategoryID: b.CategoryId, ChargeID: str(b.ChargeId)}
	if b.Sign != nil {
		in.Sign = ledger.Sign(*b.Sign)
	}
	return in
}

func rulesJSON(rs []ledger.Rule) []CategorisationRule {
	out := []CategorisationRule{}
	for _, r := range rs {
		out = append(out, ruleJSON(r))
	}
	return out
}

// ListCategorisationRules lists the visible rules in priority order.
func (s Server) ListCategorisationRules(ctx context.Context, req ListCategorisationRulesRequestObject) (ListCategorisationRulesResponseObject, error) {
	rs, err := s.ledger.Rules(ctx, actor(ctx), str(req.Params.HouseholdId))
	if err != nil {
		code, body, err := ledgerError(err)
		return ListCategorisationRulesdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return ListCategorisationRules200JSONResponse(rulesJSON(rs)), nil
}

// CreateCategorisationRule adds a rule.
func (s Server) CreateCategorisationRule(ctx context.Context, req CreateCategorisationRuleRequestObject) (CreateCategorisationRuleResponseObject, error) {
	r, err := s.ledger.CreateRule(ctx, actor(ctx), ruleInput(req.Body))
	if err != nil {
		code, body, err := ledgerError(err)
		return CreateCategorisationRuledefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return CreateCategorisationRule201JSONResponse(ruleJSON(r)), nil
}

// UpdateCategorisationRule replaces a rule.
func (s Server) UpdateCategorisationRule(ctx context.Context, req UpdateCategorisationRuleRequestObject) (UpdateCategorisationRuleResponseObject, error) {
	r, err := s.ledger.UpdateRule(ctx, actor(ctx), req.RuleId, ruleInput(req.Body))
	if err != nil {
		code, body, err := ledgerError(err)
		return UpdateCategorisationRuledefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return UpdateCategorisationRule200JSONResponse(ruleJSON(r)), nil
}

// DeleteCategorisationRule removes a rule.
func (s Server) DeleteCategorisationRule(ctx context.Context, req DeleteCategorisationRuleRequestObject) (DeleteCategorisationRuleResponseObject, error) {
	if err := s.ledger.DeleteRule(ctx, actor(ctx), req.RuleId); err != nil {
		code, body, err := ledgerError(err)
		return DeleteCategorisationRuledefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return DeleteCategorisationRule204Response{}, nil
}

// ReorderCategorisationRules sets the priority of one owner's rules.
func (s Server) ReorderCategorisationRules(ctx context.Context, req ReorderCategorisationRulesRequestObject) (ReorderCategorisationRulesResponseObject, error) {
	rs, err := s.ledger.ReorderRules(ctx, actor(ctx), str(req.Body.HouseholdId), req.Body.RuleIds)
	if err != nil {
		code, body, err := ledgerError(err)
		return ReorderCategorisationRulesdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return ReorderCategorisationRules200JSONResponse(rulesJSON(rs)), nil
}

// ApplyCategorisationRules runs the rules on the uncategorised lines the User can see.
func (s Server) ApplyCategorisationRules(ctx context.Context, _ ApplyCategorisationRulesRequestObject) (ApplyCategorisationRulesResponseObject, error) {
	res, err := s.ledger.ApplyRules(ctx, actor(ctx))
	if err != nil {
		code, body, err := ledgerError(err)
		return ApplyCategorisationRulesdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return ApplyCategorisationRules200JSONResponse{Categorised: res.Categorised, Settled: res.Settled}, nil
}

// UnlinkTransfer turns a Transfer's legs back into ordinary lines.
func (s Server) UnlinkTransfer(ctx context.Context, req UnlinkTransferRequestObject) (UnlinkTransferResponseObject, error) {
	if err := s.ledger.UnlinkTransfer(ctx, actor(ctx), req.TransactionId); err != nil {
		code, body, err := ledgerError(err)
		return UnlinkTransferdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return UnlinkTransfer204Response{}, nil
}
