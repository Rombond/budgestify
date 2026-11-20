package store

import (
	"context"
	"database/sql"
	"errors"
)

// DerivedVersion is the version recorded for a derived value (0 when never recorded).
func (l Ledger) DerivedVersion(ctx context.Context, name string) (int, error) {
	var v int
	err := l.q.QueryRowContext(ctx, `SELECT version FROM derived_versions WHERE name = ?`, name).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return v, err
}

// SetDerivedVersion records the version of a derived value.
func (l Ledger) SetDerivedVersion(ctx context.Context, name string, version int, now int64) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO derived_versions (name, version, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (name) DO UPDATE SET version = excluded.version, updated_at = excluded.updated_at`, name, version, now)
	return err
}

// DescribedLine is the material of a Merchant re-key: a line's description, its stored key and the Connector's
// merchant name ("" when none).
type DescribedLine struct{ ID, Description, MerchantKey, MerchantName string }

// DescribedLines are up to limit lines (deleted ones included) after the id afterID, in id order.
func (l Ledger) DescribedLines(ctx context.Context, afterID string, limit int) ([]DescribedLine, error) {
	rows, err := l.q.QueryContext(ctx, `SELECT t.id, t.description, t.merchant_key, COALESCE(d.merchant_name, '')
		FROM transactions t LEFT JOIN transaction_details d ON d.transaction_id = t.id
		WHERE t.id > ? ORDER BY t.id LIMIT ?`, afterID, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []DescribedLine
	for rows.Next() {
		var t DescribedLine
		if err := rows.Scan(&t.ID, &t.Description, &t.MerchantKey, &t.MerchantName); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// SetMerchantKey stores a line's Merchant key without touching its stamps: a derived value is not a change of the
// line, so it has no History entry and does not move updated_at.
func (l Ledger) SetMerchantKey(ctx context.Context, id, key string) error {
	_, err := l.q.ExecContext(ctx, `UPDATE transactions SET merchant_key = ? WHERE id = ?`, key, id)
	return err
}
