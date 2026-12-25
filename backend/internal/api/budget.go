package api

import (
	"context"
	"sort"

	"github.com/Rombond/budgestify/backend/internal/forecast"
	"github.com/Rombond/budgestify/backend/internal/ledger"
)

// Caps, Left to live and Scenarios: map JSON to ledger inputs; every rule lives in internal/ledger.

func capJSON(c ledger.Cap) Cap {
	return Cap{CategoryId: c.CategoryID, HouseholdId: ptr(c.HouseholdID), Amount: c.Amount, UpdatedBy: ptr(c.UpdatedBy),
		UpdatedAt: c.UpdatedAt}
}

func totalsJSON(r forecast.Result) []ForecastTotals {
	codes := make([]string, 0, len(r))
	for c := range r {
		codes = append(codes, c)
	}
	sort.Strings(codes)
	out := []ForecastTotals{}
	for _, c := range codes {
		t := r[c]
		out = append(out, ForecastTotals{Currency: c, Income: t.Income, Charges: t.Charges,
			SpentOutsideCharges: t.SpentOutsideCharges, LeftToLive: t.LeftToLive, CashIncome: t.CashIncome,
			CashCharges: t.CashCharges, CashLeftToLive: t.CashLeftToLive})
	}
	return out
}

func householdParam(p *BudgetHouseholdId) string {
	if p == nil {
		return ""
	}
	return *p
}

