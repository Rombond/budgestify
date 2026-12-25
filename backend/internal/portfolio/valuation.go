package portfolio

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// PositionValue is a Position valued on a date. Value and Gain are in the Security's currency (nil when the
// Security has no Price); ValueRef and GainRef in the Reference currency (nil without a Price or a rate).
// Return is gain / cost basis (a decimal ratio rounded to 4 places, nil for a zero cost basis).
type PositionValue struct {
	Security  Security
	Quantity  string
	CostBasis money.Amount
	Realized  money.Amount
	Price     *Price
	Value     *money.Amount
	Gain      *money.Amount
	ValueRef  *money.Amount
	GainRef   *money.Amount
	Return    *string
	// CostUnknown: the Connector reported no cost: CostBasis is zero, and Gain, GainRef and Return are absent.
	CostUnknown bool
	// DayChange is the quantity times the move of the Price since the previous provider or Connector Price (in the
	// Security's currency), DayChangeRatio that move as a ratio of the previous Price (4 places); both nil without
	// two such Prices. PrevPrice is that previous Price. Weight is ValueRef over the Account's value (4 places).
	PrevPrice      *Price
	DayChange      *money.Amount
	DayChangeRatio *string
	Weight         *string
}

// Valuation is an Account's open Positions valued on AsOf in Currency (the Reference currency). Value, Cost and
// Gain only count Positions that could be valued and converted; Incomplete counts those that could not.
type Valuation struct {
	AccountID, AccountName, Currency, AsOf string
	Positions                              []PositionValue
	Value, Cost, Gain                      money.Amount
	Return                                 *string
	Incomplete                             int
	// Source of the Positions (ADR 0017): PositionsFromOperations, or PositionsFromConnector with the time of its
	// snapshot and the latest price date it reported.
	Source       string
	SyncedAt     time.Time
	SnapshotDate string
}

// Portfolio is the Valuations of every investment Account of a tree, and their totals.
type Portfolio struct {
	Currency, AsOf    string
	Accounts          []Valuation
	Value, Cost, Gain money.Amount
	Return            *string
	Incomplete        int
}

func ratio(gain, cost money.Amount) *string {
	if cost.Minor() <= 0 {
		return nil
	}
	r := decimal.NewFromInt(gain.Minor()).Div(decimal.NewFromInt(cost.Minor())).Round(4).String()
	return &r
}

// holdingsAt are the Holdings of an Account on asOf: the stored Positions when asOf is not in the past, else
// the Operations up to asOf replayed.
func (s *Service) holdingsAt(ctx context.Context, l store.Ledger, accountID, asOf string) ([]Holding, error) {
	// the Connector's snapshot decides from the day the feed began (what it reports is the best known holdings
	// since); before that, and for any other Account, Operations do
	if f, err := l.Feed(ctx, accountID); err == nil {
		if asOf >= f.FedSince {
			return storedHoldings(ctx, l, accountID)
		}
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	} else if asOf >= s.utcToday() { // (a tree still on the day before replays its Operations: same Holdings)
		return storedHoldings(ctx, l, accountID)
	}
	rows, err := l.Operations(ctx, store.OperationFilter{AccountIDs: []string{accountID}, To: asOf})
	if err != nil {
		return nil, err
	}
	ops := make([]Operation, len(rows))
	for i, r := range rows {
		ops[i] = operationOf(r)
	}
	return Replay(ops)
}

// storedHoldings are the stored Positions of an Account.
func storedHoldings(ctx context.Context, l store.Ledger, accountID string) ([]Holding, error) {
	rows, err := l.Positions(ctx, accountID)
	out := make([]Holding, 0, len(rows))
	for _, r := range rows {
		q, qerr := decimal.NewFromString(r.Quantity)
		basis, berr := money.New(r.CostBasisMinor, r.Currency)
		real, rerr := money.New(r.RealizedMinor, r.Currency)
		if qerr != nil || berr != nil || rerr != nil {
			return nil, fmt.Errorf("stored position %s/%s is corrupt", r.AccountID, r.SecurityID)
		}
		out = append(out, Holding{SecurityID: r.SecurityID, Quantity: q, CostBasis: basis, Realized: real, CostUnknown: r.CostUnknown})
	}
	return out, err
}

