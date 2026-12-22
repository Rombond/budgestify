package ledger

import (
	"context"
	"sort"

	"github.com/Rombond/budgestify/backend/internal/merchant"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/recurrence"
	"github.com/Rombond/budgestify/backend/internal/schedule"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Recurring charge suggestions (ADR 0016, ADR 0005). The pure internal/recurrence finds repeating Merchants in the
// lines the actor sees; nothing is created until they accept, a dismissed suggestion never returns for them, and an
// accepted one stays hidden while its charge is live. A line that settles a Due item is never evidence (it already
// belongs to a charge), nor is a Transfer leg, nor a line on an Account the actor cannot see (a Shared line recorded
// on another Member's personal Account). The lines of different category sets and ownerships are never mixed: the
// scope of a suggestion names them.

const (
	// chargeSuggestionDays is how far back lines are read: enough for two yearly occurrences.
	chargeSuggestionDays = 800
	// maxChargeCandidates caps the lines read; MaxChargeSuggestions the suggestions returned.
	maxChargeCandidates  = 20000
	MaxChargeSuggestions = 50
	sharedScopeLike      = "%:shared"
)

// ChargeSuggestion is a Recurring charge proposed from past lines. HouseholdID and Shared say whose charge it
// would be (as RecurringChargeInput); Scope identifies the set of lines (echo it back to accept or dismiss).
// Rule is anchored so that past lines fit its Due items; Next is where a charge starts that does not match past
// lines. PastLines is how many lines at most could be matched.
type ChargeSuggestion struct {
	Scope       string
	HouseholdID string
	Shared      bool
	MerchantKey string
	Merchant    string
	Sign        string
	AccountID   string
	Amount      money.Amount
	Fixed       bool
	CategoryID  string
	Rule        schedule.Rule
	Next        Date
	GraceDays   int
	Occurrences int
	First, Last Date
	PastLines   int
}

func chargeGroup(t store.TransactionRow) (group string, shared bool) {
	switch {
	case t.HouseholdID == "":
		return "personal", false
	case t.OwnerUserID == "":
		return "h:" + t.HouseholdID + ":shared", true
	}
	return "h:" + t.HouseholdID + ":own", false
}

type markKey struct{ scope, key, sign, account string }

// ChargeSuggestions lists them for the lines the actor sees (with householdID, only lines recorded in that
// Household; ErrNotFound for a non-Member), the latest series first.
func (s *Service) ChargeSuggestions(ctx context.Context, actor, householdID string) ([]ChargeSuggestion, error) {
	out := []ChargeSuggestion{}
	err := s.read(ctx, actor, func(sc scope) error {
		f := sc.filter()
		if householdID != "" {
			if err := sc.member(householdID); err != nil {
				return err
			}
			f.HouseholdID = householdID
		}
		today, _ := schedule.ParseDate(sc.clock.in(householdID))
		rows, err := sc.l.RecurringCandidates(ctx, f, today.AddDays(-chargeSuggestionDays).String(), maxChargeCandidates)
		if err != nil {
			return err
		}
		visible := map[string]bool{}
		byID := map[string]store.TransactionRow{}
		lines := make([]recurrence.Line, 0, len(rows))
		for _, r := range rows {
			ok, seen := visible[r.AccountID]
			if !seen {
				_, aerr := sc.account(ctx, r.AccountID, false)
				ok = aerr == nil
				visible[r.AccountID] = ok
			}
			if !ok {
				continue
			}
			g, _ := chargeGroup(r)
			byID[r.ID] = r
			lines = append(lines, recurrence.Line{ID: r.ID, Group: g, MerchantKey: r.MerchantKey, Date: r.Date, Minor: r.AmountMinor,
				Currency: r.Currency, AccountID: r.AccountID, CategoryID: r.CategoryID})
		}
		marks, err := sc.l.ChargeMarksOf(ctx, sc.actor, sharedScopeLike)
		if err != nil {
			return err
		}
		hidden := map[markKey]bool{}
		for _, m := range marks {
			hidden[markKey{m.Scope, m.MerchantKey, m.Sign, m.AccountID}] = true
		}
		for _, d := range recurrence.Detect(lines, today) {
			if hidden[markKey{d.Group, d.MerchantKey, d.Sign, d.AccountID}] {
				continue
			}
			amt, err := money.New(d.Minor, d.Currency)
			if err != nil {
				continue
			}
			first := byID[d.LineIDs[0]]
			_, shared := chargeGroup(first)
			out = append(out, ChargeSuggestion{Scope: d.Group, HouseholdID: first.HouseholdID, Shared: shared, MerchantKey: d.MerchantKey,
				Merchant: merchant.Label(d.MerchantKey), Sign: d.Sign, AccountID: d.AccountID, Amount: amt, Fixed: d.Fixed,
				CategoryID: d.CategoryID, Rule: d.Rule, Next: Date(d.Next.String()), GraceDays: d.GraceDays, Occurrences: d.Occurrences,
				First: Date(d.First.String()), Last: Date(d.Last.String()), PastLines: len(d.LineIDs)})
		}
		sort.SliceStable(out, func(i, j int) bool { return out[i].Last > out[j].Last })
		if len(out) > MaxChargeSuggestions {
			out = out[:MaxChargeSuggestions]
		}
		return nil
	})
	return out, err
}

// DismissChargeSuggestion hides a suggestion from the actor for good (ErrNotFound for an Account they cannot see).
func (s *Service) DismissChargeSuggestion(ctx context.Context, actor, scopeName, merchantKey, sign, accountID string) error {
	if scopeName == "" || len(scopeName) > 191 || merchantKey == "" || len(merchantKey) > 191 || (sign != "in" && sign != "out") {
		return invalid("scope, merchantKey, sign: required (sign is in or out)")
	}
	return s.write(ctx, actor, func(sc scope) error {
		if _, err := sc.account(ctx, accountID, false); err != nil {
			return err
		}
		return sc.l.PutChargeMark(ctx, store.ChargeMark{UserID: actor, Kind: store.MarkDismissed, Scope: scopeName, MerchantKey: merchantKey,
			Sign: sign, AccountID: accountID, CreatedAt: s.now().Unix()})
	})
}

// AcceptChargeInput accepts a suggestion: the Recurring charge to create (what the User edited), the suggestion's
// scope, Merchant key, sign and Account (they find the past lines and mark it accepted), MatchPast (settle the Due
// items the past lines fit) and CreateRule (a Categorisation rule "this Merchant, this sign" into the charge's
// category that also settles its Due items; needs a category, and a charge that is not private to a Member inside
// a Household, whose rule would have no set to live in: ErrInvalid before anything is written).
type AcceptChargeInput struct {
	Scope, MerchantKey, Sign, AccountID string
	Charge                              RecurringChargeInput
	MatchPast, CreateRule               bool
}

// AcceptChargeResult is what accepting did. RunID is the undoable run of MatchPast ("" when it settled nothing);
// Matched the Due items it settled; RuleCreated whether a rule was added (not when the set already has the very
// same one). MatchFailed: the charge (and rule) were committed but matching the past lines failed; the User can
// match Due items by hand.
type AcceptChargeResult struct {
	Charge      RecurringCharge
	RunID       string
	Matched     int
	RuleCreated bool
	MatchFailed bool
}

// AcceptChargeSuggestion creates the charge, its rule and the accepted mark in one write transaction (all or
// nothing), then matches the past lines in an undoable run (paged, so it commits on its own: its failure leaves the
// charge and answers with MatchFailed). It counts against the interactive runs' limit (ErrRateLimited).
func (s *Service) AcceptChargeSuggestion(ctx context.Context, actor string, in AcceptChargeInput) (AcceptChargeResult, error) {
	var res AcceptChargeResult
	if in.Scope == "" || len(in.Scope) > 191 || in.MerchantKey == "" || len(in.MerchantKey) > 191 || (in.Sign != "in" && in.Sign != "out") {
		return res, invalid("scope, merchantKey, sign: required (sign is in or out)")
	}
	if in.CreateRule && in.Charge.CategoryID == "" {
		return res, invalid("createRule: the charge needs a category")
	}
	release, ok := s.edits.reserve(actor, s.now())
	if !ok {
		return res, ErrRateLimited
	}
	var row store.RecurringChargeRow
	err := s.write(ctx, actor, func(sc scope) error {
		res = AcceptChargeResult{}
		if _, err := sc.account(ctx, in.AccountID, false); err != nil {
			return err
		}
		var err error
		if row, err = s.insertCharge(ctx, sc, actor, in.Charge); err != nil {
			return err
		}
		res.Charge = chargeOf(row, sc.clock.in(row.HouseholdID))
		if in.CreateRule {
			if row.OwnerUserID != "" && row.HouseholdID != "" {
				return invalid("createRule: a charge that is yours alone inside a household has no rule set; share it or leave the household out")
			}
			hh, owner := row.HouseholdID, ""
			if row.OwnerUserID != "" {
				hh, owner = "", actor
			}
			existing, err := sc.l.RulesOf(ctx, owner, hh)
			if err != nil {
				return err
			}
			key := merchant.Key(in.MerchantKey)
			if !hasMerchantRule(existing, key, in.Sign) {
				if _, err := s.insertRule(ctx, sc, actor, RuleInput{HouseholdID: hh, Name: row.Name, MerchantKey: key,
					Sign: Sign(in.Sign), CategoryID: row.CategoryID, ChargeID: row.ID}); err != nil {
					return err
				}
				res.RuleCreated = true
			}
		}
		return sc.l.PutChargeMark(ctx, store.ChargeMark{UserID: actor, Kind: store.MarkAccepted, Scope: in.Scope, MerchantKey: in.MerchantKey,
			Sign: in.Sign, AccountID: in.AccountID, ChargeID: row.ID, CreatedAt: s.now().Unix()})
	})
	if err != nil {
		release()
		return AcceptChargeResult{}, err
	}
	if in.MatchPast {
		r, err := s.matchPast(ctx, actor, row.ID, in)
		res.RunID, res.Matched = r.RunID, r.Settled
		res.MatchFailed = err != nil
	}
	return res, nil
}

// hasMerchantRule: a rule with exactly these conditions (the Merchant, the sign, nothing else) is there already,
// or one with any sign: whatever its category, the older one wins anyway.
func hasMerchantRule(rules []store.RuleRow, key, sign string) bool {
	for _, r := range rules {
		if r.MerchantKey == key && (r.Sign == sign || r.Sign == string(SignAny)) && r.Contains == "" && r.StartsWith == "" &&
			r.AccountID == "" && r.MinMinor == nil && r.MaxMinor == nil {
			return true
		}
	}
	return false
}

// matchPast settles, in one undoable run (mode groups, kind match_past), the Due items of charge chargeID that the
// actor's past lines of the Merchant, sign and Account fit. Lines keep their category; the run records them as they
// are so that an undo only unmatches the Due items.
func (s *Service) matchPast(ctx context.Context, actor, chargeID string, in AcceptChargeInput) (RunResult, error) {
	st := &runState{actor: actor, mode: RunGroups, kind: RunKindMatchPast}
	err := s.pages(ctx, st, func(sc scope) store.TransactionFilter {
		f := sc.filter()
		f.MerchantKey, f.Sign, f.AccountID = in.MerchantKey, in.Sign, in.AccountID
		return f
	}, func(sc scope, _ *ruleBook, row store.TransactionRow) error {
		c, err := sc.l.RecurringCharge(ctx, chargeID)
		if err != nil {
			return err
		}
		if !matchable(row, c) {
			st.res.Skipped++
			return nil
		}
		d, err := s.settleDueOn(ctx, sc, row, chargeID)
		if err != nil {
			return err
		}
		if d == "" {
			return nil
		}
		if err := s.startRun(ctx, sc, st); err != nil {
			return err
		}
		st.res.Settled++
		return sc.l.InsertRunLine(ctx, store.RunLineRow{RunID: st.id, TransactionID: row.ID, BeforeCategoryID: row.CategoryID,
			BeforeSource: row.CategorySource, AfterCategoryID: row.CategoryID, AfterSource: row.CategorySource, Stamp: row.UpdatedAt,
			SettledChargeID: chargeID, SettledDate: d})
	})
	st.res.RunID, st.res.Truncated = st.id, st.truncated
	return st.res, err
}