// GetCapStatus checks a month's spending against a tree's Caps.
func (s Server) GetCapStatus(ctx context.Context, req GetCapStatusRequestObject) (GetCapStatusResponseObject, error) {
	r, err := s.ledger.CapStatus(ctx, actor(ctx), householdParam(req.Params.HouseholdId), ledger.Month(req.Params.Month))
	if err != nil {
		code, body, err := ledgerError(err)
		return GetCapStatusdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := GetCapStatus200JSONResponse{Month: req.Params.Month, Currency: ptr(r.Currency), Caps: []Cap{},
		Statuses: []CapStatus{}, Near: append([]string{}, r.Near...), Alerts: []CoherenceAlert{}, Unconverted: []CategorySpending{}}
	for _, c := range r.Caps {
		out.Caps = append(out.Caps, capJSON(c))
	}
	for _, x := range r.Statuses {
		out.Statuses = append(out.Statuses, CapStatus{CategoryId: x.Category, Cap: x.Cap, Spent: x.Spent, Remaining: x.Remaining, Over: x.Over})
	}
	for _, a := range r.Alerts {
		out.Alerts = append(out.Alerts, CoherenceAlert{CategoryId: a.Category, Cap: a.Cap, ChildrenCaps: a.ChildrenCaps, ChildrenIds: a.Children})
	}
	for _, u := range r.Unconverted {
		out.Unconverted = append(out.Unconverted, CategorySpending{CategoryId: ptr(u.CategoryID), Amount: u.Amount})
	}
	return out, nil
}

// PutCap sets a category's Cap.
func (s Server) PutCap(ctx context.Context, req PutCapRequestObject) (PutCapResponseObject, error) {
	c, err := s.ledger.PutCap(ctx, actor(ctx), req.CategoryId, req.Body.Amount)
	if err != nil {
		code, body, err := ledgerError(err)
		return PutCapdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return PutCap200JSONResponse(capJSON(c)), nil
}

// DeleteCap removes a category's Cap.
func (s Server) DeleteCap(ctx context.Context, req DeleteCapRequestObject) (DeleteCapResponseObject, error) {
	if err := s.ledger.DeleteCap(ctx, actor(ctx), req.CategoryId); err != nil {
		code, body, err := ledgerError(err)
		return DeleteCapdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return DeleteCap204Response{}, nil
}

// GetCapHistory is a Cap's audit trail.
func (s Server) GetCapHistory(ctx context.Context, req GetCapHistoryRequestObject) (GetCapHistoryResponseObject, error) {
	es, err := s.ledger.CapHistory(ctx, actor(ctx), req.CategoryId)
	if err != nil {
		code, body, err := ledgerError(err)
		return GetCapHistorydefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out, err := auditJSON(es)
	return GetCapHistory200JSONResponse(out), err
}

// GetLeftToLive is a month's Left to live.
func (s Server) GetLeftToLive(ctx context.Context, req GetLeftToLiveRequestObject) (GetLeftToLiveResponseObject, error) {
	if householdParam(req.Params.HouseholdId) == "" {
		p, err := s.ledger.PersonalLeftToLive(ctx, actor(ctx), ledger.Month(req.Params.Month))
		if err != nil {
			code, body, err := ledgerError(err)
			return GetLeftToLivedefaultJSONResponse{StatusCode: code, Body: body}, err
		}
		parts, together, converted, unconverted := []HouseholdPart{}, totalsJSON(p.Together), totalsJSON(p.Converted), totalsJSON(p.Unconverted)
		for _, x := range p.Parts {
			parts = append(parts, HouseholdPart{HouseholdId: x.HouseholdID, Totals: totalsJSON(x.Totals), Unresolved: x.Unresolved})
		}
		return GetLeftToLive200JSONResponse{Month: req.Params.Month, Totals: totalsJSON(p.Own), Parts: &parts, Together: &together,
			Converted: &converted, Unconverted: &unconverted}, nil
	}
	r, err := s.ledger.LeftToLive(ctx, actor(ctx), householdParam(req.Params.HouseholdId), ledger.Month(req.Params.Month))
	if err != nil {
		code, body, err := ledgerError(err)
		return GetLeftToLivedefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	converted, unconverted := totalsJSON(r.Converted), totalsJSON(r.Unconverted)
	return GetLeftToLive200JSONResponse{Month: req.Params.Month, Totals: totalsJSON(r.Totals), Converted: &converted, Unconverted: &unconverted}, nil
}

func scenarioJSON(sc ledger.Scenario) Scenario {
	out := Scenario{Id: sc.ID, HouseholdId: ptr(sc.HouseholdID), OwnerUserId: ptr(sc.OwnerUserID), Name: sc.Name,
		RemoveChargeIds: sc.RemoveChargeIDs, Lines: []ScenarioLine{}, CreatedAt: sc.CreatedAt, UpdatedAt: sc.UpdatedAt}
	for _, l := range sc.Lines {
		out.Lines = append(out.Lines, ScenarioLine{Id: l.ID, ChargeId: ptr(l.ChargeID), Name: l.Name,
			Kind: ScenarioLineKind(l.Kind), Amount: l.Amount, Schedule: scheduleJSON(l.Rule)})
	}
	out.Categories = []ScenarioCategoryOverride{}
	for _, c := range sc.Categories {
		out.Categories = append(out.Categories, ScenarioCategoryOverride{CategoryId: c.CategoryID, Amount: c.Amount})
	}
	return out
}

func scenarioInput(b *ScenarioInput) ledger.ScenarioInput {
	in := ledger.ScenarioInput{HouseholdID: str(b.HouseholdId), Name: b.Name}
	if b.RemoveChargeIds != nil {
		in.RemoveChargeIDs = *b.RemoveChargeIds
	}
	if b.Lines != nil {
		for _, l := range *b.Lines {
			in.Lines = append(in.Lines, ledger.ScenarioLine{ChargeID: str(l.ChargeId), Name: l.Name,
				Kind: ledger.LineKind(l.Kind), Amount: l.Amount, Rule: scheduleRule(l.Schedule)})
		}
	}
	if b.Categories != nil {
		for _, c := range *b.Categories {
			in.Categories = append(in.Categories, ledger.CategoryOverride{CategoryID: c.CategoryId, Amount: c.Amount})
		}
	}
	return in
}

// ListScenarios lists a tree's Scenarios.
func (s Server) ListScenarios(ctx context.Context, req ListScenariosRequestObject) (ListScenariosResponseObject, error) {
	list, err := s.ledger.Scenarios(ctx, actor(ctx), householdParam(req.Params.HouseholdId))
	if err != nil {
		code, body, err := ledgerError(err)
		return ListScenariosdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := ListScenarios200JSONResponse{}
	for _, sc := range list {
		out = append(out, scenarioJSON(sc))
	}
	return out, nil
}

// CreateScenario creates a Scenario.
func (s Server) CreateScenario(ctx context.Context, req CreateScenarioRequestObject) (CreateScenarioResponseObject, error) {
	sc, err := s.ledger.CreateScenario(ctx, actor(ctx), scenarioInput(req.Body))
	if err != nil {
		code, body, err := ledgerError(err)
		return CreateScenariodefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return CreateScenario201JSONResponse(scenarioJSON(sc)), nil
}

// GetScenario is one Scenario.
func (s Server) GetScenario(ctx context.Context, req GetScenarioRequestObject) (GetScenarioResponseObject, error) {
	sc, err := s.ledger.GetScenario(ctx, actor(ctx), req.ScenarioId)
	if err != nil {
		code, body, err := ledgerError(err)
		return GetScenariodefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return GetScenario200JSONResponse(scenarioJSON(sc)), nil
}

// UpdateScenario replaces a Scenario.
func (s Server) UpdateScenario(ctx context.Context, req UpdateScenarioRequestObject) (UpdateScenarioResponseObject, error) {
	sc, err := s.ledger.UpdateScenario(ctx, actor(ctx), req.ScenarioId, scenarioInput(req.Body))
	if err != nil {
		code, body, err := ledgerError(err)
		return UpdateScenariodefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return UpdateScenario200JSONResponse(scenarioJSON(sc)), nil
}

// DeleteScenario deletes a Scenario.
func (s Server) DeleteScenario(ctx context.Context, req DeleteScenarioRequestObject) (DeleteScenarioResponseObject, error) {
	if err := s.ledger.DeleteScenario(ctx, actor(ctx), req.ScenarioId); err != nil {
		code, body, err := ledgerError(err)
		return DeleteScenariodefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return DeleteScenario204Response{}, nil
}

// GetScenarioHistory is a Scenario's audit trail.
func (s Server) GetScenarioHistory(ctx context.Context, req GetScenarioHistoryRequestObject) (GetScenarioHistoryResponseObject, error) {
	es, err := s.ledger.ScenarioHistory(ctx, actor(ctx), req.ScenarioId)
	if err != nil {
		code, body, err := ledgerError(err)
		return GetScenarioHistorydefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out, err := auditJSON(es)
	return GetScenarioHistory200JSONResponse(out), err
}

// EvaluateScenario evaluates a Scenario for a month.
func (s Server) EvaluateScenario(ctx context.Context, req EvaluateScenarioRequestObject) (EvaluateScenarioResponseObject, error) {
	ev, err := s.ledger.EvaluateScenario(ctx, actor(ctx), req.ScenarioId, ledger.Month(req.Params.Month))
	if err != nil {
		code, body, err := ledgerError(err)
		return EvaluateScenariodefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return EvaluateScenario200JSONResponse{Month: req.Params.Month, Totals: totalsJSON(ev.Totals),
		Delta: totalsJSON(ev.Delta), IgnoredChargeIds: ev.Ignored}, nil
}

// GetCashflow is a month's Sankey nodes and links.
func (s Server) GetCashflow(ctx context.Context, req GetCashflowRequestObject) (GetCashflowResponseObject, error) {
	c, err := s.ledger.Cashflow(ctx, actor(ctx), householdParam(req.Params.HouseholdId), ledger.Month(req.Params.Month),
		flag(req.Params.Subcategories))
	if err != nil {
		code, body, err := ledgerError(err)
		return GetCashflowdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := GetCashflow200JSONResponse{Month: req.Params.Month, Nodes: []CashflowNode{}, Links: []CashflowLink{},
		Unconverted: []CashflowSkipped{}}
	if c.Currency != "" {
		out.Currency, out.Income, out.Expenses = &c.Currency, &c.Income, &c.Expenses
		if c.PersonalCharges.Minor() != 0 {
			out.PersonalCharges = &c.PersonalCharges
		}
	}
	for _, n := range c.Nodes {
		out.Nodes = append(out.Nodes, CashflowNode{Id: n.ID, Kind: CashflowNodeKind(n.Kind), CategoryId: ptr(n.CategoryID)})
	}
	for _, l := range c.Links {
		out.Links = append(out.Links, CashflowLink{Source: l.Source, Target: l.Target, Amount: l.Amount})
	}
	for _, u := range c.Unconverted {
		out.Unconverted = append(out.Unconverted, CashflowSkipped{Kind: CashflowSkippedKind(u.Kind), CategoryId: ptr(u.CategoryID), Amount: u.Amount})
	}
	return out, nil
}

func baselineInput(b *BaselineInput) ledger.BaselineInput {
	var in ledger.BaselineInput
	if b == nil {
		return in
	}
	if b.Mode != nil {
		in.Mode = ledger.BaselineMode(*b.Mode)
	}
	if b.Months != nil {
		in.Months = *b.Months
	}
	if b.Entries != nil {
		for _, e := range *b.Entries {
			in.Entries = append(in.Entries, ledger.BaselineEntry{CategoryID: str(e.CategoryId), Kind: ledger.LineKind(e.Kind), Amount: e.Amount})
		}
	}
	return in
}

func summaryJSON(s forecast.Summary) ComparisonSummary {
	return ComparisonSummary{Income: s.Income, Spending: s.Spending, LeftOver: s.LeftOver}
}

// CompareScenario compares a Scenario with a baseline for a month, by category and income.
func (s Server) CompareScenario(ctx context.Context, req CompareScenarioRequestObject) (CompareScenarioResponseObject, error) {
	c, err := s.ledger.CompareScenario(ctx, actor(ctx), req.ScenarioId, ledger.Month(req.Body.Month), baselineInput(req.Body.Baseline))
	if err != nil {
		code, body, err := ledgerError(err)
		return CompareScenariodefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := CompareScenario200JSONResponse{Month: req.Body.Month, Currency: ptr(c.Currency), Basis: ScenarioComparisonBasis(c.Basis), MonthsUsed: c.MonthsUsed,
		Rows: []ComparisonRow{}, Totals: []ComparisonTotals{}, IgnoredChargeIds: c.Ignored, IgnoredCategoryIds: c.IgnoredCategories}
	for _, r := range c.Rows {
		kind := ScenarioLineKind(ledger.LineCharge)
		if r.Key.Kind == forecast.Income {
			kind = ScenarioLineKind(ledger.LineIncome)
		}
		out.Rows = append(out.Rows, ComparisonRow{Kind: kind, CategoryId: ptr(r.Key.Category), Baseline: r.Baseline,
			Scenario: r.Scenario, Delta: r.Delta})
	}
	codes := make([]string, 0, len(c.Totals))
	for code := range c.Totals {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	for _, code := range codes {
		t := c.Totals[code]
		out.Totals = append(out.Totals, ComparisonTotals{Currency: code, Baseline: summaryJSON(t.Baseline),
			Scenario: summaryJSON(t.Scenario), Delta: summaryJSON(t.Delta)})
	}
	return out, nil
}