func (s *Service) valueAccount(ctx context.Context, l store.Ledger, conv *converter, hist *history, a acct, asOf string) (Valuation, error) {
	v := Valuation{AccountID: a.ID, AccountName: a.Name, Currency: conv.ref, AsOf: asOf, Positions: []PositionValue{},
		Value: zero(conv.ref), Cost: zero(conv.ref), Gain: zero(conv.ref)}
	var hs []Holding
	var err error
	v.Source = PositionsFromOperations
	var fd store.FeedRow
	if hist != nil {
		fd = hist.feeds[a.ID]
	} else if f, ferr := l.Feed(ctx, a.ID); ferr == nil {
		fd = f
	}
	if fd.AccountID != "" {
		v.Source, v.SyncedAt, v.SnapshotDate = PositionsFromConnector, time.Unix(fd.SyncedAt, 0).UTC(), fd.AsOf
	}
	if hist != nil {
		hs, err = hist.holdings(a.ID, asOf)
	} else {
		hs, err = s.holdingsAt(ctx, l, a.ID, asOf)
	}
	if err != nil {
		return v, err
	}
	return s.valueHoldings(ctx, l, conv, hist, a, asOf, v, hs)
}

// valueHoldings adds what hs are worth on asOf to v.
func (s *Service) valueHoldings(ctx context.Context, l store.Ledger, conv *converter, hist *history, a acct, asOf string, v Valuation, hs []Holding) (Valuation, error) {
	var err error
	for _, hd := range hs {
		if hd.Quantity.IsZero() { // closed; a negative one is an overdrawn cash balance, a liability
			continue
		}
		var sec store.SecurityRow
		if hist != nil {
			sec, err = hist.security(ctx, hd.SecurityID)
		} else {
			sec, err = l.Security(ctx, hd.SecurityID)
		}
		if err != nil {
			return v, err
		}
		var price Price
		var ok bool
		if hist != nil {
			price, ok, err = hist.price(ctx, sec, a.ID, asOf)
		} else {
			price, ok, err = priceOn(ctx, l, sec, []string{a.ID}, asOf)
		}
		if err == nil {
			err = costInHeld(ctx, l, conv, &hd, sec, price, asOf)
		}
		if err != nil {
			return v, err
		}
		pv := PositionValue{Security: securityOf(sec), Quantity: hd.Quantity.String(), CostBasis: hd.CostBasis, Realized: hd.Realized,
			CostUnknown: hd.CostUnknown}
		if !ok {
			v.Incomplete++
			v.Positions = append(v.Positions, pv)
			continue
		}
		pd, err := decimal.NewFromString(price.Price)
		if err != nil {
			return v, fmt.Errorf("stored price of %s is corrupt", sec.Symbol)
		}
		gross := hd.Quantity.Mul(pd)
		val, err := amountOf(gross, sec.Currency)
		if err != nil && !errors.Is(err, money.ErrOverflow) {
			return v, err
		}
		if err != nil || tooLarge(val.Minor()) || tooLarge(hd.CostBasis.Minor()) { // recorded before the limits: one line must not fail the rest
			v.Incomplete++
			v.Positions = append(v.Positions, pv)
			continue
		}
		pv.Price, pv.Value = &price, &val
		if hist == nil {
			if err := dayChange(ctx, l, &pv, sec, hd.Quantity, pd, price); err != nil {
				return v, err
			}
		}
		// a Connector's cash counts in the value only: it costs what it is worth, so it says nothing of performance
		noCost := hd.CostUnknown || (sec.Kind == KindCash && v.Source == PositionsFromConnector)
		if !noCost {
			gain, err := val.Sub(hd.CostBasis)
			if err != nil {
				return v, err
			}
			pv.Gain, pv.Return = &gain, ratio(gain, hd.CostBasis)
		}
		rate, ok, err := conv.rate(sec.Currency, asOf)
		if err != nil {
			return v, err
		}
		if !ok {
			v.Incomplete++
			v.Positions = append(v.Positions, pv)
			continue
		}
		valRef, err := amountOf(gross.Mul(rate), conv.ref)
		costRef, cerr := hd.CostBasis.Convert(rate, conv.ref)
		if err = errors.Join(err, cerr); err != nil && !errors.Is(err, money.ErrOverflow) {
			return v, err
		}
		if err != nil || tooLarge(valRef.Minor()) || tooLarge(costRef.Minor()) || !plus(&v.Value, valRef) {
			v.Incomplete++
			v.Positions = append(v.Positions, pv)
			continue
		}
		pv.ValueRef = &valRef
		if !noCost { // a position with no known cost (or Connector cash) adds to the value, never to the cost or the gain
			gainRef, err := valRef.Sub(costRef)
			if err != nil {
				return v, wrapMoney(err)
			}
			pv.GainRef = &gainRef
			if v.Cost, err = v.Cost.Add(costRef); err != nil {
				return v, wrapMoney(err)
			}
			if v.Gain, err = v.Gain.Add(gainRef); err != nil {
				return v, wrapMoney(err)
			}
		}
		v.Positions = append(v.Positions, pv)
	}
	v.Return = ratio(v.Gain, v.Cost)
	if v.Value.Minor() > 0 {
		total := decimal.NewFromInt(v.Value.Minor())
		for i := range v.Positions {
			if r := v.Positions[i].ValueRef; r != nil {
				w := decimal.NewFromInt(r.Minor()).Div(total).Round(4).String()
				v.Positions[i].Weight = &w
			}
		}
	}
	return v, nil
}

