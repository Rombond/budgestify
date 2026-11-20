// Package categorise ranks Category suggestions for a Transaction or a group of them (ADR 0016). Pure: the
// ledger gathers the evidence (past Transactions the actor can see, per category set) and applies nothing; a
// suggestion is only a proposal. Tiers, strongest first: learned exact Merchant, learned Connector category,
// the Connector's category mapped to a seeded category, built-in knowledge of Canadian merchants, learned
// Merchant prefix. A User's choice (source user) is never a target here: callers skip lines that have a category.
package categorise

import (
	"sort"
	"strings"
)

// Sources of a suggestion (the Category source it would be stored with when applied automatically).
const (
	SourceLearned   = "learned"
	SourceConnector = "connector"
	SourceBuiltin   = "builtin"
)

// Reasons (stable codes, translated by clients).
const (
	ReasonMerchantHistory   = "merchant_history"
	ReasonConnectorHistory  = "connector_history"
	ReasonConnectorCategory = "connector_category"
	ReasonKnownMerchant     = "known_merchant"
	ReasonSimilarMerchant   = "similar_merchant"
)

// Counts is how many past lines of each category: category id → count.
type Counts map[string]int

// Evidence is what the actor's past categorised lines (source user or rule) of one category set show.
type Evidence struct {
	// Merchant: Merchant key → counts. Connector: the Connector's detailed category → counts. Both are of
	// outflows; MerchantIn and ConnectorIn are the same for inflows. A refund never learns from purchases, nor a
	// purchase from deposits.
	Merchant, Connector     map[string]Counts
	MerchantIn, ConnectorIn map[string]Counts
}

// Side is the evidence of one sign: inflows ("in") or outflows (anything else).
func (e Evidence) Side(sign string) (merchant, connector map[string]Counts) {
	if sign == "in" {
		return e.MerchantIn, e.ConnectorIn
	}
	return e.Merchant, e.Connector
}

// Query describes what to categorise. Sign is "in" or "out". Primary, Detailed and Confidence are the
// Connector's (Plaid personal_finance_category), "" when none.
type Query struct {
	MerchantKey, Sign             string
	Primary, Detailed, Confidence string
}

// Suggestion is a proposed category. Confidence is 0 to 100.
type Suggestion struct {
	CategoryID, Source, Reason string
	Confidence                 int
}

// Result is the ranking: Best is the suggestion strong enough to propose (nil when none), Alternatives the other
// candidates in rank order (at most MaxAlternatives). PossibleTransfer: the Connector says it is a move between
// the User's own accounts; no category is suggested from it.
type Result struct {
	Best             *Suggestion
	Alternatives     []Suggestion
	PossibleTransfer bool
}

// MaxAlternatives caps Result.Alternatives.
const MaxAlternatives = 3

// MinExamples is how many past lines of a Merchant make a learned suggestion proposable.
const MinExamples = 2

// Suggest ranks the categories for q. seeds maps a seeded category's key ("groceries") to its id in the
// category set; a built-in or Connector suggestion is only made for a seed the set has.
func Suggest(q Query, ev Evidence, seeds map[string]string) Result {
	var res Result
	res.PossibleTransfer = isTransfer(q)
	byMerchant, byConnector := ev.Side(q.Sign)
	var cands []cand
	add := func(c ...cand) { cands = append(cands, c...) }

	if q.MerchantKey != "" {
		add(learned(byMerchant[q.MerchantKey], 100, ReasonMerchantHistory)...)
	}
	if q.Detailed != "" {
		add(learned(byConnector[q.Detailed], 80, ReasonConnectorHistory)...)
	}
	if !res.PossibleTransfer {
		if seed, conf, ok := PlaidSeed(q.Primary, q.Detailed, q.Confidence); ok && allowed(seed, q.Sign) {
			if id := seeds[seed]; id != "" {
				add(cand{Suggestion: Suggestion{CategoryID: id, Source: SourceConnector, Reason: ReasonConnectorCategory, Confidence: conf}, eligible: true})
			}
		}
	}
	if seed, ok := KnownMerchant(q.MerchantKey); ok && allowed(seed, q.Sign) {
		if id := seeds[seed]; id != "" {
			add(cand{Suggestion: Suggestion{CategoryID: id, Source: SourceBuiltin, Reason: ReasonKnownMerchant, Confidence: 60}, eligible: true})
		}
	}
	if q.MerchantKey != "" {
		add(learned(prefixCounts(byMerchant, q.MerchantKey), 60, ReasonSimilarMerchant)...)
	}

	seen := map[string]bool{}
	for _, c := range cands {
		if seen[c.CategoryID] {
			continue
		}
		seen[c.CategoryID] = true
		s := c.Suggestion
		if res.Best == nil && c.eligible {
			res.Best = &s
		} else if len(res.Alternatives) < MaxAlternatives {
			res.Alternatives = append(res.Alternatives, s)
		}
	}
	return res
}

type cand struct {
	Suggestion
	eligible bool
}

// learned turns counts into candidates, most frequent first (ties by id, so the order is stable). Only the top
// one can be proposed, and only with at least MinExamples examples and no tie for first place. Confidence is
// round(100 * n / (total + 1)) scaled by percent.
func learned(c Counts, percent int, reason string) []cand {
	if len(c) == 0 {
		return nil
	}
	ids := make([]string, 0, len(c))
	total := 0
	for id, n := range c {
		ids = append(ids, id)
		total += n
	}
	sort.Slice(ids, func(i, j int) bool {
		if c[ids[i]] != c[ids[j]] {
			return c[ids[i]] > c[ids[j]]
		}
		return ids[i] < ids[j]
	})
	out := make([]cand, 0, len(ids))
	for i, id := range ids {
		conf := (100*c[id]*percent + (total+1)*100/2) / ((total + 1) * 100)
		out = append(out, cand{Suggestion: Suggestion{CategoryID: id, Source: SourceLearned, Reason: reason, Confidence: min(conf, 99)},
			eligible: i == 0 && c[id] >= MinExamples && (len(ids) == 1 || c[ids[1]] < c[id])})
	}
	return out
}

// prefixCounts adds up the counts of the other Merchants that start with key's first word ("TIM HORTONS 4" and
// "TIM HORTONS" with "TIM"). Single-word keys have no prefix; the Merchant itself is not counted.
func prefixCounts(byMerchant map[string]Counts, key string) Counts {
	first, _, multi := strings.Cut(key, " ")
	if !multi {
		return nil
	}
	out := Counts{}
	for k, c := range byMerchant {
		if k == key || (k != first && !strings.HasPrefix(k, first+" ")) {
			continue
		}
		for id, n := range c {
			out[id] += n
		}
	}
	return out
}

var incomeSeeds = map[string]bool{"income": true, "salary": true}

// allowed: income seeds only for inflows, expense seeds only for outflows.
func allowed(seed, sign string) bool {
	if incomeSeeds[seed] {
		return sign == "in"
	}
	return sign != "in"
}
