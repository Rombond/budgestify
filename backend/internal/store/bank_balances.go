package store

import (
	"context"
	"database/sql"
	"errors"
)

// Anchoring states of an Account (account_bank_balances.anchor_state, ADR 0018).
const (
	AnchorPending  = "pending"
	AnchorAnchored = "anchored"
	AnchorManual   = "manual"
	AnchorLegacy   = "legacy"
)

// BankBalanceRow is the Bank balance of an Account and its anchoring state. CurrentMinor is in the Account's
// sign; AvailableMinor and LimitMinor are nil when the provider gave none.
type BankBalanceRow struct {
	AccountID, ConnectionID, ExternalID, Currency string
	CurrentMinor                                  int64
	AvailableMinor, LimitMinor                    *int64
	AsOf, ObservedAt                              int64
	AnchorState                                   string
	AnchoredAt                                    int64
	DriftSyncs                                    int
	DriftSince                                    int64
	CandidateMinor                                *int64
	HistoryComplete                               bool
	ClosedOn                                      string // the balance is of the close of that day ("": of now)
}

const bankBalanceCols = `b.account_id, b.connection_id, b.external_id, b.currency, b.current_minor, b.available_minor,
	b.limit_minor, b.as_of, b.observed_at, b.anchor_state, b.anchored_at, b.drift_syncs, b.drift_since, b.candidate_minor,
	b.history_complete, b.closed_on`

func scanBankBalance(row interface{ Scan(...any) error }) (BankBalanceRow, error) {
	var r BankBalanceRow
	err := row.Scan(&r.AccountID, &r.ConnectionID, &r.ExternalID, &r.Currency, &r.CurrentMinor, &r.AvailableMinor,
		&r.LimitMinor, &r.AsOf, &r.ObservedAt, &r.AnchorState, &r.AnchoredAt, &r.DriftSyncs, &r.DriftSince, &r.CandidateMinor, &r.HistoryComplete, &r.ClosedOn)
	return r, err
}

// BankBalanceState is the row of an Account whatever its mapping (nil when it has none): its anchoring state
// outlives a link.
func (l Ledger) BankBalanceState(ctx context.Context, accountID string) (*BankBalanceRow, error) {
	r, err := scanBankBalance(l.q.QueryRowContext(ctx, `SELECT `+bankBalanceCols+` FROM account_bank_balances b WHERE b.account_id = ?`, accountID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &r, err
}

// LiveBankBalance is the Bank balance of an Account that still has a live mapping and a reported balance;
// nil otherwise.
func (l Ledger) LiveBankBalance(ctx context.Context, accountID string) (*BankBalanceRow, error) {
	rs, err := l.LiveBankBalances(ctx, []string{accountID})
	if err != nil || len(rs) == 0 {
		return nil, err
	}
	return &rs[0], nil
}

// LiveBankBalances reads LiveBankBalance for several Accounts.
func (l Ledger) LiveBankBalances(ctx context.Context, accountIDs []string) ([]BankBalanceRow, error) {
	if len(accountIDs) == 0 {
		return nil, nil
	}
	rows, err := l.q.QueryContext(ctx, `SELECT `+bankBalanceCols+` FROM account_bank_balances b
		JOIN bank_connection_accounts m ON m.account_id = b.account_id AND m.connection_id = b.connection_id
			AND m.external_id = b.external_id
		WHERE b.as_of > 0
			AND (SELECT COUNT(*) FROM bank_connection_accounts m2 WHERE m2.account_id = b.account_id) = 1
			AND b.account_id IN (`+placeholders(len(accountIDs))+`) ORDER BY b.account_id`, anys(accountIDs)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []BankBalanceRow
	for rows.Next() {
		r, err := scanBankBalance(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// PutBankBalance records the balance the bank reported, keeping the anchoring state and drift count of an
// existing row (a new row starts pending).
func (l Ledger) PutBankBalance(ctx context.Context, r BankBalanceRow) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO account_bank_balances (account_id, connection_id, external_id, currency,
		current_minor, available_minor, limit_minor, as_of, observed_at, history_complete, closed_on) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (account_id) DO UPDATE SET connection_id = excluded.connection_id, external_id = excluded.external_id,
		currency = excluded.currency, current_minor = excluded.current_minor, available_minor = excluded.available_minor,
		limit_minor = excluded.limit_minor, as_of = excluded.as_of, observed_at = excluded.observed_at,
		history_complete = excluded.history_complete, closed_on = excluded.closed_on`,
		r.AccountID, r.ConnectionID, r.ExternalID, r.Currency, r.CurrentMinor, r.AvailableMinor, r.LimitMinor, r.AsOf, r.ObservedAt, r.HistoryComplete, r.ClosedOn)
	return err
}

// SetAnchor records the anchoring state of an Account's row (which must exist) and when.
func (l Ledger) SetAnchor(ctx context.Context, accountID, state string, at int64) error {
	return affected(l.q.ExecContext(ctx, `UPDATE account_bank_balances SET anchor_state = ?, anchored_at = ? WHERE account_id = ?`,
		state, at, accountID))
}

// SetDrift stores how many consecutive syncs ended with a non-zero Drift and since when it has been non-zero.
func (l Ledger) SetDrift(ctx context.Context, accountID string, n int, since int64) error {
	return affected(l.q.ExecContext(ctx, `UPDATE account_bank_balances SET drift_syncs = ?, drift_since = ? WHERE account_id = ?`,
		n, since, accountID))
}

// SetAnchorCandidate stores the opening balance a pending Account would be anchored on (nil: none).
func (l Ledger) SetAnchorCandidate(ctx context.Context, accountID string, minor *int64) error {
	return affected(l.q.ExecContext(ctx, `UPDATE account_bank_balances SET candidate_minor = ? WHERE account_id = ?`, minor, accountID))
}

// ClearBankBalance forgets the reported balance of an Account whose bank account reported none this time
// (as_of 0 hides it); the anchoring state stays.
func (l Ledger) ClearBankBalance(ctx context.Context, accountID string) error {
	_, err := l.q.ExecContext(ctx, `UPDATE account_bank_balances SET as_of = 0, drift_syncs = 0, drift_since = 0,
		candidate_minor = NULL WHERE account_id = ?`, accountID)
	return err
}

// AccountAnchorSum is AccountLiveSum without the lines typed by hand (no connection) dated after cutoff
// (YYYY-MM-DD): the bank may not have posted those yet, so they must not be baked into an opening balance.
// false: the sum does not fit.
func (l Ledger) AccountAnchorSum(ctx context.Context, accountID, date, cutoff string) (int64, bool, error) {
	var hi, lo int64
	err := l.q.QueryRowContext(ctx, `SELECT `+sumHalves("amount_minor")+` FROM transactions
		WHERE account_id = ? AND deleted_at IS NULL AND date <= ?
			AND NOT ((connection_id IS NULL OR connection_id = '') AND date > ?)`, accountID, date, cutoff).Scan(&hi, &lo)
	n, ok := joinSum(0, hi, lo)
	return n, ok, err
}

// AccountLiveSum is the sum of an Account's live Transactions dated on or before date (every line, whoever sees it).
// false: the sum does not fit.
func (l Ledger) AccountLiveSum(ctx context.Context, accountID, date string) (int64, bool, error) {
	var hi, lo int64
	err := l.q.QueryRowContext(ctx, `SELECT `+sumHalves("amount_minor")+` FROM transactions
		WHERE account_id = ? AND deleted_at IS NULL AND date <= ?`, accountID, date).Scan(&hi, &lo)
	n, ok := joinSum(0, hi, lo)
	return n, ok, err
}
