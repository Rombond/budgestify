package ledger

import (
	"context"
	"errors"
	"math"
	"sort"

	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Cashflow: where a month's income went, as the nodes and links of a Sankey diagram. Same tree and same
// Spending rule as Left to live (ADR 0006): a Household's Shared lines, or the actor's own; Transfers excluded;
// expense categories netted per category. Nothing is converted (M3): lines in another currency than the tree's
// are listed in Unconverted and counted nowhere.

// CashflowTop is how many income sources and how many expense categories the diagram names; the rest of each
// side is grouped as "other".
const CashflowTop = 8

// NodeKind is the role of a Cashflow node.
type NodeKind string

// Node kinds. Income and expense nodes stand for a Category (CategoryID "" when uncategorised): a root one, or
// any level of the tree when subcategories are asked for.
const (
	NodeIncome       NodeKind = "income"
	NodeIncomeOther  NodeKind = "income_other"
	NodeBudget       NodeKind = "budget"
	NodeExpense      NodeKind = "expense"
	NodeExpenseOther NodeKind = "expense_other"
	NodeSavings      NodeKind = "savings"
	NodeDeficit      NodeKind = "deficit"
)

// CashflowNode is one column entry of the diagram. ID is stable and unique within a Cashflow.
type CashflowNode struct {
	ID         string
	Kind       NodeKind
	CategoryID string
}

// CashflowLink moves Amount (positive) from node Source to node Target.
type CashflowLink struct {
	Source, Target string
	Amount         money.Amount
}

// CashflowSkipped is income or spending in another currency than the Cashflow's, left out of it.
type CashflowSkipped struct {
	Kind       NodeKind // NodeIncome or NodeExpense
	CategoryID string
	Amount     money.Amount
}

// Cashflow is one month's flow in one currency: income sources → the budget → expense categories, plus
// savings (income above spending) or a deficit (spending above income, drawn from savings). Currency is "" when
// there is nothing to show. Nodes are ordered by column, biggest first; Links only carry positive amounts.
type Cashflow struct {
	Currency    string
	Income      money.Amount
	Expenses    money.Amount
	Nodes       []CashflowNode
	Links       []CashflowLink
	Unconverted []CashflowSkipped
	// PersonalCharges is what Members charged to joint Accounts for themselves this month and owe back: not counted
	// above. Zero for a personal tree, and before any line of the month is known.
	PersonalCharges money.Amount
}

type amountEntry struct {
	cat    string
	amount money.Amount
}

// BuildCashflow aggregates the month's lines. parents maps a category to its parent ("" at the root); lines are
// rolled up to their root category. currency is the tree's; "" picks the most used one among the lines.
// Spending follows netByCategory per category; income is netIncomeByCategory. top limits each side. Sums use
// the money module: an overflow is an error.
//
// With subcategories every category with an amount in its subtree is a node (top is ignored, nothing is grouped):
// an income subcategory flows into its parent, an expense category into its subcategories. What a parent holds
// beyond its links to them is its own lines.
func BuildCashflow(rows []store.SpendingRow, parents map[string]string, currency string, top int, subcategories bool) (Cashflow, error) {
	var out Cashflow
	if currency == "" {
		currency = mostUsedCurrency(rows)
	}
	if currency == "" {
		return out, nil
	}
	zero, err := money.New(0, currency)
	if err != nil {
		return out, err
	}
	out.Currency, out.Income, out.Expenses = currency, zero, zero

	var own, other []store.SpendingRow
	for _, r := range rows {
		if r.TransferID != "" {
			continue
		}
		if r.Currency == currency {
			own = append(own, r)
		} else {
			other = append(other, r)
		}
	}

	expenses, err := netByCategory(own)
	if err != nil {
		return out, err
	}
	incomes, err := netIncomeByCategory(own)
	if err != nil {
		return out, err
	}
	if subcategories {
		top = math.MaxInt
	}
	var tr subtrees
	inc, exp := map[string]money.Amount{}, map[string]money.Amount{}
	for k, a := range incomes {
		if err := addTo(inc, rootOf(parents, k.category), a, zero); err != nil {
			return out, err
		}
	}
	for k, a := range expenses {
		if err := addTo(exp, rootOf(parents, k.category), a, zero); err != nil {
			return out, err
		}
	}
	if out.Unconverted, err = skipped(other); err != nil {
		return out, err
	}
	if subcategories {
		if tr.income, err = subtreeTotals(incomes, parents, zero); err != nil {
			return out, err
		}
		if tr.expense, err = subtreeTotals(expenses, parents, zero); err != nil {
			return out, err
		}
	}
	return out.assemble(inc, exp, top, tr)
}

// subtrees is, per side, the subcategories of each category with what their own subtree adds up to; empty when
// only root categories are asked for.
type subtrees struct {
	income, expense map[string]map[string]money.Amount
}

// subtreeTotals adds each category's amount to every subcategory above it, filed under that one's parent.
func subtreeTotals(amounts map[spendKey]money.Amount, parents map[string]string, zero money.Amount) (map[string]map[string]money.Amount, error) {
	out := map[string]map[string]money.Amount{}
	for k, a := range amounts {
		id := k.category
		for i := 0; i <= len(parents) && parents[id] != ""; i++ {
			p := parents[id]
			if out[p] == nil {
				out[p] = map[string]money.Amount{}
			}
			if err := addTo(out[p], id, a, zero); err != nil {
				return nil, err
			}
			id = p
		}
	}
	return out, nil
}

func addTo(m map[string]money.Amount, key string, a, zero money.Amount) error {
	sum, ok := m[key]
	if !ok {
		sum = zero
	}
	sum, err := sum.Add(a)
	m[key] = sum
	return err
}

func total(list []amountEntry, rest money.Amount) (money.Amount, error) {
	sum := rest
	for _, e := range list {
		var err error
		if sum, err = sum.Add(e.amount); err != nil {
			return sum, err
		}
	}
	return sum, nil
}

func (c Cashflow) assemble(inc, exp map[string]money.Amount, top int, tr subtrees) (Cashflow, error) {
	zero, _ := money.New(0, c.Currency)
	incList, incOther, err := ranked(inc, top, zero)
	if err != nil {
		return c, err
	}
	expList, expOther, err := ranked(exp, top, zero)
	if err != nil {
		return c, err
	}
	income, err := total(incList, incOther)
	if err != nil {
		return c, err
	}
	spent, err := total(expList, expOther)
	if err != nil {
		return c, err
	}
	c.Income, c.Expenses = income, spent
	if income.Minor() == 0 && spent.Minor() == 0 {
		return c, nil
	}

	id := func(prefix, cat string) string {
		if cat == "" {
			cat = "uncategorised"
		}
		return prefix + ":" + cat
	}
	node := func(n CashflowNode) { c.Nodes = append(c.Nodes, n) }
	link := func(src, dst string, a money.Amount) {
		if a.Minor() > 0 {
			c.Links = append(c.Links, CashflowLink{Source: src, Target: dst, Amount: a})
		}
	}
	// subcategories follow their parent, biggest first, so a column lists them in the order of their parents
	var children func(kind NodeKind, sub map[string]map[string]money.Amount, parent string) error
	children = func(kind NodeKind, sub map[string]map[string]money.Amount, parent string) error {
		list, _, err := ranked(sub[parent], math.MaxInt, zero)
		if err != nil {
			return err
		}
		for _, e := range list {
			if e.amount.Minor() <= 0 {
				continue
			}
			own, up := id(string(kind), e.cat), id(string(kind), parent)
			node(CashflowNode{ID: own, Kind: kind, CategoryID: e.cat})
			if kind == NodeIncome {
				link(own, up, e.amount)
			} else {
				link(up, own, e.amount)
			}
			if err := children(kind, sub, e.cat); err != nil {
				return err
			}
		}
		return nil
	}
	for _, e := range incList {
		node(CashflowNode{ID: id("income", e.cat), Kind: NodeIncome, CategoryID: e.cat})
		link(id("income", e.cat), "budget", e.amount)
		if err := children(NodeIncome, tr.income, e.cat); err != nil {
			return c, err
		}
	}
	if incOther.Minor() > 0 {
		node(CashflowNode{ID: "income:other", Kind: NodeIncomeOther})
		link("income:other", "budget", incOther)
	}
	if spent.Minor() > income.Minor() {
		diff, err := spent.Sub(income)
		if err != nil {
			return c, err
		}
		node(CashflowNode{ID: "deficit", Kind: NodeDeficit})
		link("deficit", "budget", diff)
	}
	node(CashflowNode{ID: "budget", Kind: NodeBudget})
	for _, e := range expList {
		node(CashflowNode{ID: id("expense", e.cat), Kind: NodeExpense, CategoryID: e.cat})
		link("budget", id("expense", e.cat), e.amount)
		if err := children(NodeExpense, tr.expense, e.cat); err != nil {
			return c, err
		}
	}
	if expOther.Minor() > 0 {
		node(CashflowNode{ID: "expense:other", Kind: NodeExpenseOther})
		link("budget", "expense:other", expOther)
	}
	if income.Minor() > spent.Minor() {
		diff, err := income.Sub(spent)
		if err != nil {
			return c, err
		}
		node(CashflowNode{ID: "savings", Kind: NodeSavings})
		link("budget", "savings", diff)
	}
	return c, nil
}

// ranked sorts a side biggest first (ties by category id) and splits it into the top entries and the sum of the
// rest.
func ranked(m map[string]money.Amount, top int, zero money.Amount) ([]amountEntry, money.Amount, error) {
	list := make([]amountEntry, 0, len(m))
	for c, a := range m {
		list = append(list, amountEntry{c, a})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].amount.Minor() != list[j].amount.Minor() {
			return list[i].amount.Minor() > list[j].amount.Minor()
		}
		return list[i].cat < list[j].cat
	})
	if top < 0 {
		top = 0
	}
	if len(list) <= top {
		return list, zero, nil
	}
	rest, err := total(list[top:], zero)
	return list[:top], rest, err
}

