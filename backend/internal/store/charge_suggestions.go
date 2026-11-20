package store

import "context"

// RecurringCandidates lists the live lines matching f (visibility and filters) dated from `from` on that have a
// Merchant key, are no Transfer leg and settle no Due item through a stored link, newest first, at most limit.
func (l Ledger) RecurringCandidates(ctx context.Context, f TransactionFilter, from string, limit int) ([]TransactionRow, error) {
	f.From = from
	where, args := f.where()
	args = append(args, limit)
	return l.queryTx(ctx, `SELECT `+txCols+` FROM transactions WHERE `+where+` AND merchant_key <> '' AND transfer_id IS NULL
		AND NOT EXISTS (SELECT 1 FROM due_items d WHERE d.transaction_id = transactions.id)
		ORDER BY date DESC, id DESC LIMIT ?`, args...)
}

// Kinds of a ChargeMark.
const (
	MarkDismissed = "dismissed"
	MarkAccepted  = "accepted"
)

// ChargeMark is what a User did with a Recurring charge suggestion. ChargeID is set for MarkAccepted.
type ChargeMark struct {
	UserID, Kind, Scope, MerchantKey, Sign, AccountID, ChargeID string
	CreatedAt                                                   int64
}

// ChargeMarksOf lists a User's marks; accepted ones only while their charge is live, and, for accepted ones, those
// of any User on a Shared scope (scopeLike matches it, e.g. '%:shared').
func (l Ledger) ChargeMarksOf(ctx context.Context, userID, sharedScopeLike string) ([]ChargeMark, error) {
	rows, err := l.q.QueryContext(ctx, `SELECT user_id, kind, scope, merchant_key, sign, account_id, charge_id, created_at
		FROM charge_suggestion_dismissals m WHERE (user_id = ? OR (kind = 'accepted' AND scope LIKE ?))
		AND (kind = 'dismissed' OR EXISTS (SELECT 1 FROM recurring_charges c WHERE c.id = m.charge_id AND c.deleted_at IS NULL))`,
		userID, sharedScopeLike)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []ChargeMark
	for rows.Next() {
		var m ChargeMark
		if err := rows.Scan(&m.UserID, &m.Kind, &m.Scope, &m.MerchantKey, &m.Sign, &m.AccountID, &m.ChargeID, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// PutChargeMark records a mark (again is fine: the first one stays).
func (l Ledger) PutChargeMark(ctx context.Context, m ChargeMark) error {
	var n int
	if err := l.q.QueryRowContext(ctx, `SELECT count(*) FROM charge_suggestion_dismissals WHERE user_id = ? AND kind = ? AND scope = ?
		AND merchant_key = ? AND sign = ? AND account_id = ?`, m.UserID, m.Kind, m.Scope, m.MerchantKey, m.Sign, m.AccountID).Scan(&n); err != nil || n > 0 {
		return err
	}
	_, err := l.q.ExecContext(ctx, `INSERT INTO charge_suggestion_dismissals (user_id, kind, scope, merchant_key, sign, account_id,
		charge_id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, m.UserID, m.Kind, m.Scope, m.MerchantKey, m.Sign, m.AccountID,
		m.ChargeID, m.CreatedAt)
	return err
}

// AllChargeMarks lists every mark (for re-keying Merchants).
func (l Ledger) AllChargeMarks(ctx context.Context) ([]ChargeMark, error) {
	rows, err := l.q.QueryContext(ctx, `SELECT user_id, kind, scope, merchant_key, sign, account_id, charge_id, created_at
		FROM charge_suggestion_dismissals`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []ChargeMark
	for rows.Next() {
		var m ChargeMark
		if err := rows.Scan(&m.UserID, &m.Kind, &m.Scope, &m.MerchantKey, &m.Sign, &m.AccountID, &m.ChargeID, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// DeleteChargeMark removes one mark.
func (l Ledger) DeleteChargeMark(ctx context.Context, m ChargeMark) error {
	_, err := l.q.ExecContext(ctx, `DELETE FROM charge_suggestion_dismissals WHERE user_id = ? AND kind = ? AND scope = ?
		AND merchant_key = ? AND sign = ? AND account_id = ?`, m.UserID, m.Kind, m.Scope, m.MerchantKey, m.Sign, m.AccountID)
	return err
}
