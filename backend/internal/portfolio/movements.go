package portfolio

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/Rombond/budgestify/backend/internal/connector"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Movements reported by a Connector (ADR 0027). They are kept as Operations with an external id: listed, never changed by
// hand, and never counted for Positions, which come from the Holdings snapshot. They tell the past of those Positions: undone
// one by one from today's, they give what was held, and what it had cost, back to the first day they are all known.

// ApplyMovements replaces what a Connector reported on accountID by ms, everything it tells now. What is older than the
// first of ms is kept: an institution forgets the oldest ones. An Account the connection does not feed is left alone.
func (s *Service) ApplyMovements(ctx context.Context, actor, connectionID, accountID string, ms []connector.Movement) error {
	a, err := s.writableAccount(ctx, actor, accountID)
	if err != nil || len(ms) == 0 {
		return err
	}
	today, err := s.todayOf(ctx, a.OwnerUserID, a.HouseholdID)
	if err != nil {
		return err
	}
	ms = slices.Clone(ms)
	slices.SortStableFunc(ms, func(x, y connector.Movement) int {
		if x.Date != y.Date {
			if x.Date < y.Date {
				return -1
			}
			return 1
		}
		return dayRank(OpKind(x.Kind)) - dayRank(OpKind(y.Kind))
	})
	now := s.now().Unix()
	return s.st.LedgerWrite(ctx, func(l store.Ledger) error {
		feed, err := l.Feed(ctx, a.ID)
		if errors.Is(err, store.ErrNotFound) || (err == nil && feed.ConnectionID != connectionID) {
			return nil
		} else if err != nil {
			return err
		}
		held, err := s.reportedSecurities(ctx, l, a.ID)
		if err != nil {
			return err
		}
		fxs := map[string]*converter{}
		hh := a.HouseholdID
		traded := map[string]string{} // by symbol, the currency the figures of its last trade were in
		first, gap := "", ""
		keep := map[string]bool{}
		var rows []store.OperationRow
		for _, m := range ms {
			if m.ID == "" || !validDate(m.Date) || m.Date > today {
				continue
			}
			row, usable, err := s.movementRow(ctx, l, a, actor, m, held, traded, now, func(ref string) *converter {
				if fxs[ref] == nil {
					fxs[ref] = newConverter(ctx, l, hh, ref, today)
				}
				return fxs[ref]
			})
			if err != nil {
				return err
			}
			if first == "" {
				first = m.Date
			}
			if !usable {
				if movesPositions(OpKind(m.Kind)) || m.Kind == connector.MovementOther {
					gap = m.Date // what was held before it cannot be told
				}
				continue
			}
			keep[m.ID] = true
			rows = append(rows, row)
		}
		if first == "" {
			return nil
		}
		if err := l.DeleteReportedOperations(ctx, a.ID, first, keep); err != nil {
			return err
		}
		for _, r := range rows {
			if dup, err := l.HasExternalOperation(ctx, a.ID, r.ExternalID); err != nil {
				return err
			} else if dup {
				continue
			}
			if err := l.InsertOperation(ctx, r); err != nil {
				return err
			}
		}
		from := first
		if feed.KnownFrom != "" && feed.KnownFrom < from {
			from = feed.KnownFrom
		}
		if gap != "" {
			d, _ := time.Parse(time.DateOnly, gap)
			from = max(from, d.AddDate(0, 0, 1).Format(time.DateOnly))
		}
		return l.SetFeedKnownFrom(ctx, a.ID, from)
	})
}

