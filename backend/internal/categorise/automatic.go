package categorise

// Automatic is the category to give a line without asking (Auto-apply "all", ADR 0021), or nil when nothing is known
// about it. Unlike Suggest it settles for any evidence, the most specific first, whatever its confidence: a wrong
// guess costs one correction, which it then learns from, while a line without a category is missing from every figure.
//
//  1. what the User chose for this very Merchant, even once;
//  2. what the model reads in the description, when it is sure;
//  3. what the User chose for the Connector's category;
//  4. the Connector's own category;
//  5. what the User chose for Merchants of the same name;
//  6. what the model reads, when it only leans towards it.
//
// An inflow the Connector does not call income is a refund: it goes where the purchases go, which it lowers. A line
// the Connector tags as a move between Accounts only takes a well-established 1, or cash: it is probably a Transfer.
func Automatic(q Query, ev Evidence, seeds map[string]string) *Suggestion {
	byMerchant, byConnector := ev.Side(q.Sign)
	transfer := IsTransfer(q)
	g := q.Guess
	refund := q.Sign == "in" && !transfer && q.Primary != "" && q.Primary != "INCOME" ||
		q.Sign == "in" && q.Primary == "" && g.P >= refundGuess && g.Label != LabelTransfer && !incomeSeeds[g.Label]
	guessed := func() *Suggestion {
		if g.Label != LabelTransfer && (allowed(g.Label, q.Sign) || refund) {
			if id := seedID(seeds, g.Label, g); id != "" {
				return &Suggestion{CategoryID: id, Source: SourceBuiltin, Reason: ReasonDescription, Confidence: g.confidence()}
			}
		}
		return nil
	}

	if q.MerchantKey != "" {
		if s := top(byMerchant[q.MerchantKey], 1, 100, ReasonMerchantHistory); s != nil && (!transfer || s.Confidence >= StrongHistory) {
			return s
		}
		if refund {
			if s := top(ev.Merchant[q.MerchantKey], 1, 100, ReasonMerchantHistory); s != nil {
				return s
			}
		}
	}
	if transfer {
		if g.Label == "cash" && g.P >= SureGuess {
			return guessed()
		}
		if id := seeds["cash"]; id != "" && plaidDetailed[q.Detailed] == "cash" {
			return &Suggestion{CategoryID: id, Source: SourceConnector, Reason: ReasonConnectorCategory, Confidence: plaidConfidence["MEDIUM"]}
		}
		return nil
	}
	if g.P >= SureGuess {
		if s := guessed(); s != nil {
			return s
		}
	}
	if q.Detailed != "" {
		if refund {
			byConnector = ev.Connector
		}
		if s := top(byConnector[q.Detailed], MinExamples, 80, ReasonConnectorHistory); s != nil {
			return s
		}
	}
	level := q.Confidence
	if _, known := plaidConfidence[level]; !known {
		level = "LOW"
	}
	if seed, conf, ok := PlaidSeed(q.Primary, q.Detailed, level); ok && (allowed(seed, q.Sign) || refund) {
		if id := seedID(seeds, seed, g); id != "" {
			return &Suggestion{CategoryID: id, Source: SourceConnector, Reason: ReasonConnectorCategory, Confidence: conf}
		}
	}
	if q.MerchantKey != "" {
		if s := top(prefixCounts(byMerchant, q.MerchantKey), MinExamples, 60, ReasonSimilarMerchant); s != nil {
			return s
		}
	}
	if g.P >= MinGuess {
		return guessed()
	}
	return nil
}

// top is the most frequent category of c when it has at least least examples and no tie for first place.
func top(c Counts, least, percent int, reason string) *Suggestion {
	cs := learned(c, percent, reason)
	if len(cs) == 0 || c[cs[0].CategoryID] < least || (len(cs) > 1 && c[cs[1].CategoryID] == c[cs[0].CategoryID]) {
		return nil
	}
	return &cs[0].Suggestion
}
