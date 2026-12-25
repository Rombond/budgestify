package portfolio

import (
	"context"
	"time"

	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// MaxGainPoints bounds a gain history: over a longer period its days are spaced out evenly.
const MaxGainPoints = 120

// GainPoint is what the Positions of a tree, or of one Account, were worth, had cost and had gained on a day.
type GainPoint struct {
	Date              string
	Value, Cost, Gain money.Amount
	Return            *string
}

// GainHistory is the unrealized gain of a tree's investment Accounts (or of accountID alone) from from ("" = as far back as
// it is known) to today, oldest first (ADR 0026). Operations are replayed at the Prices of each day. An Account fed by a
// Connector takes what was stored that day, else its Positions of today with the movements since undone (ADR 0027). A day on which any Account cannot be
// told in full has no point: a partial sum would draw a loss that never was.
func (s *Service) GainHistory(ctx context.Context, actor, householdID, accountID, from, currency string) ([]GainPoint, error) {
	var only *acct
	if accountID != "" {
		a, err := s.investmentAccount(ctx, actor, accountID)
		if err != nil {
			return nil, err
		}
		only, householdID = &a, a.HouseholdID
	}
	t, err := s.treeOf(ctx, actor, householdID, currency)
	if err != nil {
		return nil, err
	}
	if from != "" && (!validDate(from) || from > t.today) {
		return nil, invalid("from: a date YYYY-MM-DD not after today")
	}
	accounts := t.investments()
	if only != nil {
		accounts = []acct{*only}
	}
	l := s.st.LedgerRead()
	hist, err := newHistory(ctx, l, ids(accounts), t.today, t.today)
	if err != nil {
		return nil, err
	}
	if err := hist.loadKnown(ctx, ids(accounts)); err != nil {
		return nil, err
	}
	out := []GainPoint{}
	first := hist.firstDay(accounts)
	if first == "" {
		return out, nil
	}
	conv := newConverter(ctx, l, t.householdID, t.currency, t.today)
	for _, d := range spacedDays(max(from, first), t.today) {
		p, ok, err := s.gainOn(ctx, l, conv, hist, accounts, d, t.today)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, p)
		}
	}
	return out, nil
}

// gainOn sums the Accounts on a day; false when one of them is not known in full, or when none held anything yet.
func (s *Service) gainOn(ctx context.Context, l store.Ledger, conv *converter, hist *history, accounts []acct, date, today string) (GainPoint, bool, error) {
	p := GainPoint{Date: date, Value: zero(conv.ref), Cost: zero(conv.ref), Gain: zero(conv.ref)}
	held := false
	for _, a := range accounts {
		var value, cost, gain money.Amount
		day, stored := hist.knownDay(a.ID, date)
		switch f, fed := hist.feeds[a.ID]; {
		case date < today && stored:
			g, ok := hist.gains[[2]string{a.ID, day}]
			if !ok {
				v, ok, err := s.valueRewound(ctx, l, conv, hist, a, date)
				if err != nil || !ok {
					return p, false, err
				}
				value, cost, gain = v.Value, v.Cost, v.Gain
				break
			}
			known, _ := hist.known(a.ID, day)
			for _, c := range []struct {
				from money.Amount
				into *money.Amount
			}{{known, &value}, {g.cost, &cost}, {g.gain, &gain}} {
				var err error
				if *c.into, ok, err = conv.convert(c.from, date); err != nil || !ok {
					return p, false, err
				}
			}
		case date < today && fed && (date >= f.FedSince || (f.KnownFrom != "" && !hist.traded(a.ID, date))):
			v, ok, err := s.valueRewound(ctx, l, conv, hist, a, date)
			if err != nil || !ok {
				return p, false, err
			}
			value, cost, gain = v.Value, v.Cost, v.Gain
		case !hist.traded(a.ID, date):
			continue
		default:
			v, err := s.valueAccount(ctx, l, conv, hist, a, date)
			if err != nil || v.Incomplete > 0 {
				return p, false, err
			}
			value, cost, gain = v.Value, v.Cost, v.Gain
		}
		if !plus(&p.Value, value) || !plus(&p.Cost, cost) || !plus(&p.Gain, gain) {
			return p, false, errTooLarge
		}
		held = true
	}
	p.Return = ratio(p.Gain, p.Cost)
	return p, held, nil
}

// firstDay is the first day anything is known of the gain of Accounts: an Operation, a stored gain, or today for a feed.
func (h *history) firstDay(accounts []acct) string {
	first := ""
	earlier := func(d string) {
		if first == "" || d < first {
			first = d
		}
	}
	for _, a := range accounts {
		if ops := h.ops[a.ID]; len(ops) > 0 {
			earlier(ops[0].Date)
		}
		for _, d := range h.dates[a.ID] {
			if _, ok := h.gains[[2]string{a.ID, d}]; ok {
				earlier(d)
				break
			}
		}
		if f, fed := h.feeds[a.ID]; fed {
			earlier(h.today)
			if f.KnownFrom != "" {
				earlier(f.KnownFrom)
			}
		}
	}
	if first > h.today {
		return ""
	}
	return first
}

// spacedDays are at most MaxGainPoints days from..to, evenly spaced and always ending with to.
func spacedDays(from, to string) []string {
	start, _ := time.Parse(time.DateOnly, from)
	end, _ := time.Parse(time.DateOnly, to)
	days := int(end.Sub(start) / (24 * time.Hour))
	step := days/MaxGainPoints + 1
	var out []string
	for back := days / step * step; back >= 0; back -= step {
		out = append(out, end.AddDate(0, 0, -back).Format(time.DateOnly))
	}
	return out
}

// investments are the investment Accounts of a tree.
func (t tree) investments() []acct {
	var out []acct
	for _, a := range t.accounts {
		if a.Type == string(ledger.Investment) {
			out = append(out, a)
		}
	}
	return out
}
