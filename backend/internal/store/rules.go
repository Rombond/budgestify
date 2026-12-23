package store

import "context"

// RuleRow is a row of categorisation_rules. Exactly one of HouseholdID and OwnerUserID is set. Sign is
// any | in | out; MinMinor/MaxMinor are nil when unbounded; ChargeID "" means the rule settles no Due item.
type RuleRow struct {
	ID, HouseholdID, OwnerUserID, Name string
	Position                           int
	Contains, StartsWith, AccountID    string
	MerchantKey                        string // exact Merchant condition, "" for none
	Sign, AmountCurrency               string
	MinMinor, MaxMinor                 *int64
	CategoryID, ChargeID, CreatedBy    string
	ShareHouseholdID                   string // a personal rule that also shares with this Household
	CreatedAt, UpdatedAt               int64
}

const ruleCols = `id, COALESCE(household_id, ''), COALESCE(owner_user_id, ''), name, position, contains, starts_with,
	COALESCE(account_id, ''), merchant_key, sign, amount_currency, min_minor, max_minor, category_id, COALESCE(charge_id, ''),
	COALESCE(created_by, ''), created_at, updated_at, COALESCE(share_household_id, '')`

func scanRule(row interface{ Scan(...any) error }) (RuleRow, error) {
	var r RuleRow
	err := row.Scan(&r.ID, &r.HouseholdID, &r.OwnerUserID, &r.Name, &r.Position, &r.Contains, &r.StartsWith, &r.AccountID,
		&r.MerchantKey, &r.Sign, &r.AmountCurrency, &r.MinMinor, &r.MaxMinor, &r.CategoryID, &r.ChargeID, &r.CreatedBy, &r.CreatedAt, &r.UpdatedAt, &r.ShareHouseholdID)
	return r, one(err)
}

