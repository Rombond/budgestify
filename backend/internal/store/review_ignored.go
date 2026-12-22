package store

import "context"

// ReviewIgnored is a Merchant a User ignores in the lines to categorise, for a category set (HouseholdID, "" for the
// personal one) and a sign.
type ReviewIgnored struct {
	UserID, HouseholdID, MerchantKey, Sign string
	CreatedAt                              int64
}

// ReviewIgnoredOf lists what a User ignores; everyone's for "" (for re-keying Merchants).
func (l Ledger) ReviewIgnoredOf(ctx context.Context, userID string) ([]ReviewIgnored, error) {
	rows, err := l.q.QueryContext(ctx, `SELECT user_id, household_id, merchant_key, sign, created_at FROM review_ignored
		WHERE ? = '' OR user_id = ?`, userID, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []ReviewIgnored
	for rows.Next() {
		var r ReviewIgnored
		if err := rows.Scan(&r.UserID, &r.HouseholdID, &r.MerchantKey, &r.Sign, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// PutReviewIgnored ignores a Merchant (again is fine).
func (l Ledger) PutReviewIgnored(ctx context.Context, r ReviewIgnored) error {
	if err := l.DeleteReviewIgnored(ctx, r); err != nil {
		return err
	}
	_, err := l.q.ExecContext(ctx, `INSERT INTO review_ignored (user_id, household_id, merchant_key, sign, created_at)
		VALUES (?, ?, ?, ?, ?)`, r.UserID, r.HouseholdID, r.MerchantKey, r.Sign, r.CreatedAt)
	return err
}

// DeleteReviewIgnored stops ignoring a Merchant.
func (l Ledger) DeleteReviewIgnored(ctx context.Context, r ReviewIgnored) error {
	_, err := l.q.ExecContext(ctx, `DELETE FROM review_ignored WHERE user_id = ? AND household_id = ? AND merchant_key = ?
		AND sign = ?`, r.UserID, r.HouseholdID, r.MerchantKey, r.Sign)
	return err
}