// reportedSecurities are the Securities an Account holds or had movements of, by symbol.
func (s *Service) reportedSecurities(ctx context.Context, l store.Ledger, accountID string) (map[string]store.SecurityRow, error) {
	out := map[string]store.SecurityRow{}
	add := func(id string) error {
		sec, err := l.Security(ctx, id)
		if err == nil {
			out[sec.Symbol] = sec
		}
		return err
	}
	ops, err := l.Operations(ctx, store.OperationFilter{AccountIDs: []string{accountID}, WithReported: true})
	if err != nil {
		return nil, err
	}
	for _, o := range ops {
		if o.SecurityID != "" && o.ExternalID != "" {
			if err := add(o.SecurityID); err != nil {
				return nil, err
			}
		}
	}
	ps, err := l.Positions(ctx, accountID) // last: what is held now wins
	if err != nil {
		return nil, err
	}
	for _, p := range ps {
		if err := add(p.SecurityID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// movementRow is the Operation to store for a movement; false for one that cannot be read or says nothing of a Security.
func (s *Service) movementRow(ctx context.Context, l store.Ledger, a acct, actor string, m connector.Movement, held map[string]store.SecurityRow,
	traded map[string]string, now int64, to func(ref string) *converter) (store.OperationRow, bool, error) {
	row := store.OperationRow{ID: newID(), AccountID: a.ID, Kind: m.Kind, Date: m.Date, ExternalID: m.ID, CreatedBy: actor, CreatedAt: now, UpdatedAt: now}
	cur, cerr := money.ParseCurrency(m.Currency)
	if !opKinds[OpKind(m.Kind)] || cerr != nil || len(m.ID) > 191 {
		return row, false, nil
	}
	trade := m.Kind == connector.MovementBuy || m.Kind == connector.MovementSell
	m.Security.Currency = cur.Code()
	sym := ""
	if m.Security.Ticker+m.Security.ISIN+m.Security.CUSIP != "" {
		sym = holdingSymbol(m.Security)
	}
	var amount, fees, price, qty decimal.Decimal
	for _, f := range []struct {
		text string
		into *decimal.Decimal
		need bool
	}{{m.Amount, &amount, true}, {m.Fees, &fees, false}, {m.Price, &price, trade}, {m.Quantity, &qty, trade}} {
		if f.text == "" && !f.need {
			continue
		}
		d, err := decimal.NewFromString(f.text)
		if err != nil || d.IsNegative() || d.GreaterThanOrEqual(maxMagnitude) || (f.need && f.into != &price && !d.IsPositive()) {
			return row, false, nil
		}
		*f.into = d
	}
	if sym == "" {
		if trade || m.Kind == connector.MovementDividend {
			return row, false, nil
		}
		row.Currency = cur.Code()
	} else {
		if securityKind(m.Security.Type, m.Security.Cash) == KindCash && trade {
			return row, false, nil
		}
		sec, ok := held[sym]
		if !ok {
			var err error
			if sec, err = reported(ctx, l, a, actor, store.SecurityRow{Symbol: sym, Name: nameOr(m.Security.Name, sym), Currency: cur.Code(),
				Kind: securityKind(m.Security.Type, m.Security.Cash), ISIN: validID(m.Security.ISIN, 12), CUSIP: validID(m.Security.CUSIP, 9)}, now); err != nil {
				return row, false, err
			}
			held[sym] = sec
		}
		row.SecurityID, row.Currency = sec.ID, sec.Currency
		in, err := figuresIn(ctx, l, sec, m, cur.Code(), traded[sym])
		if err != nil {
			return row, false, err
		}
		if trade {
			traded[sym] = in
		}
		rate, ok, err := to(sec.Currency).rate(in, m.Date)
		if err != nil || !ok {
			return row, false, err
		}
		amount, fees, price = amount.Mul(rate), fees.Mul(rate), price.Mul(rate)
	}
	switch m.Kind { // the amount of an Operation leaves its fees out
	case connector.MovementBuy:
		amount = amount.Sub(fees)
	case connector.MovementSell:
		amount = amount.Add(fees)
	}
	am, aerr := roundMinor(amount, row.Currency)
	fm, ferr := roundMinor(fees, row.Currency)
	if aerr != nil || ferr != nil || am < 0 || tooLarge(am) || tooLarge(fm) {
		return row, false, nil
	}
	if !trade && am == 0 {
		return row, false, nil
	}
	row.AmountMinor, row.FeesMinor = am, fm
	if trade {
		if qty = qty.Round(maxDecimals); qty.IsZero() {
			return row, false, nil
		}
		row.Quantity, row.Price = qty.String(), price.Round(maxDecimals).String()
	}
	return row, true, nil
}

// figuresIn is the currency the figures of a movement are really in. For a Security quoted in another currency than the
// bank's (ADR 0019) the label cannot be trusted: a trade's price tells, by the Price it is nearest to, and the other
// movements follow the trade before them.
func figuresIn(ctx context.Context, l store.Ledger, sec store.SecurityRow, m connector.Movement, label, lastTrade string) (string, error) {
	if sec.TradingCurrency == "" || (label != sec.Currency && label != sec.TradingCurrency) {
		return label, nil
	}
	if m.Price == "" {
		if lastTrade != "" {
			return lastTrade, nil
		}
		return label, nil
	}
	known, err := l.PriceOnOrBefore(ctx, sec.ID, m.Date)
	if errors.Is(err, store.ErrNotFound) || (err == nil && known.TradingPrice == "") {
		return label, nil
	} else if err != nil {
		return "", err
	}
	if mislabelled(m.Price, known.Price, known.TradingPrice) {
		return sec.TradingCurrency, nil
	}
	return sec.Currency, nil
}

func upper(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

func nameOr(name, symbol string) string {
	if r := []rune(name); len(r) > 200 {
		name = string(r[:200])
	}
	if name == "" {
		return symbol
	}
	return name
}

// valueRewound values what a fed Account held at the end of a past day; false when that cannot be told in full.
func (s *Service) valueRewound(ctx context.Context, l store.Ledger, conv *converter, hist *history, a acct, date string) (Valuation, bool, error) {
	v := Valuation{AccountID: a.ID, AccountName: a.Name, Currency: conv.ref, AsOf: date, Source: PositionsFromConnector,
		Value: zero(conv.ref), Cost: zero(conv.ref), Gain: zero(conv.ref)}
	f, fed := hist.feeds[a.ID]
	if !fed || f.KnownFrom == "" || date < f.KnownFrom {
		return v, false, nil
	}
	if err := hist.loadReported(ctx, a.ID); err != nil {
		return v, false, err
	}
	hs, ok, err := rewind(hist.stored[a.ID], hist.reported[a.ID], date, func(m money.Amount, to, day string) (money.Amount, bool, error) {
		return newConverter(ctx, l, conv.hh, to, conv.today).convert(m, day)
	})
	if err != nil || !ok {
		return v, false, err
	}
	kept := hs[:0]
	for _, h := range hs { // the cash of a past day is not known, and says nothing of the gain
		sec, err := hist.security(ctx, h.SecurityID)
		if err != nil {
			return v, false, err
		}
		if sec.Kind != KindCash {
			kept = append(kept, h)
		}
	}
	v, err = s.valueHoldings(ctx, l, conv, hist, a, date, v, kept)
	return v, err == nil && v.Incomplete == 0, err
}

// rewind is what was held at the end of a day, from what is held now and every Operation since: they are undone, the last one
// first. False when they do not add up, or when something was sold out since, whose cost is gone.
func rewind(now []Holding, ops []Operation, date string, convert func(m money.Amount, to, day string) (money.Amount, bool, error)) ([]Holding, bool, error) {
	by := map[string]*Holding{}
	out := slices.Clone(now)
	for i := range out {
		by[out[i].SecurityID] = &out[i]
	}
	ops = slices.Clone(ops)
	slices.SortStableFunc(ops, func(x, y Operation) int { // the reverse of Replay's order
		if x.Date != y.Date {
			if x.Date > y.Date {
				return -1
			}
			return 1
		}
		return dayRank(y.Kind) - dayRank(x.Kind)
	})
	for _, o := range ops {
		if o.Date <= date {
			break
		}
		if !movesPositions(o.Kind) {
			continue
		}
		h := by[o.SecurityID]
		q, err := decimal.NewFromString(o.Quantity)
		if h == nil || err != nil || !q.IsPositive() || !h.Quantity.IsPositive() {
			return nil, false, nil
		}
		basis := h.CostBasis.Minor()
		switch o.Kind {
		case Buy:
			paid, err := o.Amount.Add(o.Fees)
			if err != nil {
				return nil, false, wrapMoney(err)
			}
			paid, ok, err := convert(paid, h.CostBasis.Currency().Code(), o.Date)
			if err != nil || !ok {
				return nil, false, err
			}
			h.Quantity = h.Quantity.Sub(q)
			basis -= paid.Minor()
			if h.Quantity.IsZero() {
				basis = 0 // what is left is rounding
			}
		case Sell: // a sale took its share of the cost: the rest cost as much a unit before
			before := h.Quantity.Add(q)
			basis = decimal.NewFromInt(basis).Mul(before).Div(h.Quantity).RoundBank(0).IntPart()
			h.Quantity = before
		case Split:
			h.Quantity = h.Quantity.Div(q).Round(maxDecimals)
		}
		if h.CostUnknown {
			basis = 0
		}
		if h.Quantity.IsNegative() || basis < 0 || tooLarge(basis) {
			return nil, false, nil
		}
		if h.CostBasis, err = money.New(basis, h.CostBasis.Currency().Code()); err != nil {
			return nil, false, err
		}
	}
	return out, true, nil
}

// loadReported reads once the Operations a Connector reported on an Account.
func (h *history) loadReported(ctx context.Context, accountID string) error {
	if _, ok := h.reported[accountID]; ok {
		return nil
	}
	rows, err := h.l.Operations(ctx, store.OperationFilter{AccountIDs: []string{accountID}, WithReported: true})
	if err != nil {
		return err
	}
	ops := []Operation{}
	for _, r := range rows {
		if r.ExternalID != "" {
			ops = append(ops, operationOf(r))
		}
	}
	if h.reported == nil {
		h.reported = map[string][]Operation{}
	}
	h.reported[accountID] = ops
	return nil
}
