package ledger

import (
	"context"
	"slices"
	"sort"
	"strings"

	"github.com/Rombond/budgestify/backend/internal/categorise"
	"github.com/Rombond/budgestify/backend/internal/merchant"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Suggested subcategories (ADR 0022): the model tells finer kinds of spending apart than the default categories do.
// One is proposed once a category has enough lines of it, and only created when a User accepts.

const (
	// MinSubcategoryLines is how many lines make a subcategory worth proposing.
	MinSubcategoryLines = 5
	// MaxSubcategorySuggestions caps the list, the largest first.
	MaxSubcategorySuggestions = 6
	subcategorySamples        = 3
)

// SubcategorySuggestion proposes to split a category of one set: Key names the subcategory (a seed key), ParentID is the
// category its lines are in now. Totals are signed sums, one per currency; Merchants the most frequent ones.
type SubcategorySuggestion struct {
	HouseholdID, Key, Name, ParentID string
	Count                            int
	Totals                           []money.Amount
	Merchants                        []string
	lines                            []string
}

// SubcategorySuggestions lists what the actor could split in every category set they see, or in a Household's only.
func (s *Service) SubcategorySuggestions(ctx context.Context, actor, householdID string) ([]SubcategorySuggestion, error) {
	var out []SubcategorySuggestion
	err := s.read(ctx, actor, func(sc scope) (err error) {
		sets := append([]string{""}, sc.householdIDs()...)
		if householdID != "" {
			if err := sc.member(householdID); err != nil {
				return err
			}
			sets = []string{householdID}
		}
		out, err = sc.subcategories(ctx, sets)
		return err
	})
	if len(out) > MaxSubcategorySuggestions {
		out = out[:MaxSubcategorySuggestions]
	}
	return out, err
}

func (sc scope) subcategories(ctx context.Context, sets []string) ([]SubcategorySuggestion, error) {
	out := []SubcategorySuggestion{}
	declined, err := sc.l.SubcategoryDismissals(ctx, sc.actor)
	if err != nil {
		return nil, err
	}
	for _, set := range sets {
		owner := ""
		if set == "" {
			owner = sc.actor
		}
		cats, err := sc.l.Categories(ctx, set, owner)
		if err != nil {
			return nil, err
		}
		seedOfID, has := map[string]string{}, map[string]bool{}
		for _, c := range cats {
			if c.SeedKey != "" {
				seedOfID[c.ID], has[c.SeedKey] = c.SeedKey, true
			}
		}
		f := sc.filter()
		f.HouseholdID, f.PersonalOnly, f.ExcludeTransfers = set, set == "", true
		lines, err := sc.l.Transactions(ctx, f)
		if err != nil {
			return nil, err
		}
		inParent, found := map[string]int{}, map[string]*subcategoryLines{}
		for _, t := range lines {
			parent := seedOfID[t.CategoryID]
			if parent == "" || set == "" && t.OwnerUserID != sc.actor {
				continue
			}
			inParent[parent]++
			g := categorise.Read(t.Description)
			if g.Label != parent || g.SubP < categorise.SureSub {
				continue
			}
			sub := found[g.Sub]
			if sub == nil {
				sub = &subcategoryLines{parentID: t.CategoryID, sums: map[string]int64{}, merchants: map[string]int{}}
				found[g.Sub] = sub
			}
			sub.ids = append(sub.ids, t.ID)
			sub.sums[t.Currency] += t.AmountMinor
			sub.merchants[merchant.Label(t.MerchantKey)]++
		}
		for _, d := range subCategories {
			sub := found[d.key]
			// a category that holds nothing else gains nothing from being split
			if sub == nil || len(sub.ids) < MinSubcategoryLines || len(sub.ids)*10 > inParent[d.parent]*9 || has[d.key] ||
				declined[[2]string{set, d.key}] || slices.ContainsFunc(cats, func(c store.CategoryRow) bool {
				return strings.EqualFold(strings.TrimSpace(c.Name), d.en) || strings.EqualFold(strings.TrimSpace(c.Name), d.fr)
			}) {
				continue
			}
			s := SubcategorySuggestion{HouseholdID: set, Key: d.key, Name: d.en, ParentID: sub.parentID, Count: len(sub.ids),
				Merchants: sub.topMerchants(), Totals: []money.Amount{}, lines: sub.ids}
			for cur, sum := range sub.sums {
				a, err := money.New(sum, cur)
				if err != nil {
					return nil, err
				}
				s.Totals = append(s.Totals, a)
			}
			sort.Slice(s.Totals, func(i, j int) bool { return s.Totals[i].Currency().Code() < s.Totals[j].Currency().Code() })
			out = append(out, s)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	return out, nil
}

type subcategoryLines struct {
	parentID  string
	ids       []string
	sums      map[string]int64
	merchants map[string]int
}

func (l subcategoryLines) topMerchants() []string {
	out := []string{}
	for m := range l.merchants {
		if m != "" {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if l.merchants[out[i]] != l.merchants[out[j]] {
			return l.merchants[out[i]] > l.merchants[out[j]]
		}
		return out[i] < out[j]
	})
	return out[:min(len(out), subcategorySamples)]
}

// AcceptSubcategory creates a suggested subcategory and moves its lines there, as a run the User can undo (the category
// stays). The lines are the User's choice from then on: later lines of these Merchants follow. ErrConflict when the
// suggestion no longer holds.
func (s *Service) AcceptSubcategory(ctx context.Context, actor, householdID, key string) (Category, RunResult, error) {
	var cat store.CategoryRow
	var ids []string
	err := s.write(ctx, actor, func(sc scope) error {
		if householdID != "" {
			if err := sc.member(householdID); err != nil {
				return err
			}
		}
		all, err := sc.subcategories(ctx, []string{householdID})
		if err != nil {
			return err
		}
		i := slices.IndexFunc(all, func(x SubcategorySuggestion) bool { return x.Key == key })
		if i < 0 {
			return conflict("this suggestion no longer holds")
		}
		u, err := sc.l.UserLocale(ctx, actor)
		if err != nil {
			return err
		}
		now := s.now().Unix()
		ids = all[i].lines
		cat = store.CategoryRow{ID: newID(), HouseholdID: householdID, ParentID: all[i].ParentID, SeedKey: key, Name: SeedName(key, u),
			Kind: string(KindExpense), CreatedAt: now, UpdatedAt: now}
		if householdID == "" {
			cat.OwnerUserID = actor
		}
		return sc.l.InsertCategory(ctx, cat)
	})
	if err != nil {
		return Category{}, RunResult{}, err
	}
	st := &runState{actor: actor, household: householdID, mode: RunLines, replaceAuto: true, replaceUser: true}
	err = s.runLines(ctx, st, cat, ids)
	st.res.RunID = st.id
	return categoryOf(cat), st.res, err
}

// DismissSubcategory declines a suggested subcategory: it is not proposed to the actor again.
func (s *Service) DismissSubcategory(ctx context.Context, actor, householdID, key string) error {
	if d, ok := seedOf(key); !ok || !slices.Contains(subCategories, d) {
		return invalid("key: not a suggested subcategory")
	}
	return s.write(ctx, actor, func(sc scope) error {
		if householdID != "" {
			if err := sc.member(householdID); err != nil {
				return err
			}
		}
		return sc.l.DismissSubcategory(ctx, actor, householdID, key, s.now().Unix())
	})
}
