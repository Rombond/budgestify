package api

import (
	"context"

	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/portfolio"
)

// Portfolio and Net worth (ADR 0014): maps JSON to portfolio calls; the rules live in internal/portfolio.

func securityJSON(s portfolio.Security) Security {
	return Security{Id: s.ID, Symbol: s.Symbol, Name: s.Name, Currency: s.Currency, Kind: SecurityKind(s.Kind),
		Isin: ptr(s.ISIN), Cusip: ptr(s.CUSIP), TradingCurrency: ptr(s.TradingCurrency), PriceSymbol: ptr(s.ProviderSymbol)}
}

func priceJSON(p portfolio.Price) SecurityPrice {
	return SecurityPrice{Date: p.Date, Price: p.Price, Source: p.Source, TradingPrice: ptr(p.TradingPrice)}
}

func operationJSON(o portfolio.Operation) Operation {
	out := Operation{Id: o.ID, AccountId: o.AccountID, SecurityId: ptr(o.SecurityID), Kind: OperationKind(o.Kind), Date: o.Date,
		Quantity: ptr(o.Quantity), Price: ptr(o.Price), Amount: o.Amount, Fees: o.Fees, ExternalId: ptr(o.ExternalID)}
	if o.Security != nil {
		sec := securityJSON(*o.Security)
		out.Security = &sec
	}
	return out
}

func operationInput(b OperationInput) portfolio.OperationInput {
	in := portfolio.OperationInput{Kind: portfolio.OpKind(b.Kind), Date: b.Date, SecurityID: str(b.SecurityId),
		Quantity: str(b.Quantity), Price: str(b.Price), Amount: b.Amount, Fees: b.Fees}
	return in
}

func positionJSON(p portfolio.PositionValue) PositionValue {
	out := PositionValue{Security: securityJSON(p.Security), Quantity: p.Quantity, CostBasis: p.CostBasis, Realized: p.Realized,
		Value: p.Value, Gain: p.Gain, ReferenceValue: p.ValueRef, ReferenceGain: p.GainRef, SimpleReturn: p.Return,
		DayChange: p.DayChange, DayChangeRatio: p.DayChangeRatio, Weight: p.Weight}
	if p.PrevPrice != nil {
		pp := priceJSON(*p.PrevPrice)
		out.PreviousPrice = &pp
	}
	if p.CostUnknown {
		t := true
		out.CostUnknown = &t
	}
	if p.Price != nil {
		pr := priceJSON(*p.Price)
		out.Price = &pr
	}
	return out
}

func valuationJSON(v portfolio.Valuation) Valuation {
	src := ValuationPositionsSource(v.Source)
	out := Valuation{AccountId: v.AccountID, AccountName: v.AccountName, Currency: v.Currency, AsOf: v.AsOf, Positions: []PositionValue{},
		Value: v.Value, Cost: v.Cost, Gain: v.Gain, SimpleReturn: v.Return, Incomplete: v.Incomplete,
		PositionsSource: &src}
	if v.Source == portfolio.PositionsFromConnector {
		t, d := v.SyncedAt, v.SnapshotDate
		out.PositionsSyncedAt, out.SnapshotDate = &t, &d
	}
	for _, p := range v.Positions {
		out.Positions = append(out.Positions, positionJSON(p))
	}
	return out
}

func roomJSON(r portfolio.RoomStatus) RoomStatus {
	out := RoomStatus{Subtype: RoomSubtype(r.Subtype), Year: r.Year, Limit: r.Limit, Used: r.Used, Remaining: r.Remaining,
		Status: RoomStatusStatus(r.Status), Unconverted: r.Unconverted, NotReported: r.NotReported, WithToConfirm: r.WithToConfirm,
		ToConfirm: []PossibleContribution{}}
	for _, p := range r.ToConfirm {
		out.ToConfirm = append(out.ToConfirm, PossibleContribution{TransactionId: p.TransactionID, AccountId: p.AccountID, Date: Date(p.Date),
			Description: p.Description, Amount: p.Amount})
	}
	return out
}

