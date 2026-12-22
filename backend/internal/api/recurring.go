package api

import (
	"context"

	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/schedule"
)

// Recurring charges and Due items: map JSON to ledger inputs; every rule lives in internal/ledger.

func scheduleJSON(r schedule.Rule) Schedule {
	mode := ScheduleDayMode(ledger.DayModeName(r.DayMode))
	out := Schedule{Every: r.Every, Unit: ScheduleUnit(ledger.UnitName(r.Unit)), DayMode: &mode, Start: r.Anchor.String()}
	if r.End != nil {
		end := r.End.String()
		out.End = &end
	}
	if r.Count > 0 {
		out.Count = &r.Count
	}
	return out
}

// scheduleRule maps the spec's Schedule; dates and enums were validated against the spec already, and Validate
// in the ledger checks the rest.
func scheduleRule(s Schedule) schedule.Rule {
	start, _ := schedule.ParseDate(s.Start)
	r := schedule.Rule{Every: s.Every, Unit: ledger.UnitByName(string(s.Unit)), Anchor: start}
	if s.DayMode != nil {
		r.DayMode = ledger.DayModeByName(string(*s.DayMode))
	}
	if s.End != nil {
		end, _ := schedule.ParseDate(*s.End)
		r.End = &end
	}
	if s.Count != nil {
		r.Count = *s.Count
	}
	return r
}

func chargeJSON(c ledger.RecurringCharge) RecurringCharge {
	out := RecurringCharge{Id: c.ID, HouseholdId: ptr(c.HouseholdID), Shared: c.OwnerUserID == "",
		OwnerUserId: ptr(c.OwnerUserID), Name: c.Name, Amount: c.Amount, CurrentAmount: c.CurrentAmount, AccountId: ptr(c.AccountID),
		CategoryId: ptr(c.CategoryID), Schedule: scheduleJSON(c.Rule), GraceDays: c.GraceDays, Archived: c.Archived,
		CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt}
	if c.SetAside {
		out.SetAside = &c.SetAside
		if a, err := c.MonthlySetAside(); err == nil {
			out.MonthlySetAside = a
		}
	}
	if c.AmountVaries {
		out.AmountVaries = &c.AmountVaries
	}
	if ch := c.PriceChange; ch != nil {
		out.PriceChange = &PriceChange{Amount: ch.Amount, Since: Date(ch.Since), Yearly: ch.Yearly}
	}
	if len(c.Amounts) > 0 {
		hist := make([]ChargeAmount, len(c.Amounts))
		for i, a := range c.Amounts {
			hist[i] = ChargeAmount{From: ptr(string(a.From)), Amount: a.Amount}
		}
		out.Amounts = &hist
	}
	if c.ProvisionFrom != nil {
		pf := c.ProvisionFrom.String()
		out.ProvisionFrom = &pf
	}
	return out
}

func chargeInput(b *RecurringChargeInput) ledger.RecurringChargeInput {
	in := ledger.RecurringChargeInput{HouseholdID: str(b.HouseholdId), Shared: b.Shared, Name: b.Name, Amount: b.Amount, AmountFrom: ledger.Date(str(b.AmountFrom)), AmountVaries: b.AmountVaries, SetAside: b.SetAside,
		AccountID: str(b.AccountId), CategoryID: str(b.CategoryId), Rule: scheduleRule(b.Schedule), GraceDays: b.GraceDays,
		Archived: b.Archived}
	if b.ProvisionFrom != nil {
		pf, _ := schedule.ParseDate(*b.ProvisionFrom) // matched the spec's ScheduleDate pattern
		in.ProvisionFrom = &pf
	}
	return in
}

func dueJSON(d ledger.DueItem) DueItem {
	return DueItem{ChargeId: d.ChargeID, ChargeName: d.ChargeName, Amount: d.Amount, Date: string(d.Date),
		GraceEnd: string(d.GraceEnd), State: DueItemState(d.State), TransactionId: ptr(d.TransactionID)}
}

