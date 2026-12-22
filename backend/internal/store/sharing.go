package store

import (
	"context"
	"database/sql"
	"errors"
)

// Sharing (ADR 0013): Split rules, trip Guests, payers and Settlements.

// Split rule override scopes.
const (
	ScopeCharge      = "charge"
	ScopeTransaction = "transaction"
)

// SplitRule is the stored JSON of a Split rule; ErrNotFound when the scope has none.
func (l Ledger) SplitRule(ctx context.Context, scope, id string) (string, error) {
	var s string
	err := l.q.QueryRowContext(ctx, `SELECT rule_json FROM split_rules WHERE scope = ? AND scope_id = ?`, scope, id).Scan(&s)
	return s, one(err)
}

// PutSplitRule stores or replaces a Split rule.
func (l Ledger) PutSplitRule(ctx context.Context, scope, id, householdID, ruleJSON, by string, at int64) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO split_rules (scope, scope_id, household_id, rule_json, updated_by, updated_at)
		VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (scope, scope_id) DO UPDATE SET household_id = excluded.household_id,
		rule_json = excluded.rule_json, updated_by = excluded.updated_by, updated_at = excluded.updated_at`,
		scope, id, householdID, ruleJSON, nullable(by), at)
	return err
}

// DeleteSplitRule removes a Split rule (none is fine).
func (l Ledger) DeleteSplitRule(ctx context.Context, scope, id string) error {
	_, err := l.q.ExecContext(ctx, `DELETE FROM split_rules WHERE scope = ? AND scope_id = ?`, scope, id)
	return err
}

// --- Guests

// GuestRow is a row of household_guests; DeletedAt 0 means not deleted.
type GuestRow struct {
	ID, HouseholdID, Name, CreatedBy string
	CreatedAt, DeletedAt             int64
}

const guestCols = `id, household_id, name, COALESCE(created_by, ''), created_at, COALESCE(deleted_at, 0)`

func scanGuest(row interface{ Scan(...any) error }) (GuestRow, error) {
	var g GuestRow
	err := row.Scan(&g.ID, &g.HouseholdID, &g.Name, &g.CreatedBy, &g.CreatedAt, &g.DeletedAt)
	return g, one(err)
}

func (l Ledger) InsertGuest(ctx context.Context, g GuestRow) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO household_guests (id, household_id, name, created_by, created_at)
		VALUES (?, ?, ?, ?, ?)`, g.ID, g.HouseholdID, g.Name, nullable(g.CreatedBy), g.CreatedAt)
	return err
}

// Guest reads a Guest, deleted or not.
func (l Ledger) Guest(ctx context.Context, id string) (GuestRow, error) {
	return scanGuest(l.q.QueryRowContext(ctx, `SELECT `+guestCols+` FROM household_guests WHERE id = ?`, id))
}

