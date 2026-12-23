// Package reports computes the Household's reports over a range of months: Spending by category, Planned vs
// actual, Savings per Member and Savings rate (ADR 0015). Pure: no DB, no HTTP. The caller (the ledger) decides
// which lines the viewer may see and hands them in; this package converts them into the Reference currency,
// leaves Transfers out, applies the Spending rule, rolls categories up and attributes Shared lines to Members.
//
// Net worth lives in internal/portfolio (ADR 0014), not here. Investment performance reports may later extend
// this package as further functions over the same Input and Converter; none exists.
package reports

import (
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/Rombond/budgestify/backend/internal/money"
)

// MaxMonths is the longest range a report covers.
const MaxMonths = 60

// Errors.
var (
	ErrInvalid  = errors.New("reports: invalid input")
	errOverflow = fmt.Errorf("%w: amount overflow", ErrInvalid)
)

// Kind is what a category holds.
type Kind string

// Category kinds.
const (
	Expense Kind = "expense"
	Income  Kind = "income"
)

// Category is a node of the category tree; Parent "" marks a root.
type Category struct {
	ID, Parent string
	Kind       Kind
}

// Line is one Transaction the viewer may see.
//
// A Shared line (Personal false) belongs to the Household: it counts in the Household's numbers and, through
// Weights, in its Members'. Weights say how the line divides between Members (positive, any unit, typically the
// split shares in the line's own currency); a Shared line without Weights counts for the Household only and is
// listed as unattributed. A Personal line is the viewer's own private line: it counts for the viewer only, never
// in the Household's numbers.
type Line struct {
	ID         string
	Date       string // YYYY-MM-DD
	CategoryID string // "" when uncategorised
	Amount     money.Amount
	Transfer   bool
	Personal   bool
	Charged    bool // a Personal charge on a joint Account: its Member's (Weights), never the Household's
	Weights    map[string]int64
}

// Converter converts an amount into the Reference currency at the rate of a date; ok is false when no rate
// exists.
type Converter func(a money.Amount, date string) (out money.Amount, ok bool, err error)

// Member is a person lines are attributed to. Keep makes the Member appear even with nothing attributed.
type Member struct {
	ID, Name string
	Keep     bool
}

// Input is what every report works from. From and To are months (YYYY-MM), inclusive.
type Input struct {
	Currency   string // the Reference currency
	From, To   string
	Categories []Category
	Lines      []Line
	Convert    Converter // nil: every line must already be in Currency
	Members    []Member
	Viewer     string // the Member whose Personal lines are given
}

// Skipped is spending, income or a planned amount with no rate to convert it, counted nowhere. Amount is the
// signed net in its own currency (for a planned amount, positive).
type Skipped struct {
	Month      string
	CategoryID string
	Planned    bool
	Amount     money.Amount
}

// cell accumulates the lines of one category in one month: net, and the sums of inflows and outflows apart
// (uncategorised lines count each direction gross).
type cell struct{ sum, in, out int64 }

type cellKey struct{ month, cat string }

type cells map[cellKey]*cell

func (c cells) add(month, cat string, minor int64) error {
	k := cellKey{month, cat}
	e := c[k]
	if e == nil {
		e = &cell{}
		c[k] = e
	}
	var err error
	if e.sum, err = addMinor(e.sum, minor); err != nil {
		return err
	}
	if minor > 0 {
		e.in, err = addMinor(e.in, minor)
	} else {
		e.out, err = addMinor(e.out, -minor)
	}
	return err
}

func addMinor(a, b int64) (int64, error) {
	s := a + b
	if (b > 0 && s < a) || (b < 0 && s > a) {
		return 0, errOverflow
	}
	return s, nil
}

// prepared is an Input after validation, conversion and attribution.
type prepared struct {
	in      Input
	months  []string
	kind    map[string]Kind   // known categories
	parent  map[string]string // known categories
	ccy     money.Currency
	house   cells              // Shared lines
	shared  map[string]cells   // Shared lines' share of each Member
	own     cells              // the viewer's Personal lines
	given   map[string]bool    // Members with something attributed
	skipped map[skipKey]int64  // net in the line's own currency
	skipCcy map[skipKey]string // currency of a skipped key
	unattr  map[string]bool    // Shared lines counted for the Household only
}

type skipKey struct {
	month, cat, ccy string
	planned         bool
}

// Months lists the months from..to inclusive.
func Months(from, to string) ([]string, error) {
	f, err := time.Parse("2006-01", from)
	if err != nil {
		return nil, fmt.Errorf("%w: from", ErrInvalid)
	}
	t, err := time.Parse("2006-01", to)
	if err != nil {
		return nil, fmt.Errorf("%w: to", ErrInvalid)
	}
	if t.Before(f) {
		return nil, fmt.Errorf("%w: from is after to", ErrInvalid)
	}
	var out []string
	for m := f; !m.After(t); m = m.AddDate(0, 1, 0) {
		out = append(out, m.Format("2006-01"))
		if len(out) > MaxMonths {
			return nil, fmt.Errorf("%w: more than %d months", ErrInvalid, MaxMonths)
		}
	}
	return out, nil
}

// lastDay is the last civil date of a month (YYYY-MM).
func lastDay(month string) string {
	t, _ := time.Parse("2006-01", month)
	return t.AddDate(0, 1, -1).Format("2006-01-02")
}

