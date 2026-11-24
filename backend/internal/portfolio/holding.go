package portfolio

import (
	"context"
	"errors"
	"time"

	"github.com/shopspring/decimal"

	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Holding detail and Price history (ADR 0019).

// HoldingAccount is the Position of the Security in one Account.
type HoldingAccount struct {
	AccountID, AccountName string
	Source                 string // PositionsFromOperations | PositionsFromConnector
	Position               PositionValue
}

// HoldingDetail is everything held of one Security in a scope (one Account, or a personal or Household tree),
// totalled. Quantity, CostBasis, Realized, Value and Gain are in the Security's currency, the Ref ones in
// Currency. Cost and gain only count Positions whose cost is known (CostUnknown when one is not). AverageCost is
// CostBasis over the quantity of the Positions it counts (up to 6 decimals), nil without a known cost. Weight is the
// Reference value over the scope's total value.
type HoldingDetail struct {
	Security       Security
	Currency, AsOf string
	AccountID      string // set when the scope is one Account
	Accounts       []HoldingAccount
	Quantity       string
	CostBasis      money.Amount
	Realized       money.Amount
	CostUnknown    bool
	AverageCost    *string
	Price          *Price
	PrevPrice      *Price
	DayChange      *money.Amount
	DayChangeRatio *string
	Value, Gain    *money.Amount
	ValueRef       *money.Amount
	GainRef        *money.Amount
	Return         *string
	Weight         *string
	Incomplete     bool
	Operations     []Operation
	// PriceProvider is the running provider's name ("" when off); PricesBackfilled whether it has backfilled this
	// Security's history.
	PriceProvider    string
	PricesBackfilled bool
}

// HoldingDetail answers for the actor: accountID "" is a tree (see Portfolio), else that one investment Account.
// 404 (ledger.ErrNotFound) when the scope holds none of the Security.
func (s *Service) HoldingDetail(ctx context.Context, actor, securityID, accountID, householdID, currency string) (HoldingDetail, error) {
	var t tree
	var err error
	if accountID != "" {
		a, aerr := s.investmentAccount(ctx, actor, accountID)
		if aerr != nil {
			return HoldingDetail{}, aerr
		}
		if t, err = s.treeOf(ctx, actor, a.HouseholdID, currency); err != nil {
			return HoldingDetail{}, err
		}
		t.accounts = []acct{a}
	} else if t, err = s.treeOf(ctx, actor, householdID, currency); err != nil {
		return HoldingDetail{}, err
	}
	l := s.st.LedgerRead()
	sec, err := l.Security(ctx, securityID)
	if err != nil {
		return HoldingDetail{}, notFound(err)
	}
	asOf := s.today()
	conv := newConverter(ctx, l, t.householdID, t.currency, asOf)
	d := HoldingDetail{Security: securityOf(sec), Currency: t.currency, AsOf: asOf, AccountID: accountID, Accounts: []HoldingAccount{},
		CostBasis: zero(sec.Currency), Realized: zero(sec.Currency), Operations: []Operation{}}
	scopeValue, valueRef, gainRef := zero(t.currency), zero(t.currency), zero(t.currency)
	// costQty is the quantity of the Positions whose cost counts: the average cost divides by it, not by the whole
	// quantity (a Position with no known cost, or no Price, adds no cost)
	qty, costQty := decimal.Zero, decimal.Zero
	value, gain, dayChg := zero(sec.Currency), zero(sec.Currency), zero(sec.Currency)
	var held, anyValue, anyGain, anyRef, anyGainRef bool
	var priced *PositionValue // the first Position with a Price: the holding's Price is that Security's
	allDay := true            // every priced Position has a day change
	var opAccounts []string
	for _, a := range t.accounts {
		if a.Type != string(ledger.Investment) {
			continue
		}
		v, err := s.valueAccount(ctx, l, conv, nil, a, asOf)
		if err != nil {
			return d, err
		}
		if scopeValue, err = scopeValue.Add(v.Value); err != nil {
			return d, wrapMoney(err)
		}
		for _, p := range v.Positions {
			if p.Security.ID != securityID {
				continue
			}
			held = true
			opAccounts = append(opAccounts, a.ID)
			d.Accounts = append(d.Accounts, HoldingAccount{AccountID: a.ID, AccountName: a.Name, Source: v.Source, Position: p})
			q, _ := decimal.NewFromString(p.Quantity)
			qty = qty.Add(q)
			if d.Realized, err = d.Realized.Add(p.Realized); err != nil {
				return d, wrapMoney(err)
			}
			if p.Price == nil || p.Value == nil {
				d.Incomplete = true
				continue
			}
			anyValue = true
			if priced == nil {
				priced = &p
			}
			if value, err = value.Add(*p.Value); err != nil {
				return d, wrapMoney(err)
			}
			if p.DayChange == nil {
				allDay = false
			} else if dayChg, err = dayChg.Add(*p.DayChange); err != nil {
				return d, wrapMoney(err)
			}
			if p.ValueRef == nil {
				d.Incomplete = true
			} else {
				anyRef = true
				if valueRef, err = valueRef.Add(*p.ValueRef); err != nil {
					return d, wrapMoney(err)
				}
			}
			if p.CostUnknown || (sec.Kind == KindCash && v.Source == PositionsFromConnector) {
				d.CostUnknown = d.CostUnknown || p.CostUnknown
				continue
			}
			anyGain = true
			costQty = costQty.Add(q)
			if d.CostBasis, err = d.CostBasis.Add(p.CostBasis); err != nil {
				return d, wrapMoney(err)
			}
			if gain, err = gain.Add(*p.Gain); err != nil {
				return d, wrapMoney(err)
			}
			if p.GainRef != nil {
				anyGainRef = true
				if gainRef, err = gainRef.Add(*p.GainRef); err != nil {
					return d, wrapMoney(err)
				}
			}
		}
	}
	if !held {
		return d, ledger.ErrNotFound
	}
	d.Quantity = qty.String()
	if anyValue {
		d.Value = &value
		d.Price = priced.Price
		// the day change of the whole holding: the sum of its priced Positions' (each moved by the same Price step)
		if allDay {
			d.PrevPrice, d.DayChange, d.DayChangeRatio = priced.PrevPrice, &dayChg, priced.DayChangeRatio
		}
	}
	if anyGain {
		d.Gain = &gain
		d.Return = ratio(gain, d.CostBasis)
		if costQty.IsPositive() && d.CostBasis.Minor() > 0 {
			avg := decimal.NewFromInt(d.CostBasis.Minor()).Shift(-int32(d.CostBasis.Currency().Digits())).Div(costQty).Round(6).String()
			d.AverageCost = &avg
		}
	}
	if anyRef && !d.Incomplete {
		d.ValueRef = &valueRef
		if scopeValue.Minor() > 0 {
			w := decimal.NewFromInt(valueRef.Minor()).Div(decimal.NewFromInt(scopeValue.Minor())).Round(4).String()
			d.Weight = &w
		}
	}
	if anyGainRef {
		d.GainRef = &gainRef
	}
	rows, err := l.Operations(ctx, store.OperationFilter{AccountIDs: opAccounts, SecurityID: securityID})
	if err != nil {
		return d, err
	}
	sp := securityOf(sec)
	for _, r := range rows {
		o := operationOf(r)
		o.Security = &sp
		d.Operations = append(d.Operations, o)
	}
	if s.prices != nil {
		d.PriceProvider = s.prices.Name()
		if d.PricesBackfilled, err = l.PriceBackfilled(ctx, securityID, d.PriceProvider); err != nil {
			return d, err
		}
	}
	return d, nil
}

// Statuses of a Price backfill.
const (
	BackfillDisabled    = "disabled"    // no provider is configured
	BackfillReady       = "ready"       // the history is stored
	BackfillPending     = "pending"     // it is being fetched already, or too many are: ask again shortly
	BackfillUnavailable = "unavailable" // the provider failed or does not know the Security; retried later
)

// backfillTimeout bounds the fetch a page visit waits for.
const backfillTimeout = 45 * time.Second

// maxOnDemandFetches bounds the provider fetches page visits run at once, whoever asks: more answer pending.
const maxOnDemandFetches = 2

// claimFetch marks a Security's Prices as being fetched; false when they already are (by the job or a page visit) or,
// onDemand, when maxOnDemandFetches are running. releaseFetch ends a claim.
func (s *Service) claimFetch(id string, onDemand bool) bool {
	s.backoffMu.Lock()
	defer s.backoffMu.Unlock()
	if s.inflight[id] || (onDemand && s.onDemand >= maxOnDemandFetches) {
		return false
	}
	if s.inflight == nil {
		s.inflight = map[string]bool{}
	}
	s.inflight[id] = true
	if onDemand {
		s.onDemand++
	}
	return true
}

func (s *Service) releaseFetch(id string, onDemand bool) {
	s.backoffMu.Lock()
	defer s.backoffMu.Unlock()
	delete(s.inflight, id)
	if onDemand {
		s.onDemand--
	}
}

// EnsureHistory fetches the five-year Price history of a Security the actor holds, once per provider (further
// calls answer ready at once), then keeps being kept up by the refresh job. Failures follow the same backoff as
// the job, so a User opening the page again and again never hammers the provider.
func (s *Service) EnsureHistory(ctx context.Context, actor, securityID string) (status, provider string, err error) {
	accounts, err := s.led.Accounts(ctx, actor)
	if err != nil {
		return "", "", err
	}
	ids := make([]string, len(accounts))
	for i, a := range accounts {
		ids[i] = a.ID
	}
	l := s.st.LedgerRead()
	if used, err := l.SecurityInAccounts(ctx, ids, securityID); err != nil || !used {
		if err == nil {
			err = ledger.ErrNotFound
		}
		return "", "", err
	}
	if s.prices == nil {
		return BackfillDisabled, "", nil
	}
	provider = s.prices.Name()
	if done, err := l.PriceBackfilled(ctx, securityID, provider); err != nil || done {
		return BackfillReady, provider, err
	}
	sec, err := l.Security(ctx, securityID)
	if err != nil {
		return "", "", notFound(err)
	}
	if sec.Kind == KindCash || s.backedOff(securityID) {
		return BackfillUnavailable, provider, nil
	}
	if !s.claimFetch(securityID, true) {
		return BackfillPending, provider, nil
	}
	defer s.releaseFetch(securityID, true)
	// detached from the request: a page closed mid-fetch neither wastes the fetch nor counts as a provider failure;
	// the timeout still bounds the wait (a provider that slow backs off like any transient failure)
	fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), backfillTimeout)
	defer cancel()
	if ferr := s.noteFetch(ctx, sec, s.refreshOne(fctx, l, sec)); ferr != nil || errors.Is(fctx.Err(), context.DeadlineExceeded) {
		return BackfillUnavailable, provider, nil
	}
	if done, err := l.PriceBackfilled(ctx, securityID, provider); err != nil || !done {
		return BackfillUnavailable, provider, err
	}
	return BackfillReady, provider, nil
}