// Guests lists a Household's Guests by creation, the deleted ones too when withDeleted.
func (l Ledger) Guests(ctx context.Context, householdID string, withDeleted bool) ([]GuestRow, error) {
	q := `SELECT ` + guestCols + ` FROM household_guests WHERE household_id = ?`
	if !withDeleted {
		q += ` AND deleted_at IS NULL`
	}
	rows, err := l.q.QueryContext(ctx, q+` ORDER BY created_at, id`, householdID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []GuestRow
	for rows.Next() {
		g, err := scanGuest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (l Ledger) SoftDeleteGuest(ctx context.Context, id string, now int64) error {
	return affected(l.q.ExecContext(ctx, `UPDATE household_guests SET deleted_at = ? WHERE id = ? AND deleted_at IS NULL`, now, id))
}

// --- Payers

// TransactionPayer is the Member who paid a Shared line when it is not its Account's User ("" for none).
func (l Ledger) TransactionPayer(ctx context.Context, transactionID string) (string, error) {
	var m string
	err := l.q.QueryRowContext(ctx, `SELECT member_id FROM transaction_payers WHERE transaction_id = ?`, transactionID).Scan(&m)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return m, err
}

func (l Ledger) PutTransactionPayer(ctx context.Context, transactionID, householdID, memberID string) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO transaction_payers (transaction_id, household_id, member_id) VALUES (?, ?, ?)
		ON CONFLICT (transaction_id) DO UPDATE SET household_id = excluded.household_id, member_id = excluded.member_id`,
		transactionID, householdID, memberID)
	return err
}

func (l Ledger) DeleteTransactionPayer(ctx context.Context, transactionID string) error {
	_, err := l.q.ExecContext(ctx, `DELETE FROM transaction_payers WHERE transaction_id = ?`, transactionID)
	return err
}

// --- Balance lines

// SharingLineRow is a non-deleted line of a Household (of a Transfer, only the leg out of a joint Account to a
// personal one) that may move a Member balance, with what
// decides how: the User of its Account ("" for a joint one), its Personal charge, its payer and the Split
// rules of the line and of the Recurring charge it settles.
type SharingLineRow struct {
	ID, Date, Currency           string
	AmountMinor                  int64
	AccountOwner, Charged, Payer string
	ChangedAt                    int64 // last edit of the line or of its own override (unix seconds)
	RuleJSON, ChargeRuleJSON     string
	Reimbursed                   string // the User whose personal Account a Transfer out of the joint Account went to
}

// SharingLines lists the lines of a Household that may move a Member balance (decided by the ledger), by date.
func (l Ledger) SharingLines(ctx context.Context, householdID string) ([]SharingLineRow, error) {
	rows, err := l.q.QueryContext(ctx, `SELECT t.id, t.date, t.currency, t.amount_minor, COALESCE(a.owner_user_id, ''),
			COALESCE(t.charged_user_id, ''), COALESCE(p.member_id, ''), COALESCE(r.rule_json, ''), COALESCE(cr.rule_json, ''), t.updated_at, COALESCE(r.updated_at, 0),
			COALESCE(la.owner_user_id, '')
		FROM transactions t JOIN accounts a ON a.id = t.account_id
		LEFT JOIN transaction_payers p ON p.transaction_id = t.id AND p.household_id = t.household_id
		LEFT JOIN split_rules r ON r.scope = 'transaction' AND r.scope_id = t.id AND r.household_id = t.household_id
		LEFT JOIN due_items d ON d.transaction_id = t.id
		LEFT JOIN split_rules cr ON cr.scope = 'charge' AND cr.scope_id = d.charge_id AND cr.household_id = t.household_id
		LEFT JOIN transactions leg ON leg.transfer_id = t.transfer_id AND leg.id <> t.id AND leg.deleted_at IS NULL
		LEFT JOIN accounts la ON la.id = leg.account_id
		WHERE t.household_id = ? AND t.deleted_at IS NULL
			AND (t.transfer_id IS NULL OR (a.owner_user_id IS NULL AND t.amount_minor < 0 AND la.owner_user_id IS NOT NULL))
			AND t.amount_minor <> 0 AND (t.owner_user_id IS NULL OR t.charged_user_id IS NOT NULL)
		ORDER BY t.date, t.id`, householdID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []SharingLineRow
	for rows.Next() {
		var r SharingLineRow
		var ruleAt int64
		if err := rows.Scan(&r.ID, &r.Date, &r.Currency, &r.AmountMinor, &r.AccountOwner, &r.Charged, &r.Payer,
			&r.RuleJSON, &r.ChargeRuleJSON, &r.ChangedAt, &ruleAt, &r.Reimbursed); err != nil {
			return nil, err
		}
		r.ChangedAt = max(r.ChangedAt, ruleAt)
		out = append(out, r)
	}
	return out, rows.Err()
}

// --- Settlements

// SettlementRow is a row of settlements.
type SettlementRow struct {
	ID, HouseholdID, From, To, Currency, Date, Status, TransactionID, CreatedBy string
	PaidTransactionID                                                           string // the debtor's line
	AmountMinor, CreatedAt, UpdatedAt                                           int64
}

const settlementCols = `id, household_id, from_member_id, to_member_id, currency, date, status, COALESCE(transaction_id, ''),
	COALESCE(created_by, ''), amount_minor, created_at, updated_at, COALESCE(paid_transaction_id, '')`

func scanSettlement(row interface{ Scan(...any) error }) (SettlementRow, error) {
	var s SettlementRow
	err := row.Scan(&s.ID, &s.HouseholdID, &s.From, &s.To, &s.Currency, &s.Date, &s.Status, &s.TransactionID,
		&s.CreatedBy, &s.AmountMinor, &s.CreatedAt, &s.UpdatedAt, &s.PaidTransactionID)
	return s, one(err)
}

func (l Ledger) InsertSettlement(ctx context.Context, s SettlementRow) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO settlements (id, household_id, from_member_id, to_member_id, currency, date,
		status, transaction_id, created_by, amount_minor, created_at, updated_at) VALUES (`+placeholders(12)+`)`,
		s.ID, s.HouseholdID, s.From, s.To, s.Currency, s.Date, s.Status, nullable(s.TransactionID), nullable(s.CreatedBy),
		s.AmountMinor, s.CreatedAt, s.UpdatedAt)
	return uniqueViolation(err)
}

// UpdateSettlement writes the status, the linked Transaction and the update stamp.
func (l Ledger) UpdateSettlement(ctx context.Context, s SettlementRow) error {
	return uniqueViolation(affected(l.q.ExecContext(ctx, `UPDATE settlements SET status = ?, transaction_id = ?, paid_transaction_id = ?,
		updated_at = ? WHERE id = ?`, s.Status, nullable(s.TransactionID), nullable(s.PaidTransactionID), s.UpdatedAt, s.ID)))
}

func (l Ledger) Settlement(ctx context.Context, id string) (SettlementRow, error) {
	return scanSettlement(l.q.QueryRowContext(ctx, `SELECT `+settlementCols+` FROM settlements WHERE id = ?`, id))
}

// SettlementOf is the Settlement that links a Transaction, as the creditor's proof or the debtor's payment, among
// those that count. ErrNotFound when none does.
func (l Ledger) SettlementOf(ctx context.Context, transactionID string) (SettlementRow, error) {
	return scanSettlement(l.q.QueryRowContext(ctx, `SELECT `+settlementCols+` FROM settlements
		WHERE status <> 'cancelled' AND (transaction_id = ? OR paid_transaction_id = ?)
		ORDER BY created_at DESC LIMIT 1`, transactionID, transactionID))
}

// Settlements lists a Household's Settlements, newest first.
func (l Ledger) Settlements(ctx context.Context, householdID string) ([]SettlementRow, error) {
	rows, err := l.q.QueryContext(ctx, `SELECT `+settlementCols+` FROM settlements WHERE household_id = ?
		ORDER BY created_at DESC, id DESC`, householdID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []SettlementRow
	for rows.Next() {
		s, err := scanSettlement(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// --- Default rule versions

// VersionRow is one version of a Household's default Split rule.
type VersionRow struct {
	EffectiveFrom, RuleJSON string
}

// SplitVersions lists a Household's default rule versions by effective date.
func (l Ledger) SplitVersions(ctx context.Context, householdID string) ([]VersionRow, error) {
	rows, err := l.q.QueryContext(ctx, `SELECT effective_from, rule_json FROM household_split_versions
		WHERE household_id = ? ORDER BY effective_from`, householdID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []VersionRow
	for rows.Next() {
		var v VersionRow
		if err := rows.Scan(&v.EffectiveFrom, &v.RuleJSON); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// PutSplitVersion stores a version, replacing the one with the same date.
func (l Ledger) PutSplitVersion(ctx context.Context, householdID, from, ruleJSON, by string, at int64) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO household_split_versions (household_id, effective_from, rule_json, updated_by, updated_at)
		VALUES (?, ?, ?, ?, ?) ON CONFLICT (household_id, effective_from) DO UPDATE SET rule_json = excluded.rule_json,
		updated_by = excluded.updated_by, updated_at = excluded.updated_at`, householdID, from, ruleJSON, nullable(by), at)
	return err
}

// ScopedRule is a stored override and what it belongs to.
type ScopedRule struct{ ScopeID, RuleJSON string }

// SplitRulesOf lists a Household's overrides of one scope.
func (l Ledger) SplitRulesOf(ctx context.Context, householdID, scope string) ([]ScopedRule, error) {
	rows, err := l.q.QueryContext(ctx, `SELECT scope_id, rule_json FROM split_rules WHERE household_id = ? AND scope = ?
		ORDER BY scope_id`, householdID, scope)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []ScopedRule
	for rows.Next() {
		var r ScopedRule
		if err := rows.Scan(&r.ScopeID, &r.RuleJSON); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// --- Membership history

// PeriodRow is a stay of a Member (User or Guest) in a Household; LeftAt 0 means still a Member.
type PeriodRow struct {
	MemberID         string
	JoinedAt, LeftAt int64
}

// Periods lists a Household's stays, by join time.
func (l Ledger) Periods(ctx context.Context, householdID string) ([]PeriodRow, error) {
	rows, err := l.q.QueryContext(ctx, `SELECT member_id, joined_at, COALESCE(left_at, 0) FROM member_periods
		WHERE household_id = ? ORDER BY joined_at, member_id`, householdID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []PeriodRow
	for rows.Next() {
		var p PeriodRow
		if err := rows.Scan(&p.MemberID, &p.JoinedAt, &p.LeftAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// StartPeriod records that a Member joined at the given time (0: from the beginning).
func (l Ledger) StartPeriod(ctx context.Context, householdID, memberID string, at int64) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO member_periods (household_id, member_id, joined_at) VALUES (?, ?, ?)`,
		householdID, memberID, at)
	return err
}

// EndPeriod records that a Member left (their open stay, if any).
func (l Ledger) EndPeriod(ctx context.Context, householdID, memberID string, at int64) error {
	_, err := l.q.ExecContext(ctx, `UPDATE member_periods SET left_at = ? WHERE household_id = ? AND member_id = ?
		AND left_at IS NULL`, at, householdID, memberID)
	return err
}

// UserName is the display name (login when empty) of a User; ErrNotFound when gone.
func (l Ledger) UserName(ctx context.Context, userID string) (string, error) {
	var login, display string
	err := l.q.QueryRowContext(ctx, `SELECT login, COALESCE(display_name, '') FROM users WHERE id = ?`, userID).Scan(&login, &display)
	if err != nil {
		return "", one(err)
	}
	if display != "" {
		return display, nil
	}
	return login, nil
}
