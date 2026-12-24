package ledger

import (
	"context"
	"errors"
	"math"
	"slices"

	"github.com/Rombond/budgestify/backend/internal/forecast"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/split"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Member balances (ADR 0013). Every figure is in the Household's Reference currency, each line converted at
// the rate of its own date. A line that cannot be converted, or whose Split rule cannot be computed, is listed
// apart and left out: never a wrong number.

// Reasons a line or Settlement is left out of the balances.
const (
	ReasonNoRate      = "no_rate"      // no exchange rate (of the line, or of a Member's income)
	ReasonNoIncome    = "no_income"    // income_proportional and nobody earns anything
	ReasonInvalidRule = "invalid_rule" // the rule no longer fits (a Member left, an exact amount that no longer sums…), or the amount is too large to add up
)

// BalanceIssue is a line or Settlement left out of the balances (one of TransactionID and SettlementID is set).
type BalanceIssue struct {
	TransactionID string
	SettlementID  string
	Amount        money.Amount // as recorded
	Reason        string
	// Involved are the Members the line or Settlement may concern (payer, charged, those sharing it, named).
	Involved []string
}

// MemberBalance is what the Household owes a Member (positive) or the Member owes the others (negative).
type MemberBalance struct {
	ID    string
	Name  string
	Guest bool
	// Former: no longer a Member, still shown while their balance is not zero.
	Former bool
	// Overpaid: the Settlements they paid exceed what they owed before them (an overpayment, or a Settlement
	// recorded for nothing). Nothing is capped.
	Overpaid bool
	Net      money.Amount
}

// SuggestedSettlement is a payment that helps clear the balances (greedy: split.Settle).
type SuggestedSettlement struct {
	From, To string
	Amount   money.Amount
}

// Balances are the Member balances of a Household and what would clear them.
type Balances struct {
	ReferenceCurrency string
	// Complete is false while a line or Settlement is left out.
	Complete    bool
	Members     []MemberBalance
	Suggestions []SuggestedSettlement
	Unconverted []BalanceIssue
	Unresolved  []BalanceIssue
}

// Balances of a Household (Members).
func (s *Service) Balances(ctx context.Context, actor, householdID string) (Balances, error) {
	var out Balances
	err := s.readTx(ctx, actor, func(sc scope) error {
		if err := sc.member(householdID); err != nil {
			return err
		}
		var err error
		out, err = sc.balances(ctx, householdID)
		return err
	})
	return out, err
}

var errNoRate = errors.New("no exchange rate")

// incomes loads the planned monthly income of Users once per (User, month).
type incomes struct {
	sc    scope
	conv  *converter
	ref   string
	cache map[[2]string]money.Amount
	err   map[[2]string]error
}

// of is the planned monthly income of a User in a month ("YYYY-MM") in the Reference currency: their personal
// income Recurring charges that are active that month, as Monthly-equivalent amounts (the forecast's), each
// converted at the rate of the month's last day (today's at most). errNoRate when one cannot be converted.
// A changed amount counts from the first month that begins with it, so a raise never moves a month already settled.
// An archived or deleted charge no longer counts, for any month: end a charge rather than archive it to keep
// the past.
func (in *incomes) of(ctx context.Context, user string, month Month) (money.Amount, error) {
	k := [2]string{user, string(month)}
	if a, ok := in.cache[k]; ok {
		return a, nil
	}
	if err := in.err[k]; err != nil {
		return money.Amount{}, err
	}
	a, err := in.compute(ctx, user, month)
	if err != nil {
		in.err[k] = err
		return a, err
	}
	in.cache[k] = a
	return a, nil
}

func (in *incomes) compute(ctx context.Context, user string, month Month) (money.Amount, error) {
	zero, err := money.New(0, in.ref)
	if err != nil {
		return zero, err
	}
	y, m, err := month.parse()
	if err != nil {
		return zero, err
	}
	firstDay, rateDay := month.bounds()
	rows, err := in.sc.l.RecurringCharges(ctx, store.ChargeFilter{OwnerUserID: user})
	if err != nil {
		return zero, err
	}
	var p forecast.Plan
	for _, c := range rows {
		if c.Archived || c.AmountMinor <= 0 {
			continue
		}
		amt, err := money.New(c.AmountOn(firstDay), c.Currency)
		if err != nil {
			return zero, err
		}
		conv, ok, err := in.conv.convert(amt, rateDay)
		if err != nil {
			return zero, err
		}
		if !ok {
			return zero, errNoRate
		}
		p.Lines = append(p.Lines, forecast.Line{ID: c.ID, Kind: forecast.Income, Amount: conv, Rule: ruleOf(c), ProvisionFrom: provisionOf(c)})
	}
	res, err := forecast.Evaluate(p, y, m)
	if err != nil {
		return zero, err
	}
	if t, ok := res[in.ref]; ok {
		return t.Income, nil
	}
	return zero, nil
}

// splitRule turns a stored rule into the split package's, for participants ps.
func (in *incomes) splitRule(ctx context.Context, r SplitRule, ps []string, guests map[string]bool, month Month) (split.Rule, error) {
	out := split.Rule{}
	switch r.Kind {
	case SplitEqual:
		out.Kind = split.Equal
	case SplitIncomeProportional:
		out.Kind, out.Reference = split.IncomeProportional, in.ref
		out.Incomes = map[split.MemberID]money.Amount{}
		for _, id := range ps {
			a, _ := money.New(0, in.ref)
			if !guests[id] {
				var err error
				if a, err = in.of(ctx, id, month); err != nil {
					return out, err
				}
			}
			out.Incomes[split.MemberID(id)] = a
		}
	case SplitFixedShares:
		out.Kind, out.BasisPoints = split.FixedShares, map[split.MemberID]int64{}
		for _, sh := range r.Shares {
			if sh.BasisPoints != nil {
				out.BasisPoints[split.MemberID(sh.MemberID)] = *sh.BasisPoints
			}
		}
	case SplitExactAmounts:
		out.Kind, out.Amounts = split.ExactAmounts, map[split.MemberID]money.Amount{}
		for _, sh := range r.Shares {
			if sh.Amount != nil {
				out.Amounts[split.MemberID(sh.MemberID)] = *sh.Amount
			}
		}
	default:
		return out, split.ErrInvalidRule
	}
	return out, nil
}

// reason maps a failure of a line's split to the reason it is listed with.
func reason(err error) string {
	switch {
	case errors.Is(err, errNoRate):
		return ReasonNoRate
	case errors.Is(err, split.ErrZeroIncomes):
		return ReasonNoIncome
	}
	return ReasonInvalidRule
}

func memberIDs(ids []string) []split.MemberID {
	out := make([]split.MemberID, len(ids))
	for i, id := range ids {
		out[i] = split.MemberID(id)
	}
	return out
}

// shareMovement is the Movement of one line (the Household default rule when def): the amount converted into
// the Reference currency once, divided by the rule's weights in the line's own currency.
type lineShares struct {
	total  money.Amount // converted
	shares map[split.MemberID]money.Amount
}

// divide splits abs (in its own currency) by rule among ps, and converts: the shares of the converted total
// follow the weights of the shares in the original currency.
func divide(rule split.Rule, abs money.Amount, ps []string, conv money.Amount) (lineShares, error) {
	own, err := split.Shares(rule, abs, memberIDs(ps))
	if err != nil {
		return lineShares{}, err
	}
	if abs.Currency() == conv.Currency() {
		return lineShares{total: conv, shares: own}, nil
	}
	ids := make([]split.MemberID, 0, len(own))
	for id := range own {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	weights := make([]int64, len(ids))
	for i, id := range ids {
		weights[i] = own[id].Minor()
	}
	parts, err := money.Split(conv, weights)
	if err != nil {
		return lineShares{}, err
	}
	out := lineShares{total: conv, shares: map[split.MemberID]money.Amount{}}
	for i, id := range ids {
		out.shares[id] = parts[i]
	}
	return out, nil
}

// nets is the Member balances that are not zero, in minor units of the Reference currency.
func (sc scope) nets(ctx context.Context, householdID string) (map[string]int64, error) {
	b, err := sc.balances(ctx, householdID)
	if err != nil {
		return nil, err
	}
	out := map[string]int64{}
	for _, m := range b.Members {
		if m.Net.Minor() != 0 {
			out[m.ID] = m.Net.Minor()
		}
	}
	return out, nil
}

func (sc scope) balances(ctx context.Context, householdID string) (Balances, error) {
	out := Balances{Members: []MemberBalance{}, Suggestions: []SuggestedSettlement{}, Unconverted: []BalanceIssue{},
		Unresolved: []BalanceIssue{}, Complete: true}
	h, err := sc.l.Household(ctx, householdID)
	if err != nil {
		return out, notFound(err)
	}
	out.ReferenceCurrency = h.ReferenceCurrency
	ref := h.ReferenceCurrency
	people, err := sc.people(ctx, householdID, true)
	if err != nil {
		return out, err
	}
	byID := map[string]person{}
	guests := map[string]bool{}
	for _, p := range people {
		byID[p.ID] = p
		guests[p.ID] = p.Guest
	}
	versions, err := sc.l.SplitVersions(ctx, householdID)
	if err != nil {
		return out, err
	}
	lines, err := sc.l.SharingLines(ctx, householdID)
	if err != nil {
		return out, err
	}
	conv := sc.converter(ctx, tree{householdID: householdID, currency: ref})
	inc := &incomes{sc: sc, conv: conv, ref: ref, cache: map[[2]string]money.Amount{}, err: map[[2]string]error{}}

	// room is what the balances can still add up without leaving 64 bits: a line or Settlement beyond it, or absurd on
	// its own (recorded before money.MaxEntry was enforced), is left out rather than failing everyone's balances.
	room := int64(math.MaxInt64)
	fits := func(a money.Amount) bool {
		if a.TooLarge() || a.Minor() > room {
			return false
		}
		room -= a.Minor()
		return true
	}

	var moves []split.Movement
	for _, l := range lines {
		amt, err := money.New(l.AmountMinor, l.Currency)
		if err != nil {
			return out, err
		}
		issue := BalanceIssue{TransactionID: l.ID, Amount: amt}
		issue.Involved = involvedIn(l, people, versions, payer0(l))
		var payer, charged string
		switch {
		case l.Reimbursed != "":
			// money that went to someone before they joined is not theirs to account for: the expense they had
			// paid with their own card then is not in the Household either
			if p, ok := byID[l.Reimbursed]; !ok || h.Kind != "home" || !p.presentOn(l.Date, l.ChangedAt) {
				continue
			}
			payer = l.Reimbursed
		case l.Charged != "" && l.AccountOwner == "":
			charged = l.Charged
		case l.Payer != "":
			payer = l.Payer
		case l.AccountOwner != "":
			payer = l.AccountOwner
		default:
			continue // a Shared line on a joint Account: no balance
		}
		abs, err := absAmount(l.AmountMinor, l.Currency)
		if err != nil {
			issue.Reason = ReasonInvalidRule
			out.Unresolved = append(out.Unresolved, issue)
			continue
		}
		total, ok, err := conv.convert(abs, l.Date)
		if err != nil {
			return out, err
		}
		if !ok {
			issue.Reason = ReasonNoRate
			out.Unconverted = append(out.Unconverted, issue)
			continue
		}
		def, err := defaultAt(versions, l.Date)
		if err != nil {
			return out, err
		}
		mv, err := inc.lineMovement(ctx, l, def, people, byID, guests, abs, total, payer, charged)
		if err != nil {
			issue.Reason = reason(err)
			out.Unresolved = append(out.Unresolved, issue)
			continue
		}
		if !fits(total) {
			issue.Reason = ReasonInvalidRule
			out.Unresolved = append(out.Unresolved, issue)
			continue
		}
		if l.AmountMinor > 0 || l.Reimbursed != "" {
			mv = mv.Reversed() // a refund, or money taken back from the joint Account
		}
		moves = append(moves, mv)
	}

	var paid []split.Settlement
	paidBy := map[string]int64{}
	sts, err := sc.l.Settlements(ctx, householdID)
	if err != nil {
		return out, err
	}
	for _, st := range sts {
		if st.Status != string(SettlementPaid) && st.Status != string(SettlementConfirmed) {
			continue
		}
		a, err := money.New(st.AmountMinor, st.Currency)
		if err != nil {
			return out, err
		}
		c, ok, err := conv.convert(a, st.Date)
		if err != nil {
			return out, err
		}
		if !ok {
			out.Unconverted = append(out.Unconverted, BalanceIssue{SettlementID: st.ID, Amount: a, Reason: ReasonNoRate, Involved: []string{st.From, st.To}})
			continue
		}
		if !fits(c) {
			out.Unresolved = append(out.Unresolved, BalanceIssue{SettlementID: st.ID, Amount: a, Reason: ReasonInvalidRule, Involved: []string{st.From, st.To}})
			continue
		}
		paid = append(paid, split.Settlement{From: split.MemberID(st.From), To: split.MemberID(st.To), Amount: c.Minor()})
		paidBy[st.From] += c.Minor()
	}
	out.Complete = len(out.Unconverted) == 0 && len(out.Unresolved) == 0

	owed, err := split.Net(moves, nil)
	if err != nil {
		return out, err
	}
	nets, err := split.Net(moves, paid)
	if err != nil {
		return out, err
	}
	listed := map[string]bool{}
	for _, p := range people {
		net := nets[split.MemberID(p.ID)]
		if !p.Active && net == 0 {
			continue // someone who left, settled
		}
		listed[p.ID] = true
		a, _ := money.New(net, ref)
		out.Members = append(out.Members, MemberBalance{ID: p.ID, Name: p.Name, Guest: p.Guest, Former: !p.Active, Net: a,
			Overpaid: paidBy[p.ID] > max(0, -owed[split.MemberID(p.ID)])})
	}
	sugg, err := split.Settle(nets)
	if err != nil {
		return out, err
	}
	for _, s := range sugg {
		a, _ := money.New(s.Amount, ref)
		out.Suggestions = append(out.Suggestions, SuggestedSettlement{From: string(s.From), To: string(s.To), Amount: a})
	}
	return out, nil
}

// lineMovement is the Movement of one expense line (not reversed for a refund), dividing among the Members of
// the line's date. A Shared line follows its own override, then its Recurring charge's, then the default in
// force at its date; a Personal charge is shared by the other Members under the default only. A rule that names
// someone who had left by then makes the line unresolved.
func (in *incomes) lineMovement(ctx context.Context, l store.SharingLineRow, def SplitRule, people []person, byID map[string]person,
	guests map[string]bool, abs, total money.Amount, payer, charged string) (split.Movement, error) {
	sr, ps, err := in.lineRule(ctx, l, def, people, byID, guests, charged)
	if err != nil {
		return split.Movement{}, err
	}
	ls, err := divide(sr, abs, ps, total)
	if err != nil {
		return split.Movement{}, err
	}
	if charged != "" {
		return split.PersonalCharge(split.MemberID(charged), ls.total, ls.shares)
	}
	return split.SharedExpense{Payer: split.MemberID(payer), Total: ls.total, Shares: ls.shares}.Movement()
}

// lineRule is the split rule that applies to a line and the people it divides between (see lineMovement).
func (in *incomes) lineRule(ctx context.Context, l store.SharingLineRow, def SplitRule, people []person, byID map[string]person,
	guests map[string]bool, charged string) (split.Rule, []string, error) {
	all := presentOn(people, l.Date, l.ChangedAt)
	rule := def
	var limit []string
	if charged != "" {
		limit = []string{}
		for _, id := range all {
			if id != charged {
				limit = append(limit, id)
			}
		}
		if len(limit) == 0 {
			return split.Rule{}, nil, split.ErrNoParticipants
		}
	} else {
		for _, js := range []string{l.RuleJSON, l.ChargeRuleJSON} {
			if js == "" {
				continue
			}
			r, err := parseRule(js)
			if err != nil {
				return split.Rule{}, nil, split.ErrInvalidRule
			}
			rule = r
			break
		}
	}
	if limit == nil { // a restricted default only keeps the Members of its date, so it is checked below
		for _, id := range rule.named() {
			if p, ok := byID[id]; !ok || !p.presentOn(l.Date, l.ChangedAt) {
				return split.Rule{}, nil, split.ErrInvalidRule
			}
		}
	}
	ps := rule.participants(all, limit)
	sr, err := in.splitRule(ctx, rule, ps, guests, Month(l.Date[:7]))
	if err != nil {
		return sr, nil, err
	}
	if limit != nil {
		if sr, err = split.Restrict(sr, memberIDs(ps)); err != nil {
			return sr, nil, err
		}
	}
	return sr, ps, nil
}

// payer0 is who paid a line or owes it (the Personal charge), "" when no one.
func payer0(l store.SharingLineRow) string {
	switch {
	case l.Reimbursed != "":
		return l.Reimbursed
	case l.Charged != "" && l.AccountOwner == "":
		return l.Charged
	case l.Payer != "":
		return l.Payer
	}
	return l.AccountOwner
}

// involvedIn lists the Members a line may concern: whoever paid or owes it, whoever is a Member for it, and
// whoever a rule that may apply names.
func involvedIn(l store.SharingLineRow, people []person, versions []store.VersionRow, payer string) []string {
	set := map[string]bool{payer: payer != ""}
	for _, id := range presentOn(people, l.Date, l.ChangedAt) {
		set[id] = true
	}
	rules := []string{l.RuleJSON, l.ChargeRuleJSON}
	if def, err := defaultAt(versions, l.Date); err == nil {
		for _, id := range def.named() {
			set[id] = true
		}
	}
	for _, js := range rules {
		if r, err := parseRule(js); js != "" && err == nil {
			for _, id := range r.named() {
				set[id] = true
			}
		}
	}
	out := make([]string, 0, len(set))
	for id, ok := range set {
		if ok {
			out = append(out, id)
		}
	}
	return out
}
