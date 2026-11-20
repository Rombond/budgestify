package api

import (
	"context"
	"net/http"
	"strconv"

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
	return ApplyCategorisationRules200JSONResponse{RunId: ptr(res.RunID), Categorised: res.Categorised, Settled: res.Settled}, nil
}

// UnlinkTransfer turns a Transfer's legs back into ordinary lines.
func (s Server) UnlinkTransfer(ctx context.Context, req UnlinkTransferRequestObject) (UnlinkTransferResponseObject, error) {
	if err := s.ledger.UnlinkTransfer(ctx, actor(ctx), req.TransactionId); err != nil {
		code, body, err := ledgerError(err)
		return UnlinkTransferdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return UnlinkTransfer204Response{}, nil
}

func categorySuggestionJSON(s *ledger.CategorySuggestion) *CategorySuggestion {
	if s == nil {
		return nil
	}
	return &CategorySuggestion{CategoryId: s.CategoryID, Source: CategorySuggestionSource(s.Source), Confidence: s.Confidence,
		Reason: CategorySuggestionReason(s.Reason)}
}

func categorySuggestionsJSON(in []ledger.CategorySuggestion) []CategorySuggestion {
	out := make([]CategorySuggestion, 0, len(in))
	for i := range in {
		out = append(out, *categorySuggestionJSON(&in[i]))
	}
	return out
}

// ListCategorySuggestions groups the uncategorised lines by Merchant with a suggestion each.
func (s Server) ListCategorySuggestions(ctx context.Context, req ListCategorySuggestionsRequestObject) (ListCategorySuggestionsResponseObject, error) {
	var res ledger.Suggestions
	var err error
	if flag(req.Params.CountOnly) {
		res, err = s.ledger.UncategorisedCount(ctx, actor(ctx), str(req.Params.HouseholdId))
	} else {
		res, err = s.ledger.Suggestions(ctx, actor(ctx), str(req.Params.HouseholdId))
	}
	if err != nil {
		code, body, err := ledgerError(err)
		return ListCategorySuggestionsdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := CategorySuggestions{Uncategorised: res.Uncategorised, Groups: make([]CategorySuggestionGroup, 0, len(res.Groups))}
	for _, g := range res.Groups {
		samples := make([]Transaction, 0, len(g.Samples))
		for _, t := range g.Samples {
			samples = append(samples, transactionJSON(t))
		}
		out.Groups = append(out.Groups, CategorySuggestionGroup{HouseholdId: ptr(g.HouseholdID), MerchantKey: g.MerchantKey,
			Merchant: g.Merchant, Sign: CategorySuggestionGroupSign(g.Sign), Count: g.Count, Totals: g.Totals, From: string(g.From),
			To: string(g.To), Samples: samples, Suggestion: categorySuggestionJSON(g.Suggestion),
			Alternatives: categorySuggestionsJSON(g.Alternatives), PossibleTransfer: g.PossibleTransfer})
	}
	return ListCategorySuggestions200JSONResponse(out), nil
}

// SuggestCategory ranks the categories for a line being typed.
func (s Server) SuggestCategory(ctx context.Context, req SuggestCategoryRequestObject) (SuggestCategoryResponseObject, error) {
	p := req.Params
	in := ledger.SuggestInput{Description: p.Description, AccountID: p.AccountId, HouseholdID: str(p.HouseholdId)}
	if p.Amount != nil {
		n, err := strconv.ParseInt(*p.Amount, 10, 64)
		if err != nil {
			return SuggestCategorydefaultJSONResponse{StatusCode: http.StatusBadRequest, Body: Error{Code: "invalid", Message: "amount"}}, nil
		}
		in.Minor = n
	}
	res, err := s.ledger.Suggest(ctx, actor(ctx), in)
	if err != nil {
		code, body, err := ledgerError(err)
		return SuggestCategorydefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return SuggestCategory200JSONResponse{MerchantKey: ptr(res.MerchantKey), Merchant: ptr(res.Merchant),
		Suggestion: categorySuggestionJSON(res.Suggestion), Alternatives: categorySuggestionsJSON(res.Alternatives),
		PossibleTransfer: res.PossibleTransfer}, nil
}

func runJSON(r ledger.Run) CategorisationRun {
	out := CategorisationRun{Id: r.ID, Mode: CategorisationRunMode(r.Mode), HouseholdId: ptr(r.HouseholdID), CreatedAt: r.CreatedAt,
		Categorised: r.Categorised, Settled: r.Settled, Skipped: r.Skipped}
	if r.UndoneAt != nil {
		out.UndoneAt = r.UndoneAt
	}
	return out
}

// CreateCategorisationRun categorises lines in bulk as one run that can be undone.
func (s Server) CreateCategorisationRun(ctx context.Context, req CreateCategorisationRunRequestObject) (CreateCategorisationRunResponseObject, error) {
	b := req.Body
	in := ledger.RunInput{HouseholdID: str(b.HouseholdId), Mode: ledger.RunMode(b.Mode), CategoryID: str(b.CategoryId),
		ReplaceAutomatic: flag(b.ReplaceAutomatic), ReplaceUser: flag(b.ReplaceUser)}
	if b.MinConfidence != nil {
		in.MinConfidence = *b.MinConfidence
	}
	if b.TransactionIds != nil {
		in.TransactionIDs = *b.TransactionIds
	}
	if b.Groups != nil {
		for _, g := range *b.Groups {
			in.Groups = append(in.Groups, ledger.RunGroupInput{MerchantKey: g.MerchantKey, Sign: string(g.Sign), CategoryID: g.CategoryId})
		}
	}
	res, err := s.ledger.Run(ctx, actor(ctx), in)
	if err != nil {
		code, body, err := ledgerError(err)
		return CreateCategorisationRundefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return CreateCategorisationRun200JSONResponse{RunId: ptr(res.RunID), Categorised: res.Categorised, Settled: res.Settled, Skipped: res.Skipped, Truncated: ptrBool(res.Truncated)}, nil
}

// ListCategorisationRuns lists the User's recent runs.
func (s Server) ListCategorisationRuns(ctx context.Context, _ ListCategorisationRunsRequestObject) (ListCategorisationRunsResponseObject, error) {
	runs, err := s.ledger.ListRuns(ctx, actor(ctx))
	if err != nil {
		code, body, err := ledgerError(err)
		return ListCategorisationRunsdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := make(ListCategorisationRuns200JSONResponse, 0, len(runs))
	for _, r := range runs {
		out = append(out, runJSON(r))
	}
	return out, nil
}

// UndoCategorisationRun puts back the lines of a run.
func (s Server) UndoCategorisationRun(ctx context.Context, req UndoCategorisationRunRequestObject) (UndoCategorisationRunResponseObject, error) {
	res, err := s.ledger.UndoRun(ctx, actor(ctx), req.RunId)
	if err != nil {
		code, body, err := ledgerError(err)
		return UndoCategorisationRundefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return UndoCategorisationRun200JSONResponse{Reverted: res.Reverted, KeptChanged: res.KeptChanged}, nil
}

func ptrBool(b bool) *bool { return &b }