// rootOf climbs parents to the top-level category; an unknown category is its own root.
func rootOf(parents map[string]string, id string) string {
	for i := 0; id != "" && i <= len(parents); i++ {
		p := parents[id]
		if p == "" {
			return id
		}
		id = p
	}
	return id
}

func mostUsedCurrency(rows []store.SpendingRow) string {
	count := map[string]int{}
	best := ""
	for _, r := range rows {
		if r.TransferID != "" {
			continue
		}
		count[r.Currency]++
	}
	for c, n := range count {
		if best == "" || n > count[best] || (n == count[best] && c < best) {
			best = c
		}
	}
	return best
}

// skipped is the income and spending of lines in other currencies, by kind, category then currency.
func skipped(rows []store.SpendingRow) ([]CashflowSkipped, error) {
	spend, err := netByCategory(rows)
	if err != nil {
		return nil, err
	}
	var out []CashflowSkipped
	for k, a := range spend {
		out = append(out, CashflowSkipped{Kind: NodeExpense, CategoryID: k.category, Amount: a})
	}
	incomes, err := netIncomeByCategory(rows)
	if err != nil {
		return nil, err
	}
	for k, a := range incomes {
		out = append(out, CashflowSkipped{Kind: NodeIncome, CategoryID: k.category, Amount: a})
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		switch {
		case a.Kind != b.Kind:
			return a.Kind < b.Kind
		case a.CategoryID != b.CategoryID:
			return a.CategoryID < b.CategoryID
		}
		return a.Amount.Currency().Code() < b.Amount.Currency().Code()
	})
	return out, nil
}