// costInHeld brings a cost that is in the currency the Security trades in (see mislabelled) into the Security's own, at the
// rate its Price was converted with: the return is then the one in the trading currency. With no rate the cost is unknown.
func costInHeld(ctx context.Context, l store.Ledger, conv *converter, hd *Holding, sec store.SecurityRow, price Price, asOf string) error {
	from := hd.CostBasis.Currency().Code()
	if from == sec.Currency {
		return nil
	}
	hd.Realized = zero(sec.Currency) // a Connector reports none
	p, perr := decimal.NewFromString(price.Price)
	t, terr := decimal.NewFromString(price.TradingPrice)
	var rate decimal.Decimal
	ok := from == sec.TradingCurrency && perr == nil && terr == nil && t.IsPositive()
	if ok {
		rate = p.Div(t)
	} else {
		var err error
		if rate, ok, err = newConverter(ctx, l, conv.hh, sec.Currency, conv.today).rate(from, asOf); err != nil {
			return err
		}
	}
	if ok {
		cost, err := hd.CostBasis.Convert(rate, sec.Currency)
		if err == nil {
			hd.CostBasis = cost
			return nil
		}
		if !errors.Is(err, money.ErrOverflow) {
			return err
		}
	}
	hd.CostBasis, hd.CostUnknown = zero(sec.Currency), true
	return nil
}

// dayChange fills the change of a Position since the previous provider or Connector Price (nothing for a Price
// that comes from an Operation or for cash).
func dayChange(ctx context.Context, l store.Ledger, pv *PositionValue, sec store.SecurityRow, qty, pd decimal.Decimal, price Price) error {
	if price.Source == SourceOperation || price.Source == SourceCash || sec.Kind == KindCash {
		return nil
	}
	prev, err := l.PriceBefore(ctx, sec.ID, price.Date)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	pp, err := decimal.NewFromString(prev.Price)
	if err != nil || !pp.IsPositive() {
		return nil
	}
	chg, err := amountOf(qty.Mul(pd.Sub(pp)), sec.Currency)
	if errors.Is(err, money.ErrOverflow) || (err == nil && tooLarge(chg.Minor())) {
		return nil
	}
	if err != nil {
		return err
	}
	r := pd.Sub(pp).Div(pp).Round(4).String()
	pv.PrevPrice, pv.DayChange, pv.DayChangeRatio = &Price{Date: prev.Date, Price: prev.Price, Source: prev.Source, TradingPrice: prev.TradingPrice}, &chg, &r
	return nil
}

// valueDate is asOf capped to the tree's today, which "" stands for.
func (t tree) valueDate(asOf string) (string, error) {
	if asOf == "" {
		return t.today, nil
	}
	if !validDate(asOf) {
		return "", invalid("date: YYYY-MM-DD")
	}
	if asOf > t.today {
		return t.today, nil
	}
	return asOf, nil
}

// AccountPortfolio values the Positions of one investment Account the actor can see on asOf ("" = today).
// currency is the Reference currency: a joint Account's Household's (a different one is refused); for a
// personal Account optional (see Portfolio).
func (s *Service) AccountPortfolio(ctx context.Context, actor, accountID, asOf, currency string) (Valuation, error) {
	a, err := s.investmentAccount(ctx, actor, accountID)
	if err != nil {
		return Valuation{}, err
	}
	t, err := s.treeOf(ctx, actor, a.HouseholdID, currency)
	if err != nil {
		return Valuation{}, err
	}
	if asOf, err = t.valueDate(asOf); err != nil {
		return Valuation{}, err
	}
	l := s.st.LedgerRead()
	return s.valueAccount(ctx, l, newConverter(ctx, l, t.householdID, t.currency, t.today), nil, a, asOf)
}

