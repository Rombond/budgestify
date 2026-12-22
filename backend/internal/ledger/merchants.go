package ledger

import (
	"context"

	"github.com/Rombond/budgestify/backend/internal/merchant"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// derivedMerchant names the Merchant normaliser in derived_versions.
const derivedMerchant = "merchant"

// rekeyPage is how many lines one re-key write transaction covers.
const rekeyPage = 1000

// RekeyMerchants recomputes the Merchant key of every line (deleted ones included) when the stored normaliser
// version differs from merchant.Version, then records the version. One write transaction per page of 1000 lines, so
// the database is never held for long; a failure keeps the pages done and the next start resumes (a recomputed key
// is the same, so repeating is harmless). It writes no History entry and leaves updated_at alone: a derived value
// is not a change of the line. It returns how many keys changed.
func (s *Service) RekeyMerchants(ctx context.Context) (int, error) {
	current, err := s.st.LedgerRead().DerivedVersion(ctx, derivedMerchant)
	if err != nil || current == merchant.Version {
		return 0, err
	}
	changed, after := 0, ""
	// votes[old][new]: what the lines that had the old key got from the current normaliser
	votes := map[string]map[string]int{}
	for {
		more := false
		err := s.st.LedgerWrite(ctx, func(l store.Ledger) error {
			rows, err := l.DescribedLines(ctx, after, rekeyPage)
			if err != nil {
				return err
			}
			for _, r := range rows {
				key := merchant.KeyFor(r.Description, r.MerchantName)
				if r.MerchantKey != "" && key != "" {
					if votes[r.MerchantKey] == nil {
						votes[r.MerchantKey] = map[string]int{}
					}
					votes[r.MerchantKey][key]++
				}
				if key != r.MerchantKey {
					if err := l.SetMerchantKey(ctx, r.ID, key); err != nil {
						return err
					}
					changed++
				}
			}
			if more = len(rows) == rekeyPage; more {
				after = rows[len(rows)-1].ID
			}
			return nil
		})
		if err != nil {
			return changed, err
		}
		if !more {
			break
		}
	}
	return changed, s.st.LedgerWrite(ctx, func(l store.Ledger) error {
		// what names a Merchant (rules, suggestion marks) follows the lines: an old key becomes what most of its lines
		// got, else what the normaliser makes of the key itself
		rename := func(old string) string {
			best, n := "", 0
			for k, c := range votes[old] {
				if c > n || (c == n && k < best) {
					best, n = k, c
				}
			}
			if best == "" {
				best = merchant.Key(old)
			}
			return best
		}
		rules, err := l.MerchantRuleKeys(ctx)
		if err != nil {
			return err
		}
		for id, key := range rules {
			if nk := rename(key); nk != key && nk != "" {
				if err := l.SetRuleMerchantKey(ctx, id, nk); err != nil {
					return err
				}
			}
		}
		marks, err := l.AllChargeMarks(ctx)
		if err != nil {
			return err
		}
		for _, m := range marks {
			nk := rename(m.MerchantKey)
			if nk == "" || nk == m.MerchantKey {
				continue
			}
			if err := l.DeleteChargeMark(ctx, m); err != nil {
				return err
			}
			m.MerchantKey = nk
			if err := l.PutChargeMark(ctx, m); err != nil {
				return err
			}
		}
		ignored, err := l.ReviewIgnoredOf(ctx, "")
		if err != nil {
			return err
		}
		for _, r := range ignored {
			nk := rename(r.MerchantKey)
			if nk == "" || nk == r.MerchantKey {
				continue
			}
			if err := l.DeleteReviewIgnored(ctx, r); err != nil {
				return err
			}
			r.MerchantKey = nk
			if err := l.PutReviewIgnored(ctx, r); err != nil {
				return err
			}
		}
		return l.SetDerivedVersion(ctx, derivedMerchant, merchant.Version, s.now().Unix())
	})
}