func (in Input) convert(a money.Amount, date string) (money.Amount, bool, error) {
	if a.Currency().Code() == in.Currency {
		return a, true, nil
	}
	if in.Convert == nil {
		return a, false, nil
	}
	out, ok, err := in.Convert(a, date)
	if ok && out.Currency().Code() != in.Currency {
		return a, false, fmt.Errorf("%w: converter returned %s", ErrInvalid, out.Currency().Code())
	}
	return out, ok, err
}

func prepare(in Input) (*prepared, error) {
	months, err := Months(in.From, in.To)
	if err != nil {
		return nil, err
	}
	ccy, err := money.ParseCurrency(in.Currency)
	if err != nil {
		return nil, fmt.Errorf("%w: currency", ErrInvalid)
	}
	p := &prepared{in: in, months: months, ccy: ccy, kind: map[string]Kind{}, parent: map[string]string{},
		house: cells{}, shared: map[string]cells{}, own: cells{}, given: map[string]bool{},
		skipped: map[skipKey]int64{}, skipCcy: map[skipKey]string{}, unattr: map[string]bool{}}
	for _, c := range in.Categories {
		p.kind[c.ID], p.parent[c.ID] = c.Kind, c.Parent
	}
	inRange := map[string]bool{}
	for _, m := range months {
		inRange[m] = true
	}
	for _, l := range in.Lines {
		if l.Transfer || len(l.Date) < 7 || !inRange[l.Date[:7]] || l.Amount.Minor() == 0 {
			continue
		}
		month := l.Date[:7]
		cat := l.CategoryID
		if _, known := p.kind[cat]; !known {
			cat = "" // a category the tree does not know counts as uncategorised
		}
		conv, ok, err := in.convert(l.Amount, l.Date)
		if err != nil {
			return nil, err
		}
		if !ok {
			k := skipKey{month: month, cat: cat, ccy: l.Amount.Currency().Code()}
			if p.skipped[k], err = addMinor(p.skipped[k], l.Amount.Minor()); err != nil {
				return nil, err
			}
			continue
		}
		minor := conv.Minor()
		if l.Personal {
			if err := p.own.add(month, cat, minor); err != nil {
				return nil, err
			}
			continue
		}
		if !l.Charged {
			if err := p.house.add(month, cat, minor); err != nil {
				return nil, err
			}
		}
		if err := p.attribute(l, conv, month, cat); err != nil {
			return nil, err
		}
	}
	return p, nil
}

// attribute divides a Shared line's converted amount between its Members by Weights.
func (p *prepared) attribute(l Line, conv money.Amount, month, cat string) error {
	ids := make([]string, 0, len(l.Weights))
	for id, w := range l.Weights {
		if w > 0 {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		p.unattr[l.ID] = true
		return nil
	}
	sort.Strings(ids)
	ws := make([]int64, len(ids))
	for i, id := range ids {
		ws[i] = l.Weights[id]
	}
	parts, err := money.Split(conv, ws)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	for i, id := range ids {
		if p.shared[id] == nil {
			p.shared[id] = cells{}
		}
		p.given[id] = true
		if err := p.shared[id].add(month, cat, parts[i].Minor()); err != nil {
			return err
		}
	}
	return nil
}

func (p *prepared) money(minor int64) money.Amount {
	a, _ := money.New(minor, p.in.Currency)
	return a
}

// amount is what a cell counts for under the Spending rule: an expense category nets its lines and counts a
// positive spending only (refunds lower it, never below zero); an income category the positive net; uncategorised
// lines count outflows as spending and inflows as income, gross. kind says which.
func (p *prepared) amount(cat string, c *cell) (Kind, int64) {
	if cat == "" {
		// uncategorised: both directions can exist; callers use both()
		return "", 0
	}
	switch p.kind[cat] {
	case Income:
		return Income, max(0, c.sum)
	default:
		return Expense, max(0, -c.sum)
	}
}

// both is the income and the spending a cell counts for.
func (p *prepared) both(cat string, c *cell) (income, expense int64) {
	if cat == "" {
		return c.in, c.out
	}
	k, a := p.amount(cat, c)
	if k == Income {
		return a, 0
	}
	return max(0, c.sum), a // more refunded than spent: money in, as in the Cashflow
}

// skippedList is the skipped amounts, ordered by month, planned, category then currency.
func (p *prepared) skippedList() ([]Skipped, error) {
	keys := make([]skipKey, 0, len(p.skipped))
	for k := range p.skipped {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		switch {
		case a.month != b.month:
			return a.month < b.month
		case a.planned != b.planned:
			return !a.planned
		case a.cat != b.cat:
			return a.cat < b.cat
		}
		return a.ccy < b.ccy
	})
	out := make([]Skipped, 0, len(keys))
	for _, k := range keys {
		a, err := money.New(p.skipped[k], k.ccy)
		if err != nil {
			return nil, err
		}
		out = append(out, Skipped{Month: k.month, CategoryID: k.cat, Planned: k.planned, Amount: a})
	}
	return out, nil
}

func (p *prepared) unattributed() []string {
	out := make([]string, 0, len(p.unattr))
	for id := range p.unattr {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// ancestors lists a category's ancestors, nearest first (guarded against cycles).
func (p *prepared) ancestors(cat string) []string {
	var out []string
	for i := 0; i <= len(p.parent); i++ {
		par := p.parent[cat]
		if par == "" {
			break
		}
		if _, known := p.kind[par]; !known {
			break
		}
		out = append(out, par)
		cat = par
	}
	return out
}
