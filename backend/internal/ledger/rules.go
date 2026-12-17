package ledger

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/Rombond/budgestify/backend/internal/matching"
	"github.com/Rombond/budgestify/backend/internal/merchant"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/schedule"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Categorisation rules (ADR 0011). A rule is owned like a Category: by a Household (its Members share it) or by
// one User (personal). Its conditions are plain, case-insensitive text (contains, starts with), a Merchant (exact key), an Account, the
// sign and a bound on the absolute amount; its action sets the category of a line and, optionally, settles the
// nearest open Due item of a Recurring charge with it. The rules of an owner are tried in position order, the
// first match wins. A rule only ever fills an empty category: a category a User set is never overwritten, and
// Transfer legs are never categorised. A Household's rules apply to the lines of that Household (Shared ones
// and Members' own lines recorded in it); a personal rule to the owner's lines outside any Household.

// MaxRules caps the rules of one owner.
const MaxRules = 500

// Sign of a Rule's amount condition.
type Sign string

// Signs.
const (
	SignAny Sign = matching.SignAny
	SignIn  Sign = matching.SignIn
	SignOut Sign = matching.SignOut
)

// Rule is a Categorisation rule. HouseholdID "" means personal (OwnerUserID). AmountMin and AmountMax bound a
// line's absolute amount (nil: unbounded), in one currency.
type Rule struct {
	ID          string
	HouseholdID string
	OwnerUserID string
	Name        string
	Position    int
	Contains    string
	StartsWith  string
	MerchantKey string
	AccountID   string
	Sign        Sign
	AmountMin   *money.Amount
	AmountMax   *money.Amount
	CategoryID  string
	ChargeID    string
	// ShareWith: a personal rule also shares the line with this Household, where its category then is.
	ShareWith string
	CreatedBy string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// RuleInput creates or replaces a Rule. HouseholdID is read on create only ("" = personal); a rule never moves.
// At least one condition is required (ErrInvalid). CategoryID must be a category of the rule's owner; ChargeID,
// when set, a Recurring charge of the actor's visible ones owned by the same owner. Sign "" is any.
type RuleInput struct {
	HouseholdID string
	Name        string
	Contains    string
	StartsWith  string
	MerchantKey string // exact Merchant (normalised on save)
	AccountID   string
	Sign        Sign
	AmountMin   *money.Amount
	AmountMax   *money.Amount
	CategoryID  string
	ChargeID    string
	ShareWith   string // personal rules only: the Household to share the line with
}

// ApplyResult is what ApplyRules did (see RunResult).
type ApplyResult = RunResult

func categorisationRule(r store.RuleRow) Rule {
	out := Rule{ID: r.ID, HouseholdID: r.HouseholdID, OwnerUserID: r.OwnerUserID, Name: r.Name, Position: r.Position,
		Contains: r.Contains, StartsWith: r.StartsWith, MerchantKey: r.MerchantKey, AccountID: r.AccountID, Sign: Sign(r.Sign), CategoryID: r.CategoryID,
		ChargeID: r.ChargeID, ShareWith: r.ShareHouseholdID, CreatedBy: r.CreatedBy, CreatedAt: time.Unix(r.CreatedAt, 0).UTC(), UpdatedAt: time.Unix(r.UpdatedAt, 0).UTC()}
	bound := func(v *int64) *money.Amount {
		if v == nil {
			return nil
		}
		a, err := money.New(*v, r.AmountCurrency)
		if err != nil {
			return nil
		}
		return &a
	}
	out.AmountMin, out.AmountMax = bound(r.MinMinor), bound(r.MaxMinor)
	return out
}

func matchingRule(r store.RuleRow) matching.Rule {
	return matching.Rule{ID: r.ID, Contains: r.Contains, StartsWith: r.StartsWith, MerchantKey: r.MerchantKey, AccountID: r.AccountID, Sign: r.Sign,
		AmountCurrency: r.AmountCurrency, MinMinor: r.MinMinor, MaxMinor: r.MaxMinor}
}

// rule reads a Rule the actor can see: their own, or one of their Households'.
func (sc scope) rule(ctx context.Context, id string) (store.RuleRow, error) {
	r, err := sc.l.Rule(ctx, id)
	if err != nil {
		return r, notFound(err)
	}
	if !sc.seesAccount(r.OwnerUserID, r.HouseholdID) {
		return r, ErrNotFound
	}
	return r, nil
}

// ruleRow checks in and builds the row (owner, id, position and stamps are left to the caller). owner/household
// are the rule's, already checked.
func (s *Service) ruleRow(ctx context.Context, sc scope, in RuleInput, household, owner string, conditionsOnly bool) (store.RuleRow, error) {
	var r store.RuleRow
	name := strings.TrimSpace(in.Name)
	contains, starts := strings.TrimSpace(in.Contains), strings.TrimSpace(in.StartsWith)
	mkey := merchant.Key(strings.TrimSpace(in.MerchantKey))
	sign := in.Sign
	if sign == "" {
		sign = SignAny
	}
	switch {
	case (name == "" && !conditionsOnly) || !validText(name, 191):
		return r, invalid("name")
	case !validText(contains, 191):
		return r, invalid("contains")
	case !validText(starts, 191):
		return r, invalid("startsWith")
	case strings.TrimSpace(in.MerchantKey) != "" && mkey == "":
		return r, invalid("merchantKey: no letter")
	case sign != SignAny && sign != SignIn && sign != SignOut:
		return r, invalid("sign")
	case in.CategoryID == "" && !conditionsOnly:
		return r, invalid("categoryId: required")
	}
	row := store.RuleRow{HouseholdID: household, OwnerUserID: owner, Name: name, Contains: contains, StartsWith: starts,
		MerchantKey: mkey, AccountID: in.AccountID, Sign: string(sign), CategoryID: in.CategoryID, ChargeID: in.ChargeID, ShareHouseholdID: in.ShareWith}
	if in.ShareWith != "" {
		if owner == "" || owner != sc.actor {
			return r, invalid("shareWithHouseholdId: only a personal rule shares, its User's own lines")
		}
		if err := sc.member(in.ShareWith); err != nil {
			return r, err
		}
		if in.ChargeID != "" {
			return r, invalid("chargeId: not with shareWithHouseholdId")
		}
	}
	for _, b := range []struct {
		a   *money.Amount
		dst **int64
		n   string
	}{{in.AmountMin, &row.MinMinor, "amountMin"}, {in.AmountMax, &row.MaxMinor, "amountMax"}} {
		if b.a == nil {
			continue
		}
		if b.a.Minor() < 0 {
			return r, invalid("%s: must not be negative", b.n)
		}
		if row.AmountCurrency != "" && row.AmountCurrency != b.a.Currency().Code() {
			return r, invalid("amountMax: not in the currency of amountMin")
		}
		row.AmountCurrency = b.a.Currency().Code()
		m := b.a.Minor()
		*b.dst = &m
	}
	if row.MinMinor != nil && row.MaxMinor != nil && *row.MinMinor > *row.MaxMinor {
		return r, invalid("amountMin: above amountMax")
	}
	if !matchingRule(row).Constrains() {
		return r, invalid("conditions: set at least one")
	}
	if in.AccountID != "" {
		acc, err := sc.account(ctx, in.AccountID, false)
		if err != nil {
			return r, err
		}
		// a Household rule names that Household's joint Accounts, a personal rule the User's own: never another
		// Member's personal Account, which the rule would let the Household learn about
		if (household != "" && acc.HouseholdID != household) || (household == "" && (acc.HouseholdID != "" || acc.OwnerUserID != owner)) {
			return r, invalid("accountId: not an account of this rule's household (or personal set)")
		}
	}
	if conditionsOnly {
		return row, nil
	}
	c, err := sc.category(ctx, in.CategoryID)
	if err != nil {
		return r, err
	}
	if in.ShareWith != "" {
		// the line will be in that Household: so is its category
		if c.HouseholdID != in.ShareWith {
			return r, invalid("categoryId: not a category of the household the line is shared with")
		}
	} else if c.HouseholdID != household || (household == "" && c.OwnerUserID != owner) {
		return r, invalid("categoryId: not a category of this rule's household (or personal set)")
	}
	if in.ChargeID != "" {
		ch, err := sc.charge(ctx, in.ChargeID, false)
		if err != nil {
			return r, err
		}
		if (household != "" && (ch.HouseholdID != household || ch.OwnerUserID != "")) || (household == "" && ch.OwnerUserID != owner) {
			return r, invalid("chargeId: not a recurring charge of this rule's household (or personal set)")
		}
	}
	return row, nil
}

// CreateRule adds a rule at the end of its owner's list. A Household rule needs membership (ErrNotFound
// otherwise); any Member may manage it, as Shared Recurring charges.
func (s *Service) CreateRule(ctx context.Context, actor string, in RuleInput) (Rule, error) {
	var row store.RuleRow
	err := s.write(ctx, actor, func(sc scope) (err error) {
		row, err = s.insertRule(ctx, sc, actor, in)
		return err
	})
	return categorisationRule(row), err
}

// insertRule is CreateRule inside a write scope.
func (s *Service) insertRule(ctx context.Context, sc scope, actor string, in RuleInput) (store.RuleRow, error) {
	var row store.RuleRow
	household, owner := in.HouseholdID, ""
	if household == "" {
		owner = actor
	} else if err := sc.member(household); err != nil {
		return row, err
	}
	row, err := s.ruleRow(ctx, sc, in, household, owner, false)
	if err != nil {
		return row, err
	}
	existing, err := sc.l.RulesOf(ctx, owner, household)
	if err != nil {
		return row, err
	}
	if len(existing) >= MaxRules {
		return row, conflict("too many rules (at most %d)", MaxRules)
	}
	now := s.now().Unix()
	pos := 0
	for _, e := range existing {
		pos = max(pos, e.Position+1)
	}
	row.ID, row.Position, row.CreatedBy, row.CreatedAt, row.UpdatedAt = newID(), pos, actor, now, now
	return row, sc.l.InsertRule(ctx, row)
}

// Rules lists the rules actor can see: with a householdID that Household's (ErrNotFound for a non-Member),
// otherwise their personal rules then each of their Households', each in priority order.
func (s *Service) Rules(ctx context.Context, actor, householdID string) ([]Rule, error) {
	out := []Rule{}
	err := s.read(ctx, actor, func(sc scope) error {
		type owner struct{ user, household string }
		owners := []owner{{user: actor}}
		for _, h := range sc.householdIDs() {
			owners = append(owners, owner{household: h})
		}
		if householdID != "" {
			if err := sc.member(householdID); err != nil {
				return err
			}
			owners = []owner{{household: householdID}}
		}
		for _, o := range owners {
			rows, err := sc.l.RulesOf(ctx, o.user, o.household)
			if err != nil {
				return err
			}
			for _, r := range rows {
				out = append(out, categorisationRule(r))
			}
		}
		return nil
	})
	return out, err
}

// UpdateRule replaces a rule's conditions and action (its owner and position stay).
func (s *Service) UpdateRule(ctx context.Context, actor, id string, in RuleInput) (Rule, error) {
	var row store.RuleRow
	err := s.write(ctx, actor, func(sc scope) error {
		before, err := sc.rule(ctx, id)
		if err != nil {
			return err
		}
		if row, err = s.ruleRow(ctx, sc, in, before.HouseholdID, before.OwnerUserID, false); err != nil {
			return err
		}
		row.ID, row.Position, row.CreatedBy, row.CreatedAt, row.UpdatedAt = before.ID, before.Position, before.CreatedBy, before.CreatedAt, s.now().Unix()
		return sc.l.UpdateRule(ctx, row)
	})
	return categorisationRule(row), err
}

// DeleteRule removes a rule; lines it categorised keep their category.
func (s *Service) DeleteRule(ctx context.Context, actor, id string) error {
	return s.write(ctx, actor, func(sc scope) error {
		if _, err := sc.rule(ctx, id); err != nil {
			return err
		}
		return notFound(sc.l.DeleteRule(ctx, id))
	})
}

// ReorderRules sets the priority of one owner's rules (a Household's, or the actor's personal ones with
// householdID ""). ids lists every rule of that owner exactly once, first = highest priority (ErrInvalid
// otherwise).
func (s *Service) ReorderRules(ctx context.Context, actor, householdID string, ids []string) ([]Rule, error) {
	out := []Rule{}
	err := s.write(ctx, actor, func(sc scope) error {
		if householdID != "" {
			if err := sc.member(householdID); err != nil {
				return err
			}
		}
		rows, err := sc.l.RulesOf(ctx, actor, householdID)
		if err != nil {
			return err
		}
		byID := map[string]store.RuleRow{}
		for _, r := range rows {
			byID[r.ID] = r
		}
		if len(ids) != len(rows) {
			return invalid("ruleIds: list every rule exactly once")
		}
		now := s.now().Unix()
		seen := map[string]bool{}
		for i, id := range ids {
			r, ok := byID[id]
			if !ok || seen[id] {
				return invalid("ruleIds: list every rule exactly once")
			}
			seen[id] = true
			if err := sc.l.SetRulePosition(ctx, id, i, now); err != nil {
				return err
			}
			r.Position = i
			out = append(out, categorisationRule(r))
		}
		return nil
	})
	return out, err
}

// ruleBook caches the rules of each owner for the length of one transaction.
type ruleBook struct {
	l     store.Ledger
	cache map[string][]store.RuleRow
	// skipSharing passes over the rules that share the line: the next matching one applies.
	skipSharing bool
}

func newRuleBook(l store.Ledger) *ruleBook {
	return &ruleBook{l: l, cache: map[string][]store.RuleRow{}}
}

// forLine is the rules that apply to t, in priority order.
func (b *ruleBook) forLine(ctx context.Context, t store.TransactionRow) ([]store.RuleRow, error) {
	key, user, household := "h:"+t.HouseholdID, "", t.HouseholdID
	if household == "" {
		key, user = "u:"+t.OwnerUserID, t.OwnerUserID
	}
	if rows, ok := b.cache[key]; ok {
		return rows, nil
	}
	rows, err := b.l.RulesOf(ctx, user, household)
	b.cache[key] = rows
	return rows, err
}

// pick is the first rule that categorises t, nil when t has a category already, is a Transfer leg or matches none.
func (b *ruleBook) pick(ctx context.Context, t store.TransactionRow) (*store.RuleRow, error) {
	if t.CategoryID != "" || t.TransferID != "" {
		return nil, nil
	}
	rows, err := b.forLine(ctx, t)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	rules := make([]matching.Rule, 0, len(rows))
	for _, r := range rows {
		if b.skipSharing && r.ShareHouseholdID != "" {
			continue
		}
		rules = append(rules, matchingRule(r))
	}
	m, ok := matching.Apply(rules, matching.Line{Description: t.Description, MerchantKey: t.MerchantKey, Minor: t.AmountMinor, Currency: t.Currency, AccountID: t.AccountID})
	if !ok {
		return nil, nil
	}
	for i := range rows {
		if rows[i].ID == m.ID {
			return &rows[i], nil
		}
	}
	return nil, nil
}

// settleDueOn matches the stored line t to the open Due item of the rule's charge nearest to its date, within the
// charge's grace period either side. It does nothing (and returns no date) when the charge is gone, archived, or
// t is not matchable to it, or when no such Due item is open. It returns the date of the Due item it settled.
func (s *Service) settleDueOn(ctx context.Context, sc scope, t store.TransactionRow, chargeID string) (string, error) {
	c, err := sc.l.RecurringCharge(ctx, chargeID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && (c.DeletedAt != 0 || c.Archived || !matchable(t, c))) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	d, ok := civil(Date(t.Date))
	if !ok {
		return "", nil
	}
	if _, err := sc.l.DueItemOfTransaction(ctx, t.ID); err == nil {
		return "", nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return "", err
	}
	dates, err := schedule.Occurrences(ruleOf(c), d.AddDays(-c.GraceDays), d.AddDays(c.GraceDays))
	if err != nil {
		return "", nil
	}
	sort.SliceStable(dates, func(i, j int) bool {
		a, b := dates[i].DaysUntil(d), dates[j].DaysUntil(d)
		if a < 0 {
			a = -a
		}
		if b < 0 {
			b = -b
		}
		return a < b
	})
	for _, od := range dates {
		stored, err := sc.l.DueItem(ctx, c.ID, od.String())
		switch {
		case errors.Is(err, store.ErrNotFound):
			return od.String(), s.putDue(ctx, sc, c, nil, store.DueItemRow{ChargeID: c.ID, Date: od.String(), TransactionID: t.ID}, "match")
		case err != nil:
			return "", err
		case !stored.Skipped && !matched(&stored, c): // a stale link: free to take
			return od.String(), s.putDue(ctx, sc, c, &stored, store.DueItemRow{ChargeID: c.ID, Date: od.String(), TransactionID: t.ID}, "match")
		}
	}
	return "", nil
}

// settleDue is settleDueOn reporting whether a Due item was settled.
func (s *Service) settleDue(ctx context.Context, sc scope, t store.TransactionRow, chargeID string) (bool, error) {
	d, err := s.settleDueOn(ctx, sc, t, chargeID)
	return d != "" && err == nil, err
}

// applyPage is how many lines ApplyRules reads at a time; applyMaxPages bounds one call (applyPage * applyMaxPages
// lines scanned, so lines no rule matches never starve older ones within that bound).
var applyPage = 1000

var applyMaxPages = 100

const (
	// appliesPerWindow calls of ApplyRules per User per appliesWindow (ErrRateLimited beyond), in memory.
	appliesPerWindow = 5
	// editsPerWindow runs of the interactive modes (groups, lines) per User per appliesWindow: ordinary review
	// clicks, far above what a person does, only a guard against a loop.
	editsPerWindow = 120
	appliesWindow  = time.Minute
	// previewsPerWindow rule previews per User per appliesWindow: a live preview while typing, each a bounded scan.
	previewsPerWindow = 30
)
