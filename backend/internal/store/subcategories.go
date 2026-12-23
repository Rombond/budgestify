package store

import "context"

// SubcategoryDismissals are the suggested subcategories userID declined, as {household ("" = personal), seed key}.
func (l Ledger) SubcategoryDismissals(ctx context.Context, userID string) (map[[2]string]bool, error) {
	rows, err := l.q.QueryContext(ctx, `SELECT household_id, seed_key FROM subcategory_dismissals WHERE user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[[2]string]bool{}
	for rows.Next() {
		var k [2]string
		if err := rows.Scan(&k[0], &k[1]); err != nil {
			return nil, err
		}
		out[k] = true
	}
	return out, rows.Err()
}

// DismissSubcategory records that userID declined a suggested subcategory (again is fine).
func (l Ledger) DismissSubcategory(ctx context.Context, userID, householdID, key string, now int64) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO subcategory_dismissals (user_id, household_id, seed_key, created_at)
		VALUES (?, ?, ?, ?) ON CONFLICT (user_id, household_id, seed_key) DO NOTHING`, userID, householdID, key, now)
	return err
}
