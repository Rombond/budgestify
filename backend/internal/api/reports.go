package api

import (
	"context"

	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/reports"
)

func skippedJSON(in []reports.Skipped) []ReportSkipped {
	out := make([]ReportSkipped, 0, len(in))
	for _, s := range in {
		out = append(out, ReportSkipped{Month: s.Month, CategoryId: ptr(s.CategoryID), Planned: s.Planned, Amount: s.Amount})
	}
	return out
}

// GetSpendingByCategory is a Household's spending and income by category per month.
func (s Server) GetSpendingByCategory(ctx context.Context, req GetSpendingByCategoryRequestObject) (GetSpendingByCategoryResponseObject, error) {
	r, err := s.ledger.SpendingReport(ctx, actor(ctx), req.Params.HouseholdId, ledger.Month(req.Params.From), ledger.Month(req.Params.To))
	if err != nil {
		code, body, err := ledgerError(err)
		return GetSpendingByCategorydefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := GetSpendingByCategory200JSONResponse{Currency: r.Currency, Months: []SpendingReportMonth{}, Unconverted: skippedJSON(r.Unconverted)}
	for _, m := range r.Months {
		sm := SpendingReportMonth{Month: m.Month, Income: m.Income, Expenses: m.Expenses, Categories: []ReportCategoryAmount{}}
		for _, c := range m.Categories {
			sm.Categories = append(sm.Categories, ReportCategoryAmount{CategoryId: ptr(c.CategoryID),
				Kind: ReportCategoryAmountKind(c.Kind), Own: c.Own, Total: c.Total})
		}
		out.Months = append(out.Months, sm)
	}
	return out, nil
}

// GetPlannedVsActual compares what Recurring charges and Caps plan with the Household's Shared lines.
func (s Server) GetPlannedVsActual(ctx context.Context, req GetPlannedVsActualRequestObject) (GetPlannedVsActualResponseObject, error) {
	r, err := s.ledger.PlannedVsActualReport(ctx, actor(ctx), req.Params.HouseholdId, ledger.Month(req.Params.From), ledger.Month(req.Params.To))
	if err != nil {
		code, body, err := ledgerError(err)
		return GetPlannedVsActualdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := GetPlannedVsActual200JSONResponse{Currency: r.Currency, Months: []PlannedVsActualMonth{}, Unconverted: skippedJSON(r.Unconverted)}
	for _, m := range r.Months {
		pm := PlannedVsActualMonth{Month: m.Month, PlannedIncome: m.PlannedIncome, ActualIncome: m.ActualIncome,
			PlannedExpenses: m.PlannedExpenses, ActualExpenses: m.ActualExpenses, Rows: []PlanRow{}}
		for _, row := range m.Rows {
			pr := PlanRow{CategoryId: ptr(row.CategoryID), Kind: PlanRowKind(row.Kind), PlannedOwn: row.PlannedOwn,
				Planned: row.Planned, ActualOwn: row.ActualOwn, Actual: row.Actual, Cap: row.Cap}
			pm.Rows = append(pm.Rows, pr)
		}
		out.Months = append(out.Months, pm)
	}
	return out, nil
}

func flowJSON(f reports.Flow) SavingsFlow {
	out := SavingsFlow{Income: f.Income, Expenses: f.Expenses, Savings: f.Savings}
	if f.Rate != nil {
		r := f.Rate.String()
		out.Rate = &r
	}
	return out
}

func rateOf(f reports.Flow) *string {
	if f.Rate == nil {
		return nil
	}
	r := f.Rate.String()
	return &r
}

// GetSavings is the Household's and each Member's income minus spending per month.
func (s Server) GetSavings(ctx context.Context, req GetSavingsRequestObject) (GetSavingsResponseObject, error) {
	r, err := s.ledger.SavingsReport(ctx, actor(ctx), req.Params.HouseholdId, ledger.Month(req.Params.From), ledger.Month(req.Params.To))
	if err != nil {
		code, body, err := ledgerError(err)
		return GetSavingsdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := GetSavings200JSONResponse{Currency: r.Currency, Months: []SavingsMonth{}, Unattributed: append([]string{}, r.Unattributed...),
		Unconverted: skippedJSON(r.Unconverted)}
	for _, m := range r.Months {
		sm := SavingsMonth{Month: m.Month, Household: flowJSON(m.Household), Members: []MemberSavings{}}
		for _, mf := range m.Members {
			ms := MemberSavings{MemberId: mf.MemberID, Name: mf.Name, Shared: flowJSON(mf.Shared), Total: flowJSON(mf.Total)}
			if mf.Personal != nil {
				p := flowJSON(*mf.Personal)
				ms.Personal = &p
			}
			sm.Members = append(sm.Members, ms)
		}
		out.Months = append(out.Months, sm)
	}
	return out, nil
}

// GetSavingsRate is the Household's and each Member's savings over income per month.
func (s Server) GetSavingsRate(ctx context.Context, req GetSavingsRateRequestObject) (GetSavingsRateResponseObject, error) {
	r, err := s.ledger.SavingsReport(ctx, actor(ctx), req.Params.HouseholdId, ledger.Month(req.Params.From), ledger.Month(req.Params.To))
	if err != nil {
		code, body, err := ledgerError(err)
		return GetSavingsRatedefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := GetSavingsRate200JSONResponse{Months: []SavingsRateMonth{}}
	for _, m := range r.Months {
		rm := SavingsRateMonth{Month: m.Month, Rate: rateOf(m.Household), Members: []SavingsRateMember{}}
		for _, mf := range m.Members {
			rm.Members = append(rm.Members, SavingsRateMember{MemberId: mf.MemberID, Name: mf.Name, Rate: rateOf(mf.Total)})
		}
		out.Months = append(out.Months, rm)
	}
	return out, nil
}