// ListRecurringCharges lists the visible Recurring charges.
func (s Server) ListRecurringCharges(ctx context.Context, req ListRecurringChargesRequestObject) (ListRecurringChargesResponseObject, error) {
	cs, err := s.ledger.RecurringCharges(ctx, actor(ctx), str(req.Params.HouseholdId), flag(req.Params.IncludeArchived))
	if err != nil {
		code, body, err := ledgerError(err)
		return ListRecurringChargesdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := ListRecurringCharges200JSONResponse{}
	for _, c := range cs {
		out = append(out, chargeJSON(c))
	}
	return out, nil
}

// CreateRecurringCharge creates a Recurring charge.
func (s Server) CreateRecurringCharge(ctx context.Context, req CreateRecurringChargeRequestObject) (CreateRecurringChargeResponseObject, error) {
	c, err := s.ledger.CreateRecurringCharge(ctx, actor(ctx), chargeInput(req.Body))
	if err != nil {
		code, body, err := ledgerError(err)
		return CreateRecurringChargedefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return CreateRecurringCharge201JSONResponse(chargeJSON(c)), nil
}

// GetRecurringCharge is one visible Recurring charge.
func (s Server) GetRecurringCharge(ctx context.Context, req GetRecurringChargeRequestObject) (GetRecurringChargeResponseObject, error) {
	c, err := s.ledger.RecurringCharge(ctx, actor(ctx), req.ChargeId)
	if err != nil {
		code, body, err := ledgerError(err)
		return GetRecurringChargedefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return GetRecurringCharge200JSONResponse(chargeJSON(c)), nil
}

// UpdateRecurringCharge replaces a Recurring charge.
func (s Server) UpdateRecurringCharge(ctx context.Context, req UpdateRecurringChargeRequestObject) (UpdateRecurringChargeResponseObject, error) {
	c, err := s.ledger.UpdateRecurringCharge(ctx, actor(ctx), req.ChargeId, chargeInput(req.Body))
	if err != nil {
		code, body, err := ledgerError(err)
		return UpdateRecurringChargedefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return UpdateRecurringCharge200JSONResponse(chargeJSON(c)), nil
}

// IgnorePriceChange stops flagging a charge's new price.
func (s Server) IgnorePriceChange(ctx context.Context, req IgnorePriceChangeRequestObject) (IgnorePriceChangeResponseObject, error) {
	if err := s.ledger.IgnorePriceChange(ctx, actor(ctx), req.ChargeId); err != nil {
		code, body, err := ledgerError(err)
		return IgnorePriceChangedefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return IgnorePriceChange204Response{}, nil
}

// AcceptPriceChange plans a charge's new price.
func (s Server) AcceptPriceChange(ctx context.Context, req AcceptPriceChangeRequestObject) (AcceptPriceChangeResponseObject, error) {
	c, err := s.ledger.AcceptPriceChange(ctx, actor(ctx), req.ChargeId)
	if err != nil {
		code, body, err := ledgerError(err)
		return AcceptPriceChangedefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return AcceptPriceChange200JSONResponse(chargeJSON(c)), nil
}

// DeleteRecurringCharge soft-deletes a Recurring charge.
func (s Server) DeleteRecurringCharge(ctx context.Context, req DeleteRecurringChargeRequestObject) (DeleteRecurringChargeResponseObject, error) {
	if err := s.ledger.DeleteRecurringCharge(ctx, actor(ctx), req.ChargeId); err != nil {
		code, body, err := ledgerError(err)
		return DeleteRecurringChargedefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return DeleteRecurringCharge204Response{}, nil
}

// GetRecurringChargeHistory is a Recurring charge's audit trail.
func (s Server) GetRecurringChargeHistory(ctx context.Context, req GetRecurringChargeHistoryRequestObject) (GetRecurringChargeHistoryResponseObject, error) {
	es, err := s.ledger.RecurringChargeHistory(ctx, actor(ctx), req.ChargeId)
	if err != nil {
		code, body, err := ledgerError(err)
		return GetRecurringChargeHistorydefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out, err := auditJSON(es)
	return GetRecurringChargeHistory200JSONResponse(out), err
}

// ListDueItems lists the Due items of a date window.
func (s Server) ListDueItems(ctx context.Context, req ListDueItemsRequestObject) (ListDueItemsResponseObject, error) {
	p := req.Params
	items, err := s.ledger.DueItems(ctx, actor(ctx), ledger.DueFilter{From: ledger.Date(p.From), To: ledger.Date(p.To),
		HouseholdID: str(p.HouseholdId), ChargeID: str(p.ChargeId)})
	if err != nil {
		code, body, err := ledgerError(err)
		return ListDueItemsdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := ListDueItems200JSONResponse{}
	for _, d := range items {
		out = append(out, dueJSON(d))
	}
	return out, nil
}

// MatchDueItem settles a Due item with a Transaction.
func (s Server) MatchDueItem(ctx context.Context, req MatchDueItemRequestObject) (MatchDueItemResponseObject, error) {
	d, err := s.ledger.MatchDueItem(ctx, actor(ctx), req.ChargeId, ledger.Date(req.Date), req.Body.TransactionId)
	if err != nil {
		code, body, err := ledgerError(err)
		return MatchDueItemdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return MatchDueItem200JSONResponse(dueJSON(d)), nil
}

// UnmatchDueItem removes a Due item's match.
func (s Server) UnmatchDueItem(ctx context.Context, req UnmatchDueItemRequestObject) (UnmatchDueItemResponseObject, error) {
	d, err := s.ledger.UnmatchDueItem(ctx, actor(ctx), req.ChargeId, ledger.Date(req.Date))
	if err != nil {
		code, body, err := ledgerError(err)
		return UnmatchDueItemdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return UnmatchDueItem200JSONResponse(dueJSON(d)), nil
}

// SkipDueItem marks a Due item as not happening.
func (s Server) SkipDueItem(ctx context.Context, req SkipDueItemRequestObject) (SkipDueItemResponseObject, error) {
	d, err := s.ledger.SkipDueItem(ctx, actor(ctx), req.ChargeId, ledger.Date(req.Date))
	if err != nil {
		code, body, err := ledgerError(err)
		return SkipDueItemdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return SkipDueItem200JSONResponse(dueJSON(d)), nil
}

// UnskipDueItem takes a skip back.
func (s Server) UnskipDueItem(ctx context.Context, req UnskipDueItemRequestObject) (UnskipDueItemResponseObject, error) {
	d, err := s.ledger.UnskipDueItem(ctx, actor(ctx), req.ChargeId, ledger.Date(req.Date))
	if err != nil {
		code, body, err := ledgerError(err)
		return UnskipDueItemdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return UnskipDueItem200JSONResponse(dueJSON(d)), nil
}

// ListDueItemSuggestions ranks the Transactions that could settle a Due item.
func (s Server) ListDueItemSuggestions(ctx context.Context, req ListDueItemSuggestionsRequestObject) (ListDueItemSuggestionsResponseObject, error) {
	ss, err := s.ledger.DueItemSuggestions(ctx, actor(ctx), req.ChargeId, ledger.Date(req.Date))
	if err != nil {
		code, body, err := ledgerError(err)
		return ListDueItemSuggestionsdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := ListDueItemSuggestions200JSONResponse{}
	for _, x := range ss {
		out = append(out, MatchSuggestion{Transaction: transactionJSON(x.Transaction), Score: x.Score})
	}
	return out, nil
}

// ListChargeSuggestions proposes Recurring charges from past Transactions.
func (s Server) ListChargeSuggestions(ctx context.Context, req ListChargeSuggestionsRequestObject) (ListChargeSuggestionsResponseObject, error) {
	rs, err := s.ledger.ChargeSuggestions(ctx, actor(ctx), str(req.Params.HouseholdId))
	if err != nil {
		code, body, err := ledgerError(err)
		return ListChargeSuggestionsdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := make(ListChargeSuggestions200JSONResponse, 0, len(rs))
	for _, r := range rs {
		out = append(out, ChargeSuggestion{Scope: r.Scope, NextStart: string(r.Next), HouseholdId: ptr(r.HouseholdID), Shared: r.Shared, MerchantKey: r.MerchantKey, Merchant: r.Merchant,
			Sign: ChargeSuggestionSign(r.Sign), AccountId: r.AccountID, Amount: r.Amount, AmountFixed: r.Fixed, CategoryId: ptr(r.CategoryID),
			Schedule: scheduleJSON(r.Rule), GraceDays: r.GraceDays, Occurrences: r.Occurrences, From: string(r.First), To: string(r.Last),
			PastLines: r.PastLines})
	}
	return out, nil
}

// AcceptChargeSuggestion creates the charge of a suggestion.
func (s Server) AcceptChargeSuggestion(ctx context.Context, req AcceptChargeSuggestionRequestObject) (AcceptChargeSuggestionResponseObject, error) {
	b := req.Body
	res, err := s.ledger.AcceptChargeSuggestion(ctx, actor(ctx), ledger.AcceptChargeInput{Scope: b.Scope, MerchantKey: b.MerchantKey, Sign: string(b.Sign),
		AccountID: b.AccountId, Charge: chargeInput(&b.Charge), MatchPast: flag(b.MatchPast), CreateRule: flag(b.CreateRule)})
	if err != nil {
		code, body, err := ledgerError(err)
		return AcceptChargeSuggestiondefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return AcceptChargeSuggestion201JSONResponse{Charge: chargeJSON(res.Charge), RunId: ptr(res.RunID), Matched: res.Matched,
		RuleCreated: res.RuleCreated, MatchFailed: ptrBool(res.MatchFailed)}, nil
}

// DismissChargeSuggestion hides a suggestion.
func (s Server) DismissChargeSuggestion(ctx context.Context, req DismissChargeSuggestionRequestObject) (DismissChargeSuggestionResponseObject, error) {
	b := req.Body
	if err := s.ledger.DismissChargeSuggestion(ctx, actor(ctx), b.Scope, b.MerchantKey, string(b.Sign), b.AccountId); err != nil {
		code, body, err := ledgerError(err)
		return DismissChargeSuggestiondefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return DismissChargeSuggestion204Response{}, nil
}
