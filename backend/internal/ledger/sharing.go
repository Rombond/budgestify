package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Sharing (ADR 0013): Split rules at three levels (Household default, Shared Recurring charge, Shared
// Transaction), trip Guests and who paid a Shared line. The arithmetic is internal/split; the balances are in
// balances.go and the Settlements in settlements.go. A Member id is a User id or a Guest id.

// SplitKind is the kind of a Split rule.
type SplitKind string

// Split rule kinds.
const (
	SplitEqual              SplitKind = "equal"
	SplitIncomeProportional SplitKind = "income_proportional"
	SplitFixedShares        SplitKind = "fixed_shares"
	SplitExactAmounts       SplitKind = "exact_amounts"
)

// SplitShare is one participant's share: BasisPoints for fixed_shares, Amount for exact_amounts.
type SplitShare struct {
	MemberID    string
	BasisPoints *int64
	Amount      *money.Amount
}

// SplitRule is a Split rule. equal and income_proportional take optional MemberIDs (all Members when
// empty); fixed_shares and exact_amounts take Shares, whose Members are the ones it divides among.
type SplitRule struct {
	Kind      SplitKind
	MemberIDs []string
	Shares    []SplitShare
}

// stored is the versioned JSON of a Split rule.
type storedRule struct {
	V         int           `json:"v"`
	Kind      SplitKind     `json:"kind"`
	MemberIDs []string      `json:"memberIds,omitempty"`
	Shares    []storedShare `json:"shares,omitempty"`
}

type storedShare struct {
	Member   string `json:"member"`
	BP       *int64 `json:"bp,omitempty"`
	Minor    *int64 `json:"minor,omitempty"`
	Currency string `json:"currency,omitempty"`
}

func (r SplitRule) marshal() string {
	s := storedRule{V: 1, Kind: r.Kind, MemberIDs: r.MemberIDs}
	for _, sh := range r.Shares {
		e := storedShare{Member: sh.MemberID, BP: sh.BasisPoints}
		if sh.Amount != nil {
			m := sh.Amount.Minor()
			e.Minor, e.Currency = &m, sh.Amount.Currency().Code()
		}
		s.Shares = append(s.Shares, e)
	}
	b, _ := json.Marshal(s) // plain data: cannot fail
	return string(b)
}

func parseRule(js string) (SplitRule, error) {
	var s storedRule
	if err := json.Unmarshal([]byte(js), &s); err != nil || s.V != 1 {
		return SplitRule{}, fmt.Errorf("stored split rule: %w", errors.Join(ErrInvalid, err))
	}
	r := SplitRule{Kind: s.Kind, MemberIDs: s.MemberIDs}
	for _, e := range s.Shares {
		sh := SplitShare{MemberID: e.Member, BasisPoints: e.BP}
		if e.Minor != nil {
			a, err := money.New(*e.Minor, e.Currency)
			if err != nil {
				return SplitRule{}, fmt.Errorf("stored split rule: %w", errors.Join(ErrInvalid, err))
			}
			sh.Amount = &a
		}
		r.Shares = append(r.Shares, sh)
	}
	return r, nil
}

// person is a Member of a Household as the sharing sees it: a User or a Guest, now or in the past.
type person struct {
	ID, Name string
	Guest    bool
	Active   bool // a Member today
	periods  []store.PeriodRow
	zone     *time.Location // the Household's: the day someone joined or left is the one it was there
}

// day is the civil date of a unix time in the Household.
func (p person) day(unix int64) string { return time.Unix(unix, 0).In(p.zone).Format(time.DateOnly) }

// presentOn: p was a Member on the civil date (joined on or before it, left after it) as far as a line
// changed at changedAt (unix seconds) is concerned: someone who left does not count for a line created or last
// edited after they left, whatever its date.
func (p person) presentOn(date string, changedAt int64) bool {
	for _, pr := range p.periods {
		if p.day(pr.JoinedAt) <= date && (pr.LeftAt == 0 || (date < p.day(pr.LeftAt) && changedAt < pr.LeftAt)) {
			return true
		}
	}
	return false
}

// people lists a Household's current Members (Users by join date) then its Guests; with former, also the
// Users and Guests who left (they stay named in old lines and Settlements).
func (sc scope) people(ctx context.Context, householdID string, former bool) ([]person, error) {
	ms, err := sc.l.Members(ctx, householdID)
	if err != nil {
		return nil, err
	}
	gs, err := sc.l.Guests(ctx, householdID, former)
	if err != nil {
		return nil, err
	}
	periods, err := sc.l.Periods(ctx, householdID)
	if err != nil {
		return nil, err
	}
	zone := sc.clock.zone(householdID)
	byID := map[string][]store.PeriodRow{}
	for _, pr := range periods {
		byID[pr.MemberID] = append(byID[pr.MemberID], pr)
	}
	add := func(out []person, p person) []person {
		p.periods, p.zone = byID[p.ID], zone
		if p.Active && (len(p.periods) == 0 || p.periods[len(p.periods)-1].LeftAt != 0) {
			p.periods = append(p.periods, store.PeriodRow{MemberID: p.ID}) // no record: a Member from the start
		}
		return append(out, p)
	}
	var out []person
	seen := map[string]bool{}
	for _, m := range ms {
		name := m.DisplayName
		if name == "" {
			name = m.Login
		}
		out = add(out, person{ID: m.UserID, Name: name, Active: true})
		seen[m.UserID] = true
	}
	for _, g := range gs {
		out = add(out, person{ID: g.ID, Name: g.Name, Guest: true, Active: g.DeletedAt == 0})
		seen[g.ID] = true
	}
	if former {
		for _, pr := range periods {
			if seen[pr.MemberID] {
				continue
			}
			seen[pr.MemberID] = true
			name, err := sc.l.UserName(ctx, pr.MemberID)
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				return nil, err
			}
			out = add(out, person{ID: pr.MemberID, Name: name})
		}
	}
	return out, nil
}