// Cashflow is the month's flow of a Household (any Member) or of the actor's personal tree (householdID "").
// Lines are converted into the tree's Reference currency; those with no rate are listed as unconverted.
// subcategories asks for every level of the category tree (see BuildCashflow).
func (s *Service) Cashflow(ctx context.Context, actor, householdID string, month Month, subcategories bool) (Cashflow, error) {
	var out Cashflow
	if _, _, err := month.parse(); err != nil {
		return out, err
	}
	err := s.readTx(ctx, actor, func(sc scope) error {
		t, err := sc.tree(ctx, householdID)
		if err != nil {
			return err
		}
		parents, err := visibleParents(ctx, sc, t)
		if err != nil {
			return err
		}
		rows, charged, err := treeLines(ctx, sc, t, month)
		if err != nil {
			return err
		}
		conv := sc.converter(ctx, t)
		if err := errors.Join(conv.convertRows(rows), conv.convertRows(charged)); err != nil {
			return err
		}
		if out, err = BuildCashflow(rows, parents, t.currency, CashflowTop, subcategories); err != nil || out.Currency == "" {
			return forecastError(err)
		}
		out.PersonalCharges, _ = money.New(0, out.Currency)
		for _, r := range charged {
			a, err := money.New(r.AmountMinor, r.Currency)
			if err == nil && r.Currency == out.Currency && r.TransferID == "" {
				out.PersonalCharges, err = out.PersonalCharges.Sub(a)
			}
			if err != nil {
				return forecastError(err)
			}
		}
		return nil
	})
	return out, err
}

// visibleParents maps every category the tree's lines may use to its parent. A personal tree also holds lines
// the actor booked in a Household's categories, so it reads those of each Household they belong to.
func visibleParents(ctx context.Context, sc scope, t tree) (map[string]string, error) {
	parents := map[string]string{}
	trees := [][2]string{{t.householdID, t.owner}}
	if t.householdID == "" {
		for _, h := range sc.householdIDs() {
			trees = append(trees, [2]string{h, ""})
		}
	}
	for _, tr := range trees {
		cats, err := sc.l.Categories(ctx, tr[0], tr[1])
		if err != nil {
			return nil, err
		}
		for _, c := range cats {
			parents[c.ID] = c.ParentID
		}
	}
	return parents, nil
}