func (l Ledger) InsertRule(ctx context.Context, r RuleRow) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO categorisation_rules (id, household_id, owner_user_id, name, position, contains,
		starts_with, account_id, merchant_key, sign, amount_currency, min_minor, max_minor, category_id, charge_id, created_by, created_at,
		updated_at, share_household_id) VALUES (`+placeholders(19)+`)`,
		r.ID, nullable(r.HouseholdID), nullable(r.OwnerUserID), r.Name, r.Position, r.Contains, r.StartsWith,
		nullable(r.AccountID), r.MerchantKey, r.Sign, r.AmountCurrency, r.MinMinor, r.MaxMinor, r.CategoryID, nullable(r.ChargeID),
		nullable(r.CreatedBy), r.CreatedAt, r.UpdatedAt, nullable(r.ShareHouseholdID))
	return err
}

// UpdateRule writes every field but the id, the owner, the position and the creation stamps.
func (l Ledger) UpdateRule(ctx context.Context, r RuleRow) error {
	return affected(l.q.ExecContext(ctx, `UPDATE categorisation_rules SET name = ?, contains = ?, starts_with = ?,
		account_id = ?, merchant_key = ?, sign = ?, amount_currency = ?, min_minor = ?, max_minor = ?, category_id = ?, charge_id = ?,
		share_household_id = ?, updated_at = ? WHERE id = ?`, r.Name, r.Contains, r.StartsWith, nullable(r.AccountID), r.MerchantKey, r.Sign, r.AmountCurrency,
		r.MinMinor, r.MaxMinor, r.CategoryID, nullable(r.ChargeID), nullable(r.ShareHouseholdID), r.UpdatedAt, r.ID))
}

func (l Ledger) SetRulePosition(ctx context.Context, id string, position int, now int64) error {
	return affected(l.q.ExecContext(ctx, `UPDATE categorisation_rules SET position = ?, updated_at = ? WHERE id = ?`,
		position, now, id))
}

// MerchantRuleKeys lists the id and Merchant key of every rule that has a Merchant condition.
func (l Ledger) MerchantRuleKeys(ctx context.Context) (map[string]string, error) {
	rows, err := l.q.QueryContext(ctx, `SELECT id, merchant_key FROM categorisation_rules WHERE merchant_key <> ''`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var id, key string
		if err := rows.Scan(&id, &key); err != nil {
			return nil, err
		}
		out[id] = key
	}
	return out, rows.Err()
}

// SetRuleMerchantKey rewrites a rule's Merchant condition (a derived value: no updated_at change).
func (l Ledger) SetRuleMerchantKey(ctx context.Context, id, key string) error {
	return affected(l.q.ExecContext(ctx, `UPDATE categorisation_rules SET merchant_key = ? WHERE id = ?`, key, id))
}

func (l Ledger) DeleteRule(ctx context.Context, id string) error {
	return affected(l.q.ExecContext(ctx, `DELETE FROM categorisation_rules WHERE id = ?`, id))
}

func (l Ledger) Rule(ctx context.Context, id string) (RuleRow, error) {
	return scanRule(l.q.QueryRowContext(ctx, `SELECT `+ruleCols+` FROM categorisation_rules WHERE id = ?`, id))
}

// RulesOf are the rules of one owner (a Household when householdID is set, else the User), in priority order.
func (l Ledger) RulesOf(ctx context.Context, ownerUserID, householdID string) ([]RuleRow, error) {
	q, arg := `owner_user_id = ?`, ownerUserID
	if householdID != "" {
		q, arg = `household_id = ?`, householdID
	}
	return l.queryRules(ctx, q, arg)
}

func (l Ledger) queryRules(ctx context.Context, where string, args ...any) ([]RuleRow, error) {
	rows, err := l.q.QueryContext(ctx, `SELECT `+ruleCols+` FROM categorisation_rules WHERE `+where+` ORDER BY position, id`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []RuleRow
	for rows.Next() {
		r, err := scanRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// TransferCandidates are the live Transactions that could be the other leg of a movement of amountMinor of
// ownerUserID's: on one of accountIDs but not exceptAccountID, the opposite amount in the same currency, dated in
// [from, to], not a Transfer leg (but one whose other leg is not followed here may find it), settling no Due item, with no Personal charge, and owned by ownerUserID or
// Shared on a joint Account (a Shared line on a personal Account is never a candidate), and not taken back by a User. Ordered by date then id.
func (l Ledger) TransferCandidates(ctx context.Context, ownerUserID string, accountIDs []string, exceptAccountID string, amountMinor int64, currency, from, to string) ([]TransactionRow, error) {
	if len(accountIDs) == 0 {
		return nil, nil
	}
	args := []any{-amountMinor, currency, from, to, exceptAccountID, ownerUserID}
	for _, a := range accountIDs {
		args = append(args, a)
	}
	return l.queryTx(ctx, `SELECT `+txCols+` FROM transactions WHERE amount_minor = ? AND currency = ?
		AND date >= ? AND date <= ? AND deleted_at IS NULL AND (transfer_id IS NULL OR `+loneLeg("transactions.")+`) AND account_id <> ?
		AND charged_user_id IS NULL
		AND (owner_user_id = ? OR (owner_user_id IS NULL AND household_id IS NOT NULL AND household_id =
			(SELECT a.household_id FROM accounts a WHERE a.id = transactions.account_id)))
		AND account_id IN (`+placeholders(len(accountIDs))+`) AND hands_off = ?
		AND NOT EXISTS (SELECT 1 FROM due_items d WHERE d.transaction_id = transactions.id)
		AND NOT `+settlementPayment("transactions.")+`
		ORDER BY date, id`, append(args, false)...)
}

// TransferPartners are the live Transactions a User may link to one of theirs as the other leg of a Transfer: like
// TransferCandidates, but of any amount and currency on the other side (in: they bring money in). At most limit, by
// date then id.
func (l Ledger) TransferPartners(ctx context.Context, ownerUserID string, accountIDs []string, exceptAccountID string, in bool, from, to string, limit int) ([]TransactionRow, error) {
	if len(accountIDs) == 0 {
		return nil, nil
	}
	sign := `<`
	if in {
		sign = `>`
	}
	args := []any{from, to, exceptAccountID, ownerUserID}
	for _, a := range accountIDs {
		args = append(args, a)
	}
	return l.queryTx(ctx, `SELECT `+txCols+` FROM transactions WHERE amount_minor `+sign+` 0
		AND date >= ? AND date <= ? AND deleted_at IS NULL AND transfer_id IS NULL AND account_id <> ?
		AND charged_user_id IS NULL
		AND (owner_user_id = ? OR (owner_user_id IS NULL AND household_id IS NOT NULL AND household_id =
			(SELECT a.household_id FROM accounts a WHERE a.id = transactions.account_id)))
		AND account_id IN (`+placeholders(len(accountIDs))+`)
		AND NOT EXISTS (SELECT 1 FROM due_items d WHERE d.transaction_id = transactions.id)
		AND NOT EXISTS (SELECT 1 FROM settlements s WHERE s.status <> 'cancelled' AND transactions.id IN (s.transaction_id, s.paid_transaction_id))
		ORDER BY date, id LIMIT ?`, append(args, limit)...)
}

// SettlesSomething reports whether a Transaction is matched to a Due item or recorded as a Settlement's payment.
// A cancelled Settlement's lines settle nothing, as settlementPayment already ignores them.
func (l Ledger) SettlesSomething(ctx context.Context, id string) (bool, error) {
	var n int
	err := l.q.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM due_items WHERE transaction_id = ?) +
		(SELECT count(*) FROM settlements WHERE status <> 'cancelled' AND (transaction_id = ? OR paid_transaction_id = ?))`, id, id, id).Scan(&n)
	return n > 0, err
}

// SetTransferRate stores the rate of a Transfer between two currencies on one of its legs.
func (l Ledger) SetTransferRate(ctx context.Context, id, rate string) error {
	return affected(l.q.ExecContext(ctx, `UPDATE transactions SET rate = ? WHERE id = ?`, nullable(rate), id))
}

// SetTransferID links a Transaction to a Transfer; "" unlinks it and clears its rate in the same statement.
func (l Ledger) SetTransferID(ctx context.Context, id, transferID string, now int64) error {
	if transferID == "" {
		return affected(l.q.ExecContext(ctx, `UPDATE transactions SET transfer_id = NULL, rate = NULL, updated_at = ? WHERE id = ?`, now, id))
	}
	return affected(l.q.ExecContext(ctx, `UPDATE transactions SET transfer_id = ?, updated_at = ? WHERE id = ?`, transferID, now, id))
}

// CountRulesInCategory counts the Categorisation rules that give a category.
func (l Ledger) CountRulesInCategory(ctx context.Context, categoryID string) (int, error) {
	var n int
	err := l.q.QueryRowContext(ctx, `SELECT count(*) FROM categorisation_rules WHERE category_id = ?`, categoryID).Scan(&n)
	return n, err
}