func presentOn(ps []person, date string, changedAt int64) []string {
	var out []string
	for _, p := range ps {
		if p.presentOn(date, changedAt) {
			out = append(out, p.ID)
		}
	}
	return out
}

func idsOf(ps []person) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.ID
	}
	return out
}

// ruleLevel is where a rule is set, which decides what it may say.
type ruleLevel int

const (
	levelDefault     ruleLevel = iota // the Household's: all Members, no total
	levelCharge                       // a Shared Recurring charge: no total
	levelTransaction                  // a Shared Transaction: exact amounts allowed
)

// validate checks r for level against the Household's Members (ids). total is the line's absolute amount, for
// exact_amounts.
func (r SplitRule) validate(level ruleLevel, ids []string, total money.Amount) error {
	known := map[string]bool{}
	for _, id := range ids {
		known[id] = true
	}
	seen := map[string]bool{}
	member := func(id string) error {
		switch {
		case !known[id]:
			return invalid("splitRule: %q is not a Member of the Household", id)
		case seen[id]:
			return invalid("splitRule: %q appears twice", id)
		}
		seen[id] = true
		return nil
	}
	switch r.Kind {
	case SplitEqual, SplitIncomeProportional:
		if len(r.Shares) > 0 {
			return invalid("splitRule: %s takes no shares", r.Kind)
		}
		if level == levelDefault && r.MemberIDs != nil {
			return invalid("splitRule: the default rule covers every Member")
		}
		if r.MemberIDs != nil && len(r.MemberIDs) == 0 {
			return invalid("splitRule: memberIds cannot be empty")
		}
		for _, id := range r.MemberIDs {
			if err := member(id); err != nil {
				return err
			}
		}
	case SplitFixedShares, SplitExactAmounts:
		if r.MemberIDs != nil {
			return invalid("splitRule: %s names its Members in shares", r.Kind)
		}
		if r.Kind == SplitExactAmounts && level != levelTransaction {
			return invalid("splitRule: exact_amounts is for a Transaction")
		}
		if len(r.Shares) == 0 {
			return invalid("splitRule: shares cannot be empty")
		}
		var bp int64
		sum, _ := money.New(0, total.Currency().Code())
		for _, sh := range r.Shares {
			if err := member(sh.MemberID); err != nil {
				return err
			}
			if r.Kind == SplitFixedShares {
				if sh.BasisPoints == nil || sh.Amount != nil || *sh.BasisPoints < 0 || *sh.BasisPoints > 10000 {
					return invalid("splitRule: a fixed share is basisPoints between 0 and 10000")
				}
				bp += *sh.BasisPoints
				continue
			}
			if sh.Amount == nil || sh.BasisPoints != nil || sh.Amount.Minor() < 0 || sh.Amount.Currency() != total.Currency() {
				return invalid("splitRule: an exact share is a non-negative amount in the line's currency")
			}
			var err error
			if sum, err = sum.Add(*sh.Amount); err != nil {
				return invalid("splitRule: amounts")
			}
		}
		if r.Kind == SplitFixedShares && bp != 10000 {
			return invalid("splitRule: fixed shares sum to %d, not 10000", bp)
		}
		if r.Kind == SplitExactAmounts && sum != total {
			return invalid("splitRule: exact amounts sum to %v, the line is %v", sum, total)
		}
	default:
		return invalid("splitRule: kind")
	}
	return nil
}

