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
	for {
		more := false
		err := s.st.LedgerWrite(ctx, func(l store.Ledger) error {
			rows, err := l.DescribedLines(ctx, after, rekeyPage)
			if err != nil {
				return err
			}
			for _, r := range rows {
				if key := merchant.KeyFor(r.Description, r.MerchantName); key != r.MerchantKey {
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
		return l.SetDerivedVersion(ctx, derivedMerchant, merchant.Version, s.now().Unix())
	})
}