func netWorthJSON(n portfolio.NetWorth) NetWorth {
	return NetWorth{Currency: n.Currency, Date: n.Date, Assets: n.Assets, Investments: n.Investments, Liabilities: n.Liabilities,
		Total: n.Total, IncompleteAccountIds: n.Incomplete}
}

func dateParam(p *string) string { return str(p) }

// ListSecurities searches the current User's Securities and their Households'.
func (s Server) ListSecurities(ctx context.Context, req ListSecuritiesRequestObject) (ListSecuritiesResponseObject, error) {
	secs, err := s.portfolio.SearchSecurities(ctx, actor(ctx), str(req.Params.Q))
	if err != nil {
		code, body, err := ledgerError(err)
		return ListSecuritiesdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := ListSecurities200JSONResponse{}
	for _, x := range secs {
		out = append(out, securityJSON(x))
	}
	return out, nil
}

// CreateSecurity adds a Security of the current User's.
func (s Server) CreateSecurity(ctx context.Context, req CreateSecurityRequestObject) (CreateSecurityResponseObject, error) {
	b := req.Body
	sec, err := s.portfolio.CreateSecurity(ctx, actor(ctx), portfolio.SecurityInput{Symbol: b.Symbol, Name: b.Name,
		Currency: b.Currency, Kind: string(b.Kind)})
	if err != nil {
		code, body, err := ledgerError(err)
		return CreateSecuritydefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return CreateSecurity201JSONResponse(securityJSON(sec)), nil
}

// ListSecurityPrices lists the Price history of a Security.
func (s Server) ListSecurityPrices(ctx context.Context, req ListSecurityPricesRequestObject) (ListSecurityPricesResponseObject, error) {
	ps, err := s.portfolio.PriceHistory(ctx, actor(ctx), req.SecurityId, dateParam(req.Params.From), dateParam(req.Params.To))
	if err != nil {
		code, body, err := ledgerError(err)
		return ListSecurityPricesdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := ListSecurityPrices200JSONResponse{}
	for _, p := range ps {
		out = append(out, priceJSON(p))
	}
	return out, nil
}

// ListOperations lists an investment Account's Operations.
func (s Server) ListOperations(ctx context.Context, req ListOperationsRequestObject) (ListOperationsResponseObject, error) {
	ops, err := s.portfolio.Operations(ctx, actor(ctx), req.AccountId, portfolio.OperationQuery{SecurityID: str(req.Params.SecurityId),
		From: dateParam(req.Params.From), To: dateParam(req.Params.To)})
	if err != nil {
		code, body, err := ledgerError(err)
		return ListOperationsdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := ListOperations200JSONResponse{}
	for _, o := range ops {
		out = append(out, operationJSON(o))
	}
	return out, nil
}

// CreateOperation records an Operation.
func (s Server) CreateOperation(ctx context.Context, req CreateOperationRequestObject) (CreateOperationResponseObject, error) {
	o, err := s.portfolio.RecordOperation(ctx, actor(ctx), req.AccountId, operationInput(*req.Body))
	if err != nil {
		code, body, err := ledgerError(err)
		return CreateOperationdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return CreateOperation201JSONResponse(operationJSON(o)), nil
}

// UpdateOperation replaces an Operation.
func (s Server) UpdateOperation(ctx context.Context, req UpdateOperationRequestObject) (UpdateOperationResponseObject, error) {
	o, err := s.portfolio.UpdateOperation(ctx, actor(ctx), req.AccountId, req.OperationId, operationInput(*req.Body))
	if err != nil {
		code, body, err := ledgerError(err)
		return UpdateOperationdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return UpdateOperation200JSONResponse(operationJSON(o)), nil
}

// DeleteOperation deletes an Operation.
func (s Server) DeleteOperation(ctx context.Context, req DeleteOperationRequestObject) (DeleteOperationResponseObject, error) {
	if err := s.portfolio.DeleteOperation(ctx, actor(ctx), req.AccountId, req.OperationId); err != nil {
		code, body, err := ledgerError(err)
		return DeleteOperationdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return DeleteOperation204Response{}, nil
}

// GetAccountPortfolio values one investment Account.
func (s Server) GetAccountPortfolio(ctx context.Context, req GetAccountPortfolioRequestObject) (GetAccountPortfolioResponseObject, error) {
	v, err := s.portfolio.AccountPortfolio(ctx, actor(ctx), req.AccountId, dateParam(req.Params.Date), str(req.Params.Currency))
	if err != nil {
		code, body, err := ledgerError(err)
		return GetAccountPortfoliodefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return GetAccountPortfolio200JSONResponse(valuationJSON(v)), nil
}

// GetPortfolio values every investment Account of a tree.
func (s Server) GetPortfolio(ctx context.Context, req GetPortfolioRequestObject) (GetPortfolioResponseObject, error) {
	p, err := s.portfolio.Portfolio(ctx, actor(ctx), householdParam(req.Params.HouseholdId), dateParam(req.Params.Date), str(req.Params.Currency))
	if err != nil {
		code, body, err := ledgerError(err)
		return GetPortfoliodefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := GetPortfolio200JSONResponse{Currency: p.Currency, AsOf: p.AsOf, Accounts: []Valuation{}, Value: p.Value, Cost: p.Cost,
		Gain: p.Gain, SimpleReturn: p.Return, Incomplete: p.Incomplete}
	for _, v := range p.Accounts {
		out.Accounts = append(out.Accounts, valuationJSON(v))
	}
	return out, nil
}

// GetGainHistory is the unrealized gain of a tree, or of one Account, over time.
func (s Server) GetGainHistory(ctx context.Context, req GetGainHistoryRequestObject) (GetGainHistoryResponseObject, error) {
	h, err := s.portfolio.GainHistory(ctx, actor(ctx), householdParam(req.Params.HouseholdId), str(req.Params.AccountId),
		dateParam(req.Params.From), str(req.Params.Currency))
	if err != nil {
		code, body, err := ledgerError(err)
		return GetGainHistorydefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := GetGainHistory200JSONResponse{}
	for _, p := range h {
		out = append(out, GainPoint{Date: p.Date, Value: p.Value, Cost: p.Cost, Gain: p.Gain, SimpleReturn: p.Return})
	}
	return out, nil
}

// GetContributionRoom is the current User's Contribution room for a year.
func (s Server) GetContributionRoom(ctx context.Context, req GetContributionRoomRequestObject) (GetContributionRoomResponseObject, error) {
	rs, err := s.portfolio.ContributionRoom(ctx, actor(ctx), req.Params.Year)
	if err != nil {
		code, body, err := ledgerError(err)
		return GetContributionRoomdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := GetContributionRoom200JSONResponse{}
	for _, r := range rs {
		out = append(out, roomJSON(r))
	}
	return out, nil
}

// SetContributionRoom sets a yearly limit.
func (s Server) SetContributionRoom(ctx context.Context, req SetContributionRoomRequestObject) (SetContributionRoomResponseObject, error) {
	r, err := s.portfolio.SetContributionRoom(ctx, actor(ctx), ledger.InvestmentSubtype(req.Subtype), req.Year, req.Body.Limit)
	if err != nil {
		code, body, err := ledgerError(err)
		return SetContributionRoomdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return SetContributionRoom200JSONResponse(roomJSON(r)), nil
}

// GetNetWorth is the Net worth of a tree.
func (s Server) GetNetWorth(ctx context.Context, req GetNetWorthRequestObject) (GetNetWorthResponseObject, error) {
	n, err := s.portfolio.NetWorth(ctx, actor(ctx), householdParam(req.Params.HouseholdId), dateParam(req.Params.Date), str(req.Params.Currency))
	if err != nil {
		code, body, err := ledgerError(err)
		return GetNetWorthdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return GetNetWorth200JSONResponse(netWorthJSON(n)), nil
}

// GetNetWorthHistory is the Net worth of a tree over time.
func (s Server) GetNetWorthHistory(ctx context.Context, req GetNetWorthHistoryRequestObject) (GetNetWorthHistoryResponseObject, error) {
	interval := ""
	if req.Params.Interval != nil {
		interval = string(*req.Params.Interval)
	}
	from := dateParam(req.Params.From)
	if req.Params.All != nil && *req.Params.All {
		var err error
		if from, err = s.portfolio.EarliestDate(ctx, actor(ctx), householdParam(req.Params.HouseholdId), interval); err != nil {
			code, body, err := ledgerError(err)
			return GetNetWorthHistorydefaultJSONResponse{StatusCode: code, Body: body}, err
		}
	}
	h, err := s.portfolio.NetWorthHistory(ctx, actor(ctx), householdParam(req.Params.HouseholdId), from,
		dateParam(req.Params.To), interval, str(req.Params.Currency))
	if err != nil {
		code, body, err := ledgerError(err)
		return GetNetWorthHistorydefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := GetNetWorthHistory200JSONResponse{}
	for _, n := range h {
		out = append(out, netWorthJSON(n))
	}
	return out, nil
}

func holdingJSON(d portfolio.HoldingDetail) HoldingDetail {
	out := HoldingDetail{Security: securityJSON(d.Security), Currency: d.Currency, AsOf: d.AsOf, Accounts: []HoldingAccount{},
		Quantity: d.Quantity, CostBasis: d.CostBasis, Realized: d.Realized, AverageCost: d.AverageCost, DayChange: d.DayChange,
		DayChangeRatio: d.DayChangeRatio, Value: d.Value, Gain: d.Gain, ReferenceValue: d.ValueRef, ReferenceGain: d.GainRef,
		SimpleReturn: d.Return, Weight: d.Weight, Incomplete: d.Incomplete, Operations: []Operation{},
		AccountId: ptr(d.AccountID), PriceProvider: ptr(d.PriceProvider)}
	if d.CostUnknown {
		out.CostUnknown = ptrBool(true)
	}
	if d.PriceProvider != "" {
		out.PricesBackfilled = ptrBool(d.PricesBackfilled)
	}
	if d.Price != nil {
		p := priceJSON(*d.Price)
		out.Price = &p
	}
	if d.PrevPrice != nil {
		p := priceJSON(*d.PrevPrice)
		out.PreviousPrice = &p
	}
	for _, a := range d.Accounts {
		out.Accounts = append(out.Accounts, HoldingAccount{AccountId: a.AccountID, AccountName: a.AccountName,
			PositionsSource: HoldingAccountPositionsSource(a.Source), Position: positionJSON(a.Position)})
	}
	for _, o := range d.Operations {
		out.Operations = append(out.Operations, operationJSON(o))
	}
	return out
}

// GetHolding is one Security across the Accounts of a scope.
func (s Server) GetHolding(ctx context.Context, req GetHoldingRequestObject) (GetHoldingResponseObject, error) {
	d, err := s.portfolio.HoldingDetail(ctx, actor(ctx), req.SecurityId, str(req.Params.AccountId), householdParam(req.Params.HouseholdId),
		str(req.Params.Currency))
	if err != nil {
		code, body, err := ledgerError(err)
		return GetHoldingdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return GetHolding200JSONResponse(holdingJSON(d)), nil
}

// BackfillSecurityPrices fetches the Price history of a held Security once.
func (s Server) BackfillSecurityPrices(ctx context.Context, req BackfillSecurityPricesRequestObject) (BackfillSecurityPricesResponseObject, error) {
	status, provider, err := s.portfolio.EnsureHistory(ctx, actor(ctx), req.SecurityId)
	if err != nil {
		code, body, err := ledgerError(err)
		return BackfillSecurityPricesdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return BackfillSecurityPrices200JSONResponse(PriceBackfill{Status: PriceBackfillStatus(status), Provider: ptr(provider)}), nil
}