// participants (unexported, the split package's word) are the Members r divides among, given all the Household's Members; limit, when not nil,
// narrows them (a Personal charge is shared by the other Members only).
func (r SplitRule) participants(all, limit []string) []string {
	ps := all
	switch {
	case len(r.Shares) > 0:
		ps = nil
		for _, sh := range r.Shares {
			ps = append(ps, sh.MemberID)
		}
	case len(r.MemberIDs) > 0:
		ps = r.MemberIDs
	}
	if limit == nil {
		return slices.Clone(ps)
	}
	var out []string
	for _, p := range ps {
		if slices.Contains(limit, p) {
			out = append(out, p)
		}
	}
	return out
}

// --- Household default

func (sc scope) storedRule(ctx context.Context, scopeName, id string) (*SplitRule, error) {
	js, err := sc.l.SplitRule(ctx, scopeName, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r, err := parseRule(js)
	return &r, err
}

// defaultAt is the default rule in force on the civil date: the latest version not after it, equal across all
// Members when there is none.
func defaultAt(vs []store.VersionRow, date string) (SplitRule, error) {
	rule := SplitRule{Kind: SplitEqual}
	for _, v := range vs {
		if v.EffectiveFrom > date {
			break
		}
		r, err := parseRule(v.RuleJSON)
		if err != nil {
			return rule, err
		}
		rule = r
	}
	return rule, nil
}

// HouseholdSplitRule is the Household's default Split rule in force on a civil date ("" for today), for
// Members: equal across all Members until an admin sets another.
func (s *Service) HouseholdSplitRule(ctx context.Context, actor, householdID string, date Date) (SplitRule, error) {
	var out SplitRule
	err := s.read(ctx, actor, func(sc scope) error {
		if err := sc.member(householdID); err != nil {
			return err
		}
		if date == "" {
			date = Date(sc.clock.in(householdID))
		} else if !date.valid() {
			return invalid("date")
		}
		vs, err := sc.l.SplitVersions(ctx, householdID)
		if err != nil {
			return err
		}
		out, err = defaultAt(vs, string(date))
		return err
	})
	return out, err
}

// SetHouseholdSplitRule sets the default Split rule from a civil date ("" for today) on (Household admins).
// Lines dated before it keep the version in force at their date.
func (s *Service) SetHouseholdSplitRule(ctx context.Context, actor, householdID string, r SplitRule, from Date) (SplitRule, error) {
	err := s.write(ctx, actor, func(sc scope) error {
		if err := sc.admin(householdID); err != nil {
			return err
		}
		if from == "" {
			from = Date(sc.clock.in(householdID))
		} else if !from.valid() {
			return invalid("effectiveFrom")
		}
		ps, err := sc.people(ctx, householdID, false)
		if err != nil {
			return err
		}
		if err := r.validate(levelDefault, idsOf(ps), money.Amount{}); err != nil {
			return err
		}
		periods, err := sc.l.Periods(ctx, householdID)
		if err != nil {
			return err
		}
		in := person{zone: sc.clock.zone(householdID)}
		for _, pr := range periods {
			if pr.LeftAt != 0 && string(from) < in.day(pr.LeftAt) {
				return fmt.Errorf("%w: someone left on %s", ErrRuleBeforeDeparture, in.day(pr.LeftAt))
			}
		}
		vs, err := sc.l.SplitVersions(ctx, householdID)
		if err != nil {
			return err
		}
		prev, err := defaultAt(vs, string(from))
		if err != nil {
			return err
		}
		if err := sc.l.PutSplitVersion(ctx, householdID, string(from), r.marshal(), actor, s.now().Unix()); err != nil {
			return err
		}
		return s.auditSharing(ctx, sc, householdID, "update",
			map[string]any{"v": 1, "subject": "default_rule", "effectiveFrom": from, "rule": json.RawMessage(prev.marshal())},
			map[string]any{"v": 1, "subject": "default_rule", "effectiveFrom": from, "rule": json.RawMessage(r.marshal())})
	})
	return r, err
}

// auditSharing writes a History entry of the Household's sharing (rules, payers, Settlements).
func (s *Service) auditSharing(ctx context.Context, sc scope, householdID, action string, before, after any) error {
	return s.audit(ctx, sc, "household_sharing", householdID, action, before, after)
}

// SharingHistory is the History of a Household's sharing, newest first (Members).
func (s *Service) SharingHistory(ctx context.Context, actor, householdID string) ([]AuditEntry, error) {
	out := []AuditEntry{}
	err := s.read(ctx, actor, func(sc scope) error {
		if err := sc.member(householdID); err != nil {
			return err
		}
		rows, err := sc.l.Audit(ctx, "household_sharing", householdID)
		for _, r := range rows {
			out = append(out, entryOf(r))
		}
		return err
	})
	return out, err
}

// ErrBalanceNotSettled: a Member or Guest cannot leave while their balance is not zero or the balances are
// incomplete. ErrNamedInRule: nor while the default rule or a Shared charge's override names them.
var (
	ErrBalanceNotSettled = errors.New("balance not settled")
	ErrNamedInRule       = errors.New("named in a split rule")
	// ErrRuleBeforeDeparture: a default rule cannot take effect before someone left, or it would rewrite their balance.
	ErrRuleBeforeDeparture = errors.New("default rule before a departure")
)

// mayLeave refuses (409) a Member's or Guest's departure while their balance is not zero, a line or Settlement
// involving them is left out of the balances, or the default rule (now or later) or a live Shared charge's override names them.
func (sc scope) mayLeave(ctx context.Context, householdID, id string) error {
	res, err := sc.balances(ctx, householdID)
	if err != nil {
		return err
	}
	for _, is := range append(slices.Clone(res.Unconverted), res.Unresolved...) {
		if slices.Contains(is.Involved, id) {
			return fmt.Errorf("%w: a line or Settlement involving them is left out of the balances", ErrBalanceNotSettled)
		}
	}
	for _, m := range res.Members {
		if m.ID == id && m.Net.Minor() != 0 {
			return fmt.Errorf("%w: balance is %v", ErrBalanceNotSettled, m.Net)
		}
	}
	vs, err := sc.l.SplitVersions(ctx, householdID)
	if err != nil {
		return err
	}
	// the version in force today and every later one
	from := 0
	for i, v := range vs {
		if v.EffectiveFrom <= sc.clock.in(householdID) {
			from = i
		}
	}
	for _, v := range vs[from:] {
		if r, err := parseRule(v.RuleJSON); err != nil || r.names(id) {
			return fmt.Errorf("%w: the default rule", ErrNamedInRule)
		}
	}
	cs, err := sc.l.SplitRulesOf(ctx, householdID, store.ScopeCharge)
	if err != nil {
		return err
	}
	for _, c := range cs {
		r, err := parseRule(c.RuleJSON)
		if err != nil || !r.names(id) {
			continue
		}
		if row, err := sc.l.RecurringCharge(ctx, c.ScopeID); err == nil && row.DeletedAt == 0 {
			return fmt.Errorf("%w: Recurring charge %q", ErrNamedInRule, row.Name)
		}
	}
	return nil
}

// named lists the Members r names explicitly.
func (r SplitRule) named() []string {
	out := slices.Clone(r.MemberIDs)
	for _, sh := range r.Shares {
		out = append(out, sh.MemberID)
	}
	return out
}

// names: r explicitly names the Member.
func (r SplitRule) names(id string) bool {
	if slices.Contains(r.MemberIDs, id) {
		return true
	}
	for _, sh := range r.Shares {
		if sh.MemberID == id {
			return true
		}
	}
	return false
}

// --- Shared Recurring charge override

// sharedCharge reads a Shared Recurring charge the actor sees (ErrInvalid when it is not Shared).
func (sc scope) sharedCharge(ctx context.Context, id string) (store.RecurringChargeRow, error) {
	c, err := sc.charge(ctx, id, false)
	if err != nil {
		return c, err
	}
	if c.OwnerUserID != "" || c.HouseholdID == "" {
		return c, invalid("the Recurring charge is not Shared")
	}
	return c, nil
}

// ChargeSplitRule is the override of a Shared Recurring charge, nil while it follows the Household default.
func (s *Service) ChargeSplitRule(ctx context.Context, actor, chargeID string) (*SplitRule, error) {
	var out *SplitRule
	err := s.read(ctx, actor, func(sc scope) error {
		if _, err := sc.sharedCharge(ctx, chargeID); err != nil {
			return err
		}
		var err error
		out, err = sc.storedRule(ctx, store.ScopeCharge, chargeID)
		return err
	})
	return out, err
}

// SetChargeSplitRule overrides the Split rule of a Shared Recurring charge (any Member).
func (s *Service) SetChargeSplitRule(ctx context.Context, actor, chargeID string, r SplitRule) (SplitRule, error) {
	err := s.write(ctx, actor, func(sc scope) error {
		c, err := sc.sharedCharge(ctx, chargeID)
		if err != nil {
			return err
		}
		ps, err := sc.people(ctx, c.HouseholdID, false)
		if err != nil {
			return err
		}
		if err := r.validate(levelCharge, idsOf(ps), money.Amount{}); err != nil {
			return err
		}
		return sc.l.PutSplitRule(ctx, store.ScopeCharge, chargeID, c.HouseholdID, r.marshal(), actor, s.now().Unix())
	})
	return r, err
}

// ClearChargeSplitRule goes back to the Household default (clearing nothing is fine).
func (s *Service) ClearChargeSplitRule(ctx context.Context, actor, chargeID string) error {
	return s.write(ctx, actor, func(sc scope) error {
		if _, err := sc.sharedCharge(ctx, chargeID); err != nil {
			return err
		}
		return sc.l.DeleteSplitRule(ctx, store.ScopeCharge, chargeID)
	})
}

// --- Shared Transaction override and payer

// Sharing is what a Shared Transaction adds to the Household's rules: its own Split rule and, in a trip, who
// paid it.
type Sharing struct {
	Rule   *SplitRule
	PaidBy string // "": the User of the line's personal Account
}

// sharedLine reads a Shared line the actor sees (ErrInvalid when it is not Shared).
func (sc scope) sharedLine(ctx context.Context, id string) (store.TransactionRow, error) {
	t, err := sc.line(ctx, id, false)
	if err != nil {
		return t, err
	}
	if t.OwnerUserID != "" || t.HouseholdID == "" {
		return t, invalid("the line is not Shared")
	}
	return t, nil
}

// TransactionSharing is the override and payer of a Shared line.
func (s *Service) TransactionSharing(ctx context.Context, actor, transactionID string) (Sharing, error) {
	var out Sharing
	err := s.read(ctx, actor, func(sc scope) error {
		if _, err := sc.sharedLine(ctx, transactionID); err != nil {
			return err
		}
		var err error
		if out.Rule, err = sc.storedRule(ctx, store.ScopeTransaction, transactionID); err != nil {
			return err
		}
		out.PaidBy, err = sc.l.TransactionPayer(ctx, transactionID)
		return err
	})
	return out, err
}

// SetTransactionSharing replaces the override and the payer of a Shared line (any Member for the override). The
// payer is for a trip Household's joint Account lines, set by the line's recorder or a Household admin. A
// Personal charge takes neither (ErrInvalid). A nil rule follows the charge it settles, then the default.
func (s *Service) SetTransactionSharing(ctx context.Context, actor, transactionID string, in Sharing) (Sharing, error) {
	err := s.write(ctx, actor, func(sc scope) error {
		t, err := sc.sharedLine(ctx, transactionID)
		if err != nil {
			return err
		}
		if t.ChargedUserID != "" {
			return invalid("a Personal charge is shared by the other Members: no override, no payer")
		}
		h, err := sc.l.Household(ctx, t.HouseholdID)
		if err != nil {
			return notFound(err)
		}
		ps, err := sc.people(ctx, t.HouseholdID, false)
		if err != nil {
			return err
		}
		ids := idsOf(ps)
		if in.Rule != nil {
			total, err := absAmount(t.AmountMinor, t.Currency)
			if err != nil {
				return invalid("amount")
			}
			if err := in.Rule.validate(levelTransaction, ids, total); err != nil {
				return err
			}
		}
		before, err := sc.sharingOf(ctx, t.ID)
		if err != nil {
			return err
		}
		if in.PaidBy != before.PaidBy {
			if in.PaidBy != "" {
				acc, err := sc.l.Account(ctx, t.AccountID)
				if err != nil {
					return notFound(err)
				}
				switch {
				case HouseholdKind(h.Kind) != KindTrip:
					return invalid("paidByMemberId: only in a trip Household")
				case acc.HouseholdID == "":
					return invalid("paidByMemberId: only on a joint Account's line")
				case !slices.Contains(ids, in.PaidBy):
					return invalid("paidByMemberId: not a Member of the Household")
				}
			}
			if t.CreatedBy != actor && sc.admin(t.HouseholdID) != nil {
				return ErrForbidden
			}
		}
		return s.writeSharing(ctx, sc, t, before, in)
	})
	return in, err
}

// sharingOf reads a line's override and payer.
func (sc scope) sharingOf(ctx context.Context, id string) (Sharing, error) {
	var out Sharing
	var err error
	if out.Rule, err = sc.storedRule(ctx, store.ScopeTransaction, id); err != nil {
		return out, err
	}
	out.PaidBy, err = sc.l.TransactionPayer(ctx, id)
	return out, err
}

func sharingSnap(id string, sh Sharing) map[string]any {
	m := map[string]any{"v": 1, "subject": "transaction", "transactionId": id, "paidByMemberId": sh.PaidBy}
	if sh.Rule != nil {
		m["rule"] = json.RawMessage(sh.Rule.marshal())
	}
	return m
}

// writeSharing replaces a line's override and payer and audits the change.
func (s *Service) writeSharing(ctx context.Context, sc scope, t store.TransactionRow, before, after Sharing) error {
	var err error
	if after.Rule != nil {
		err = sc.l.PutSplitRule(ctx, store.ScopeTransaction, t.ID, t.HouseholdID, after.Rule.marshal(), sc.actor, s.now().Unix())
	} else {
		err = sc.l.DeleteSplitRule(ctx, store.ScopeTransaction, t.ID)
	}
	if err != nil {
		return err
	}
	if after.PaidBy != "" {
		err = sc.l.PutTransactionPayer(ctx, t.ID, t.HouseholdID, after.PaidBy)
	} else {
		err = sc.l.DeleteTransactionPayer(ctx, t.ID)
	}
	if err != nil {
		return err
	}
	return s.auditSharing(ctx, sc, t.HouseholdID, "update", sharingSnap(t.ID, before), sharingSnap(t.ID, after))
}

// ClearTransactionSharing removes the override and the payer of a Shared line (the payer: recorder or admin).
func (s *Service) ClearTransactionSharing(ctx context.Context, actor, transactionID string) error {
	return s.write(ctx, actor, func(sc scope) error {
		t, err := sc.sharedLine(ctx, transactionID)
		if err != nil {
			return err
		}
		before, err := sc.sharingOf(ctx, t.ID)
		if err != nil {
			return err
		}
		if before.PaidBy != "" && t.CreatedBy != actor && sc.admin(t.HouseholdID) != nil {
			return ErrForbidden
		}
		if before.Rule == nil && before.PaidBy == "" {
			return nil
		}
		return s.writeSharing(ctx, sc, t, before, Sharing{})
	})
}

// dropStaleSharing removes the override and payer of a line that no longer has a meaning for them: it moved to
// another Household or Account, stopped being Shared, or became a Personal charge.
func (s *Service) dropStaleSharing(ctx context.Context, sc scope, before, after store.TransactionRow) error {
	if before.HouseholdID == "" || before.OwnerUserID != "" {
		return nil // it never had any
	}
	if after.HouseholdID == before.HouseholdID && after.AccountID == before.AccountID && after.OwnerUserID == "" && after.ChargedUserID == "" {
		return nil
	}
	old, err := sc.sharingOf(ctx, before.ID)
	if err != nil || (old.Rule == nil && old.PaidBy == "") {
		return err
	}
	if err := sc.l.DeleteSplitRule(ctx, store.ScopeTransaction, before.ID); err != nil {
		return err
	}
	if err := sc.l.DeleteTransactionPayer(ctx, before.ID); err != nil {
		return err
	}
	return s.auditSharing(ctx, sc, before.HouseholdID, "delete", sharingSnap(before.ID, old), nil)
}

// absAmount is |minor| in currency.
func absAmount(minor int64, currency string) (money.Amount, error) {
	a, err := money.New(minor, currency)
	if err != nil || minor >= 0 {
		return a, err
	}
	return money.MulRatio(a, -1, 1)
}

// --- Guests

// Guest is a Member of a trip Household with a display name and no User account.
type Guest struct {
	ID          string
	HouseholdID string
	Name        string
	CreatedAt   time.Time
}

func guestOf(g store.GuestRow) Guest {
	return Guest{ID: g.ID, HouseholdID: g.HouseholdID, Name: g.Name, CreatedAt: time.Unix(g.CreatedAt, 0).UTC()}
}

// Guests lists a Household's Guests (Members).
func (s *Service) Guests(ctx context.Context, actor, householdID string) ([]Guest, error) {
	out := []Guest{}
	err := s.read(ctx, actor, func(sc scope) error {
		if err := sc.member(householdID); err != nil {
			return err
		}
		gs, err := sc.l.Guests(ctx, householdID, false)
		for _, g := range gs {
			out = append(out, guestOf(g))
		}
		return err
	})
	return out, err
}

// MaxGuests caps the Guests of one Household.
const MaxGuests = 100

// tripStart is when someone new on a trip starts to count: on from, or for "" from its beginning (ADR 0013 addendum).
// Never before the latest departure, which would reopen the balance of someone gone: an explicit earlier from is
// refused.
func (sc scope) tripStart(ctx context.Context, householdID string, from Date) (int64, error) {
	periods, err := sc.l.Periods(ctx, householdID)
	if err != nil {
		return 0, err
	}
	var departed int64
	for _, pr := range periods {
		departed = max(departed, pr.LeftAt)
	}
	if from == "" {
		return departed, nil
	}
	in := person{zone: sc.clock.zone(householdID)}
	if departed != 0 && string(from) < in.day(departed) {
		return 0, fmt.Errorf("%w: someone left on %s", ErrRuleBeforeDeparture, in.day(departed))
	}
	at, err := time.ParseInLocation(time.DateOnly, string(from), in.zone)
	if err != nil {
		return 0, invalid("from")
	}
	return at.Unix(), nil
}

// CreateGuest adds a Guest to a trip Household (Household admins), who shares its lines dated from on ("" for all).
func (s *Service) CreateGuest(ctx context.Context, actor, householdID, name string, from Date) (Guest, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 100 {
		return Guest{}, invalid("name")
	}
	if from != "" && !from.valid() {
		return Guest{}, invalid("from")
	}
	var g store.GuestRow
	err := s.write(ctx, actor, func(sc scope) error {
		if err := sc.admin(householdID); err != nil {
			return err
		}
		h, err := sc.l.Household(ctx, householdID)
		if err != nil {
			return notFound(err)
		}
		if HouseholdKind(h.Kind) != KindTrip {
			return invalid("Guests belong to trip Households")
		}
		existing, err := sc.l.Guests(ctx, householdID, false)
		if err != nil {
			return err
		}
		if len(existing) >= MaxGuests {
			return conflict("a Household has at most %d Guests", MaxGuests)
		}
		g = store.GuestRow{ID: newID(), HouseholdID: householdID, Name: name, CreatedBy: actor, CreatedAt: s.now().Unix()}
		if err := sc.l.InsertGuest(ctx, g); err != nil {
			return err
		}
		start, err := sc.tripStart(ctx, householdID, from)
		if err != nil {
			return err
		}
		return sc.l.StartPeriod(ctx, householdID, g.ID, start)
	})
	return guestOf(g), err
}

// RemoveGuest removes a Guest (Household admins) unless mayLeave refuses (409).
func (s *Service) RemoveGuest(ctx context.Context, actor, householdID, guestID string) error {
	return s.write(ctx, actor, func(sc scope) error {
		if err := sc.admin(householdID); err != nil {
			return err
		}
		g, err := sc.l.Guest(ctx, guestID)
		if err != nil || g.HouseholdID != householdID || g.DeletedAt != 0 {
			return ErrNotFound
		}
		if err := sc.mayLeave(ctx, householdID, guestID); err != nil {
			return err
		}
		if err := sc.l.EndPeriod(ctx, householdID, guestID, s.now().Unix()); err != nil {
			return err
		}
		return sc.l.SoftDeleteGuest(ctx, guestID, s.now().Unix())
	})
}