// Portfolio values every investment Account of a tree on asOf: the actor's personal Accounts (householdID ""),
// or the joint Accounts of one of their Households. The personal Reference currency is currency, else that of
// the User's first Household (by name), else CAD.
func (s *Service) Portfolio(ctx context.Context, actor, householdID, asOf, currency string) (Portfolio, error) {
	t, err := s.treeOf(ctx, actor, householdID, currency)
	if err != nil {
		return Portfolio{}, err
	}
	if asOf, err = t.valueDate(asOf); err != nil {
		return Portfolio{}, err
	}
	return s.portfolioOf(ctx, s.st.LedgerRead(), t, asOf)
}

func (s *Service) portfolioOf(ctx context.Context, l store.Ledger, t tree, asOf string) (Portfolio, error) {
	conv := newConverter(ctx, l, t.householdID, t.currency, t.today)
	p := Portfolio{Currency: t.currency, AsOf: asOf, Accounts: []Valuation{}, Value: zero(t.currency), Cost: zero(t.currency), Gain: zero(t.currency)}
	for _, a := range t.accounts {
		if a.Type != string(ledger.Investment) {
			continue
		}
		v, err := s.valueAccount(ctx, l, conv, nil, a, asOf)
		if err != nil {
			return p, err
		}
		p.Accounts = append(p.Accounts, v)
		p.Incomplete += v.Incomplete
		if !plus(&p.Value, v.Value) || !plus(&p.Cost, v.Cost) || !plus(&p.Gain, v.Gain) {
			return p, errTooLarge // thousands of Positions at the limit: never a single Account
		}
	}
	p.Return = ratio(p.Gain, p.Cost)
	return p, nil
}

// AccountValue is what an investment Account is worth in its own currency: its valued Positions, partial when a
// Price or an exchange rate is missing (Incomplete).
type AccountValue struct {
	Value      money.Amount
	Incomplete bool
}

// AccountValues values, on today, the investment Accounts among accounts (already loaded, hence visible to the
// actor) that have a buy, sale or split (the Net worth rule: anything else keeps its ledger balance, and a fully
// sold Account is worth zero). The Operations are read once, the converters shared by Household and currency.
func (s *Service) AccountValues(ctx context.Context, accounts []ledger.Account) (map[string]AccountValue, error) {
	var ids []string
	for _, a := range accounts {
		if a.Type == ledger.Investment {
			ids = append(ids, a.ID)
		}
	}
	out := map[string]AccountValue{}
	if len(ids) == 0 {
		return out, nil
	}
	l := s.st.LedgerRead()
	// the Accounts may be in several time zones: the Operations are read up to the latest day, each Account then
	// valued on its own
	days, latest := map[string]string{}, ""
	for _, a := range accounts {
		k := a.OwnerUserID + "/" + a.HouseholdID
		if days[k] == "" {
			d, err := s.todayOf(ctx, a.OwnerUserID, a.HouseholdID)
			if err != nil {
				return nil, err
			}
			days[k] = d
		}
		latest = max(latest, days[k])
	}
	hist, err := newHistory(ctx, l, ids, latest, latest)
	if err != nil {
		return nil, err
	}
	convs := map[[2]string]*converter{}
	for _, a := range accounts {
		today := days[a.OwnerUserID+"/"+a.HouseholdID]
		if a.Type != ledger.Investment || !hist.traded(a.ID, today) {
			continue
		}
		k := [2]string{a.HouseholdID, a.Currency()}
		conv := convs[k]
		if conv == nil {
			conv = newConverter(ctx, l, a.HouseholdID, a.Currency(), today)
			convs[k] = conv
		}
		v, err := s.valueAccount(ctx, l, conv, hist, acct{ID: a.ID, Name: a.Name, Type: string(a.Type), Currency: a.Currency(),
			HouseholdID: a.HouseholdID, OwnerUserID: a.OwnerUserID, Archived: a.Archived}, today)
		if err != nil {
			return nil, err
		}
		out[a.ID] = AccountValue{Value: v.Value, Incomplete: v.Incomplete > 0}
	}
	return out, nil
}
