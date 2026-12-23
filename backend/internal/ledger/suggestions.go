package ledger

import (
	"context"
	"slices"
	"sort"

	"github.com/Rombond/budgestify/backend/internal/categorise"
	"github.com/Rombond/budgestify/backend/internal/merchant"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Category suggestions (ADR 0016). The ledger gathers the evidence and the pure internal/categorise ranks it;
// nothing here changes a line. Learning is scoped like visibility (ADR 0004): only lines the actor can see count
// (their own, and Shared lines of their Households), and each category set learns from its own lines only: a
// Household's categories from lines recorded in that Household, the personal ones from lines outside any
// Household. Another Member's private lines are never evidence.

// MaxSuggestionGroups caps the groups one call returns (the largest first).
const MaxSuggestionGroups = 200

// SuggestionSamples is how many example lines a group carries.
const SuggestionSamples = 3

// CategorySuggestion is a proposed category (see categorise.Suggestion).
type CategorySuggestion = categorise.Suggestion

// SuggestionGroup is the uncategorised lines of one category set that share a Merchant and a sign, with the
// best suggestion for them. HouseholdID "" is the personal set. Totals are signed sums, one per currency.
type SuggestionGroup struct {
	HouseholdID      string
	MerchantKey      string
	Merchant         string
	Sign             string // in | out
	Count            int
	Totals           []money.Amount
	From, To         Date
	Samples          []Transaction
	Suggestion       *CategorySuggestion
	Alternatives     []CategorySuggestion
	PossibleTransfer bool
	Ignored          bool // by the actor: listed last, not counted
}

// Suggestions is the review list: the groups of uncategorised lines the actor sees that share a recurring
// Merchant (the largest first), possible Transfers apart, and the number of lines to review in them.
type Suggestions struct {
	// Truncated: more groups exist than MaxSuggestionGroups, the smallest are left out.
	Truncated     bool
	Uncategorised int
	Groups        []SuggestionGroup
}

// SuggestionResult is the ranking for one description.
type SuggestionResult struct {
	MerchantKey, Merchant string
	Suggestion            *CategorySuggestion
	Alternatives          []CategorySuggestion
	PossibleTransfer      bool
}

// evidenceSet is what one category set (a Household's, or the actor's personal one) has learned.
type evidenceSet struct {
	ev    categorise.Evidence
	seeds map[string]string
}

// evidence reads, for the category sets in sets (Household ids, "" = personal), what the actor's visible past
// lines show, and each set's seeded categories.
func (sc scope) evidence(ctx context.Context, sets []string) (map[string]*evidenceSet, error) {
	out := map[string]*evidenceSet{}
	for _, h := range sets {
		es := &evidenceSet{ev: categorise.Evidence{Merchant: map[string]categorise.Counts{}, Connector: map[string]categorise.Counts{},
			MerchantIn: map[string]categorise.Counts{}, ConnectorIn: map[string]categorise.Counts{}},
			seeds: map[string]string{}}
		owner := ""
		if h == "" {
			owner = sc.actor
		}
		cats, err := sc.l.Categories(ctx, h, owner)
		if err != nil {
			return nil, err
		}
		for _, c := range cats {
			if c.SeedKey != "" {
				es.seeds[c.SeedKey] = c.ID
			}
		}
		out[h] = es
	}
	f := sc.filter()
	merchants, err := sc.l.LearnedMerchants(ctx, f)
	if err != nil {
		return nil, err
	}
	connector, err := sc.l.LearnedConnector(ctx, f)
	if err != nil {
		return nil, err
	}
	fill := func(rows []store.LearnedRow, pick func(*evidenceSet, string) map[string]categorise.Counts) {
		for _, r := range rows {
			es := out[r.HouseholdID]
			if es == nil {
				continue
			}
			m := pick(es, r.Sign)
			if m[r.Key] == nil {
				m[r.Key] = categorise.Counts{}
			}
			m[r.Key][r.CategoryID] += r.N
		}
	}
	fill(merchants, func(e *evidenceSet, sign string) map[string]categorise.Counts {
		m, _ := e.ev.Side(sign)
		return m
	})
	fill(connector, func(e *evidenceSet, sign string) map[string]categorise.Counts {
		_, c := e.ev.Side(sign)
		return c
	})
	return out, nil
}

// Suggestions groups the uncategorised lines the actor sees by category set, Merchant and sign, each with its
// best suggestion. With householdID only that Household's set (ErrNotFound for a non-Member). Lines with a
// category and linked Transfer legs are never listed; lines the Connector tags as a Transfer (any confidence)
// come in groups of their own with PossibleTransfer set and no suggestion, and are not in Uncategorised.
func (s *Service) Suggestions(ctx context.Context, actor, householdID string) (Suggestions, error) {
	var res Suggestions
	err := s.read(ctx, actor, func(sc scope) (err error) {
		res, err = sc.suggestions(ctx, householdID, true)
		return err
	})
	if res.Groups == nil {
		res.Groups = []SuggestionGroup{}
	}
	return res, err
}

// UncategorisedCount is Suggestions without the groups: only the number of lines to review the actor sees (with
// householdID, that Household's), for a badge; the same count as the list's.
func (s *Service) UncategorisedCount(ctx context.Context, actor, householdID string) (Suggestions, error) {
	res := Suggestions{Groups: []SuggestionGroup{}}
	err := s.read(ctx, actor, func(sc scope) error {
		f := sc.filter()
		if householdID != "" {
			if err := sc.member(householdID); err != nil {
				return err
			}
			f.HouseholdID = householdID
		}
		f.Transfers = "none"
		rows, err := sc.l.UncategorisedGroups(ctx, f)
		if err != nil {
			return err
		}
		ignored, err := sc.ignored(ctx)
		if err != nil {
			return err
		}
		res.Uncategorised = recurringCount(rows, ignored)
		return nil
	})
	return res, err
}

// reviewKey is a Merchant of the review: its category set (a Household, "" for the personal one), key and sign.
type reviewKey struct{ household, key, sign string }

// ignored is the Merchants the actor ignores in the review.
func (sc scope) ignored(ctx context.Context) (map[reviewKey]bool, error) {
	rows, err := sc.l.ReviewIgnoredOf(ctx, sc.actor)
	out := make(map[reviewKey]bool, len(rows))
	for _, r := range rows {
		out[reviewKey{r.HouseholdID, r.MerchantKey, r.Sign}] = true
	}
	return out, err
}

// IgnoreInput names a Merchant of the review: its category set (HouseholdID, "" for the personal one), key and sign.
type IgnoreInput struct {
	HouseholdID, MerchantKey, Sign string
}

// IgnoreMerchants hides Merchants from the lines actor has to categorise, those to come included, or with ignore false
// brings them back. It is the actor's own choice and changes no line.
func (s *Service) IgnoreMerchants(ctx context.Context, actor string, in []IgnoreInput, ignore bool) error {
	return s.write(ctx, actor, func(sc scope) error {
		for _, m := range in {
			if m.MerchantKey == "" || len(m.MerchantKey) > 191 || (m.Sign != "in" && m.Sign != "out") {
				return invalid("merchantKey, sign: required (sign is in or out)")
			}
			if m.HouseholdID != "" {
				if err := sc.member(m.HouseholdID); err != nil {
					return err
				}
			}
			row := store.ReviewIgnored{UserID: actor, HouseholdID: m.HouseholdID, MerchantKey: m.MerchantKey, Sign: m.Sign,
				CreatedAt: s.now().Unix()}
			change := sc.l.DeleteReviewIgnored
			if ignore {
				change = sc.l.PutReviewIgnored
			}
			if err := change(ctx, row); err != nil {
				return err
			}
		}
		return nil
	})
}

// MinReviewLines is how many uncategorised lines a Merchant needs to be listed for review: a one-off line is
// categorised from the line itself, the review is for what repeats.
var MinReviewLines = 2

// recurringCount is the number of lines to review in rows: lines of Merchant groups (per Household, Merchant
// and sign, every currency together) of at least MinReviewLines lines that are not possible Transfers nor ignored.
func recurringCount(rows []store.GroupRow, ignored map[reviewKey]bool) int {
	n := map[reviewKey]int{}
	for _, r := range rows {
		k := reviewKey{r.HouseholdID, r.MerchantKey, r.Sign}
		if !r.Transfer && !ignored[k] {
			n[k] += r.N
		}
	}
	total := 0
	for _, c := range n {
		if c >= MinReviewLines {
			total += c
		}
	}
	return total
}

// suggestions is Suggestions inside a scope; withSamples fetches the example lines of each group.
func (sc scope) suggestions(ctx context.Context, householdID string, withSamples bool) (Suggestions, error) {
	var res Suggestions
	f := sc.filter()
	sets := append([]string{""}, sc.householdIDs()...)
	if householdID != "" {
		if err := sc.member(householdID); err != nil {
			return res, err
		}
		f.HouseholdID, sets = householdID, []string{householdID}
	}
	var err error
	// the count is the lines to categorise: the possible Transfers are listed apart, in their own groups
	rows, err := sc.l.UncategorisedGroups(ctx, f)
	if err != nil {
		return res, err
	}
	ignored, err := sc.ignored(ctx)
	if err != nil {
		return res, err
	}
	res.Uncategorised = recurringCount(rows, ignored)
	type gk struct {
		household, key, sign string
		transfer             bool // the Connector tags the lines as a move between Accounts: a group of its own
	}
	groups := map[gk]*SuggestionGroup{}
	var order []gk
	for _, r := range rows {
		k := gk{r.HouseholdID, r.MerchantKey, r.Sign, r.Transfer}
		g := groups[k]
		if g == nil {
			g = &SuggestionGroup{HouseholdID: r.HouseholdID, MerchantKey: r.MerchantKey, Merchant: merchant.Label(r.MerchantKey),
				Sign: r.Sign, PossibleTransfer: r.Transfer, Ignored: ignored[reviewKey{r.HouseholdID, r.MerchantKey, r.Sign}], From: Date(r.From), To: Date(r.To), Totals: []money.Amount{}, Samples: []Transaction{}}
			groups[k] = g
			order = append(order, k)
		}
		g.Count += r.N
		g.From, g.To = min(g.From, Date(r.From)), max(g.To, Date(r.To))
		if a, err := money.New(r.SumMinor, r.Currency); err == nil {
			g.Totals = append(g.Totals, a)
		}
	}
	// a one-off Merchant is categorised from its line; possible Transfers are always listed (to link or dismiss)
	order = slices.DeleteFunc(order, func(k gk) bool { return !k.transfer && groups[k].Count < MinReviewLines })
	sort.Slice(order, func(i, j int) bool {
		a, b := groups[order[i]], groups[order[j]]
		if a.Ignored != b.Ignored {
			return b.Ignored
		}
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		return a.MerchantKey < b.MerchantKey
	})
	if len(order) > MaxSuggestionGroups {
		res.Truncated = true
		order = order[:MaxSuggestionGroups]
	}
	for _, g := range groups {
		sort.Slice(g.Totals, func(i, j int) bool { return g.Totals[i].Currency().Code() < g.Totals[j].Currency().Code() })
	}
	hints, err := sc.l.UncategorisedConnector(ctx, f)
	if err != nil {
		return res, err
	}
	best := map[gk]store.ConnectorGroupRow{}
	for _, h := range hints {
		k := gk{h.HouseholdID, h.MerchantKey, h.Sign, h.Transfer}
		if cur, ok := best[k]; !ok || h.N > cur.N || (h.N == cur.N && h.Detailed < cur.Detailed) {
			best[k] = h
		}
	}
	ev, err := sc.evidence(ctx, sets)
	if err != nil {
		return res, err
	}
	for _, k := range order {
		g := groups[k]
		es := ev[k.household]
		if es == nil {
			continue
		}
		h := best[k]
		r := categorise.Suggest(categorise.Query{MerchantKey: k.key, Sign: k.sign, Primary: h.Primary, Detailed: h.Detailed,
			Confidence: h.Confidence, Guess: categorise.Read(g.Merchant)}, es.ev, es.seeds)
		g.Suggestion, g.Alternatives, g.PossibleTransfer = r.Best, r.Alternatives, r.PossibleTransfer || k.transfer
		if !withSamples {
			res.Groups = append(res.Groups, *g)
			continue
		}
		sf := f
		sf.MerchantKey, sf.Sign, sf.Uncategorised, sf.Limit = k.key, k.sign, true, SuggestionSamples
		sf.HouseholdID, sf.PersonalOnly = k.household, k.household == ""
		sf.Transfers = "none"
		if k.transfer {
			sf.Transfers = "possible"
		}
		lines, err := sc.l.Transactions(ctx, sf)
		if err != nil {
			return res, err
		}
		for _, t := range lines {
			g.Samples = append(g.Samples, transactionOf(t))
		}
		res.Groups = append(res.Groups, *g)
	}
	return res, nil
}

// SuggestInput describes a line being typed: its description, its Account (which decides the category set: the
// Household of a joint Account, the personal set otherwise unless HouseholdID names one of the actor's
// Households) and its signed amount in minor units (only its sign matters).
type SuggestInput struct {
	Description, AccountID, HouseholdID string
	Minor                               int64
}

// Suggest ranks the categories for a line being typed.
func (s *Service) Suggest(ctx context.Context, actor string, in SuggestInput) (SuggestionResult, error) {
	var res SuggestionResult
	err := s.read(ctx, actor, func(sc scope) error {
		acc, err := sc.account(ctx, in.AccountID, false)
		if err != nil {
			return err
		}
		set := acc.HouseholdID
		if set == "" && in.HouseholdID != "" {
			if err := sc.member(in.HouseholdID); err != nil {
				return err
			}
			set = in.HouseholdID
		}
		ev, err := sc.evidence(ctx, []string{set})
		if err != nil {
			return err
		}
		sign := "out"
		if in.Minor > 0 {
			sign = "in"
		}
		res.MerchantKey = merchant.Key(in.Description)
		res.Merchant = merchant.Label(res.MerchantKey)
		r := categorise.Suggest(categorise.Query{MerchantKey: res.MerchantKey, Sign: sign, Guess: categorise.Read(in.Description)}, ev[set].ev, ev[set].seeds)
		res.Suggestion, res.Alternatives, res.PossibleTransfer = r.Best, r.Alternatives, r.PossibleTransfer
		return nil
	})
	return res, err
}
