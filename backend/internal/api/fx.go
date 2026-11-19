package api

import (
	"context"

	"github.com/Rombond/budgestify/backend/internal/ledger"
)

// Exchange rates of a Household (ADR 0012): maps JSON to ledger calls; the rules live in internal/ledger and
// internal/fx.

func fxRateJSON(r ledger.FXRate) FxRate {
	out := FxRate{Currency: r.Currency, Reference: r.Reference, Rate: ptr(r.Rate), Date: ptr(r.Date), Forced: r.Forced}
	if r.Source != "" {
		src := FxRateSource(r.Source)
		out.Source = &src
	}
	return out
}

// ListHouseholdFxRates lists the rates into a Household's Reference currency.
func (s Server) ListHouseholdFxRates(ctx context.Context, req ListHouseholdFxRatesRequestObject) (ListHouseholdFxRatesResponseObject, error) {
	rates, err := s.ledger.HouseholdFX(ctx, actor(ctx), req.HouseholdId)
	if err != nil {
		code, body, err := ledgerError(err)
		return ListHouseholdFxRatesdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := ListHouseholdFxRates200JSONResponse{}
	for _, r := range rates {
		out = append(out, fxRateJSON(r))
	}
	return out, nil
}

// PutForcedFxRate forces a currency's rate into the Reference currency.
func (s Server) PutForcedFxRate(ctx context.Context, req PutForcedFxRateRequestObject) (PutForcedFxRateResponseObject, error) {
	r, err := s.ledger.SetForcedRate(ctx, actor(ctx), req.HouseholdId, req.Currency, req.Body.Rate)
	if err != nil {
		code, body, err := ledgerError(err)
		return PutForcedFxRatedefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return PutForcedFxRate200JSONResponse(fxRateJSON(r)), nil
}

// DeleteForcedFxRate removes a forced rate.
func (s Server) DeleteForcedFxRate(ctx context.Context, req DeleteForcedFxRateRequestObject) (DeleteForcedFxRateResponseObject, error) {
	if err := s.ledger.ClearForcedRate(ctx, actor(ctx), req.HouseholdId, req.Currency); err != nil {
		code, body, err := ledgerError(err)
		return DeleteForcedFxRatedefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return DeleteForcedFxRate204Response{}, nil
}
