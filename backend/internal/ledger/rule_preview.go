package ledger

import (
	"context"
	"sort"

	"github.com/Rombond/budgestify/backend/internal/matching"
	"github.com/Rombond/budgestify/backend/internal/merchant"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Rule preview and suggested rules (ADR 0016, ADR 0011). Both only read: a preview shows which of the lines of a
// rule's own set (a Household's lines, or the actor's personal lines) a set of conditions would match, a suggestion
// is a Merchant that the actor always categorises the same way and that no rule covers yet.

const (
	// previewPages bounds the scan of one preview (previewPages * applyPage lines); Truncated says it stopped.
	previewPages = 20
	// PreviewSamples is how many matching lines a preview shows.
	PreviewSamples = 5
	// MinSuggestedRuleLines and MinSuggestedRuleAgreement are what a Merchant needs to become a suggested rule: at
	// least that many categorised lines, with at least that percentage in one category.
	MinSuggestedRuleLines     = 5
	MinSuggestedRuleAgreement = 90
	// MaxSuggestedRules caps one answer (the largest first).
	MaxSuggestedRules = 20
)

// RulePreview is what conditions would match: Matches live lines of the rule's set, of which Uncategorised have no
// category (those a rule could fill). Truncated: the scan stopped at its bound.
type RulePreview struct {
	Matches, Uncategorised int
	Samples                []Transaction
	Truncated              bool
}

// PreviewRule evaluates the conditions of in (its category and charge are ignored) on the lines of the set of
// in.HouseholdID ("" = the actor's personal lines) that the actor can see, never Transfer legs. The same
// validation as a rule applies to the conditions; ErrNotFound for a non-Member.
func (s *Service) PreviewRule(ctx context.Context, actor string, in RuleInput) (RulePreview, error) {
	res := RulePreview{Samples: []Transaction{}}
	if _, ok := s.previews.reserve(actor, s.now()); !ok {
		return res, ErrRateLimited
	}
	err := s.read(ctx, actor, func(sc scope) error {
		household, owner := in.HouseholdID, actor
		if household != "" {
			if err := sc.member(household); err != nil {
				return err
			}
			owner = ""
		}
		row, err := s.ruleRow(ctx, sc, in, household, owner, true)
		if err != nil {
			return err
		}
		rule := matchingRule(row)
		f := sc.filter()
		f.HouseholdID, f.PersonalOnly, f.MerchantKey = household, household == "", row.MerchantKey
		f.Limit = applyPage
		for page := 0; ; page++ {
			if page >= previewPages {
				res.Truncated = true
				return nil
			}
			lines, err := sc.l.Transactions(ctx, f)
			if err != nil {
				return err
			}
			for _, t := range lines {
				if t.TransferID != "" || !ruleMatchesRow(rule, t) {
					continue
				}
				res.Matches++
				if t.CategoryID == "" {
					res.Uncategorised++
				}
				if len(res.Samples) < PreviewSamples {
					res.Samples = append(res.Samples, transactionOf(t))
				}
			}
			if len(lines) < applyPage {
				return nil
			}
			f.AfterDate, f.AfterID = lines[len(lines)-1].Date, lines[len(lines)-1].ID
		}
	})
	return res, err
}

// SuggestedRule is a Merchant whose lines (outflows or inflows, apart) the actor categorised the same way at least
// MinSuggestedRuleLines times, with at least MinSuggestedRuleAgreement percent in one category, and no rule of that
// set already names. HouseholdID "" is the personal set.
type SuggestedRule struct {
	HouseholdID, MerchantKey, Merchant, Sign, CategoryID string
	Count, Agreement                                     int // Count: categorised lines of the Merchant; Agreement: percent in CategoryID
	Uncategorised                                        int // lines of the Merchant still waiting
}

// SuggestedRules lists them for the sets the actor sees (with householdID, only that Household's), most
// examples first. Learning is scoped like suggestions (ADR 0004): only lines the actor sees, per category set.
func (s *Service) SuggestedRules(ctx context.Context, actor, householdID string) ([]SuggestedRule, error) {
	out := []SuggestedRule{}
	err := s.read(ctx, actor, func(sc scope) error {
		f := sc.filter()
		sets := append([]string{""}, sc.householdIDs()...)
		if householdID != "" {
			if err := sc.member(householdID); err != nil {
				return err
			}
			f.HouseholdID, sets = householdID, []string{householdID}
		}
		covered := map[string]bool{}
		for _, h := range sets {
			rules, err := sc.l.RulesOf(ctx, actor, h)
			if err != nil {
				return err
			}
			for _, r := range rules {
				if r.MerchantKey == "" {
					continue
				}
				for _, sg := range []string{"in", "out"} {
					if r.Sign == string(SignAny) || r.Sign == sg {
						covered[h+"\x00"+r.MerchantKey+"\x00"+sg] = true
					}
				}
			}
		}
		rows, err := sc.l.LearnedMerchants(ctx, f)
		if err != nil {
			return err
		}
		type gk struct{ household, key, sign string }
		type agg struct {
			total int
			by    map[string]int
		}
		groups := map[gk]*agg{}
		for _, r := range rows {
			k := gk{r.HouseholdID, r.Key, r.Sign}
			a := groups[k]
			if a == nil {
				a = &agg{by: map[string]int{}}
				groups[k] = a
			}
			a.total += r.N
			a.by[r.CategoryID] += r.N
		}
		waiting := map[gk]int{}
		pending, err := sc.l.UncategorisedGroups(ctx, f)
		if err != nil {
			return err
		}
		for _, g := range pending {
			waiting[gk{g.HouseholdID, g.MerchantKey, g.Sign}] += g.N
		}
		for k, a := range groups {
			if a.total < MinSuggestedRuleLines || covered[k.household+"\x00"+k.key+"\x00"+k.sign] {
				continue
			}
			top, n := "", 0
			for id, c := range a.by {
				if c > n || (c == n && id < top) {
					top, n = id, c
				}
			}
			if n*100 < MinSuggestedRuleAgreement*a.total {
				continue
			}
			out = append(out, SuggestedRule{HouseholdID: k.household, MerchantKey: k.key, Merchant: merchant.Label(k.key), Sign: k.sign,
				CategoryID: top, Count: a.total, Agreement: n * 100 / a.total, Uncategorised: waiting[k]})
		}
		sort.Slice(out, func(i, j int) bool {
			a, b := out[i], out[j]
			if a.Count != b.Count {
				return a.Count > b.Count
			}
			if a.MerchantKey != b.MerchantKey {
				return a.MerchantKey < b.MerchantKey
			}
			return a.Sign < b.Sign
		})
		if len(out) > MaxSuggestedRules {
			out = out[:MaxSuggestedRules]
		}
		return nil
	})
	return out, err
}

// ruleMatchesRow is rule.Matches on a stored line.
func ruleMatchesRow(rule matching.Rule, t store.TransactionRow) bool {
	return rule.Matches(matching.Line{Description: t.Description, MerchantKey: t.MerchantKey, Minor: t.AmountMinor,
		Currency: t.Currency, AccountID: t.AccountID})
}
