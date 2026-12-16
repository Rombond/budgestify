package store

import "context"

// PendingRow is a row of pending_lines.
type PendingRow struct {
	ExternalID, ConnectionID, AccountID, Currency, Date, Description, CategoryID string
	AmountMinor                                                                  int64
}

// PutPending inserts or replaces a pending line.
func (l Ledger) PutPending(ctx context.Context, p PendingRow) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO pending_lines (external_id, connection_id, account_id, amount_minor, currency, date,
		description, category_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (external_id) DO UPDATE SET account_id = excluded.account_id,
		amount_minor = excluded.amount_minor, currency = excluded.currency, date = excluded.date, description = excluded.description,
		category_id = excluded.category_id`, p.ExternalID, p.ConnectionID, p.AccountID, p.AmountMinor, p.Currency, p.Date, p.Description, nullable(p.CategoryID))
	return err
}

// DeletePending removes pending lines by provider id (no error for an unknown one).
func (l Ledger) DeletePending(ctx context.Context, externalID string) error {
	_, err := l.q.ExecContext(ctx, `DELETE FROM pending_lines WHERE external_id = ?`, externalID)
	return err
}

// ExpirePending removes a connection's pending lines dated before a day.
func (l Ledger) ExpirePending(ctx context.Context, connectionID, before string) error {
	_, err := l.q.ExecContext(ctx, `DELETE FROM pending_lines WHERE connection_id = ? AND date < ?`, connectionID, before)
	return err
}

// Pending lists the pending lines of Accounts dated since a day, newest first.
func (l Ledger) Pending(ctx context.Context, accountIDs []string, since string) ([]PendingRow, error) {
	if len(accountIDs) == 0 {
		return nil, nil
	}
	rows, err := l.q.QueryContext(ctx, `SELECT external_id, connection_id, account_id, amount_minor, currency, date, description,
		COALESCE(category_id, '') FROM pending_lines WHERE account_id IN (`+placeholders(len(accountIDs))+`) AND date >= ?
		ORDER BY date DESC, external_id`, append(anys(accountIDs), since)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []PendingRow
	for rows.Next() {
		var p PendingRow
		if err := rows.Scan(&p.ExternalID, &p.ConnectionID, &p.AccountID, &p.AmountMinor, &p.Currency, &p.Date, &p.Description, &p.CategoryID); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
