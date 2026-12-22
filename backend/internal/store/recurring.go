package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// ErrConflict: a write broke a uniqueness rule (a Transaction already settling a Due item).
var ErrConflict = errors.New("conflict")

// uniqueViolation maps a unique-constraint failure to ErrConflict.
func uniqueViolation(err error) error {
	if err != nil && (strings.Contains(err.Error(), "UNIQUE constraint failed") || strings.Contains(err.Error(), "duplicate key")) {
		return errors.Join(ErrConflict, err)
	}
	return err
}

// LedgerReadTx runs fn in one read-only transaction on the read pool, so its reads see one snapshot.
func (s *Store) LedgerReadTx(ctx context.Context, fn func(Ledger) error) error {
	tx, err := s.read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	return fn(Ledger{q: tx})
}

// RecurringChargeRow is a row of recurring_charges. OwnerUserID "" with a HouseholdID means Shared; EndDate ""
// means open-ended; Count 0 means unlimited; DeletedAt 0 means not deleted.
type RecurringChargeRow struct {
	ID, HouseholdID, OwnerUserID, Name string
	AmountMinor                        int64
	Currency, AccountID, CategoryID    string
	Every                              int
	Unit, DayMode, StartDate, EndDate  string
	ProvisionFrom                      string // "": none
	Count, GraceDays                   int
	Archived                           bool
	CreatedBy                          string
	CreatedAt, UpdatedAt, DeletedAt    int64
	SetAside                           bool  // counts every month for its Monthly-equivalent amount
	AmountVaries                       bool  // an estimate: no price change is ever flagged
	IgnoredPriceMinor                  int64 // 0: none
	// Amounts are the amounts over time, oldest first; empty when AmountMinor has always been the one.
	Amounts []ChargeAmountRow
}

// ChargeAmountRow is what a charge amounts to from a civil date on ("" for the beginning).
type ChargeAmountRow struct {
	From  string
	Minor int64
}

// AmountOn is the amount in force on a civil date.
func (c RecurringChargeRow) AmountOn(date string) int64 {
	out := c.AmountMinor
	for i, a := range c.Amounts {
		if i == 0 || a.From <= date {
			out = a.Minor
		}
	}
	return out
}

// DueItemRow is a row of due_items: a Due item matched (TransactionID) or skipped. Tx is the linked
// Transaction as stored (deleted or not; zero when none or gone).
type DueItemRow struct {
	ChargeID, Date, TransactionID string
	Skipped                       bool
	UpdatedBy                     string
	UpdatedAt                     int64
	Tx                            TransactionRow
}

const chargeCols = `id, COALESCE(household_id, ''), COALESCE(owner_user_id, ''), name, amount_minor, currency,
	COALESCE(account_id, ''), COALESCE(category_id, ''), every_n, unit, day_mode, start_date, COALESCE(end_date, ''),
	occurrence_count, grace_days, archived, COALESCE(created_by, ''), created_at, updated_at, COALESCE(deleted_at, 0),
	COALESCE(provision_from, ''), amount_varies, COALESCE(ignored_price_minor, 0), set_aside`

func scanCharge(row interface{ Scan(...any) error }) (RecurringChargeRow, error) {
	var c RecurringChargeRow
	err := row.Scan(&c.ID, &c.HouseholdID, &c.OwnerUserID, &c.Name, &c.AmountMinor, &c.Currency, &c.AccountID,
		&c.CategoryID, &c.Every, &c.Unit, &c.DayMode, &c.StartDate, &c.EndDate, &c.Count, &c.GraceDays, &c.Archived,
		&c.CreatedBy, &c.CreatedAt, &c.UpdatedAt, &c.DeletedAt, &c.ProvisionFrom, &c.AmountVaries, &c.IgnoredPriceMinor, &c.SetAside)
	return c, one(err)
}

func (l Ledger) InsertRecurringCharge(ctx context.Context, c RecurringChargeRow) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO recurring_charges (id, household_id, owner_user_id, name,
		amount_minor, currency, account_id, category_id, every_n, unit, day_mode, start_date, end_date,
		occurrence_count, grace_days, archived, created_by, created_at, updated_at, provision_from, amount_varies, set_aside) VALUES (`+placeholders(22)+`)`,
		c.ID, nullable(c.HouseholdID), nullable(c.OwnerUserID), c.Name, c.AmountMinor, c.Currency, nullable(c.AccountID),
		nullable(c.CategoryID), c.Every, c.Unit, c.DayMode, c.StartDate, nullable(c.EndDate), c.Count, c.GraceDays,
		c.Archived, nullable(c.CreatedBy), c.CreatedAt, c.UpdatedAt, nullable(c.ProvisionFrom), c.AmountVaries, c.SetAside)
	return err
}

// UpdateRecurringCharge writes every field but the id and the creation stamps.
func (l Ledger) UpdateRecurringCharge(ctx context.Context, c RecurringChargeRow) error {
	return affected(l.q.ExecContext(ctx, `UPDATE recurring_charges SET household_id = ?, owner_user_id = ?, name = ?,
		amount_minor = ?, currency = ?, account_id = ?, category_id = ?, every_n = ?, unit = ?, day_mode = ?,
		start_date = ?, end_date = ?, occurrence_count = ?, grace_days = ?, archived = ?, updated_at = ?, deleted_at = ?,
		provision_from = ?, amount_varies = ?, set_aside = ? WHERE id = ?`, nullable(c.HouseholdID), nullable(c.OwnerUserID), c.Name, c.AmountMinor, c.Currency,
		nullable(c.AccountID), nullable(c.CategoryID), c.Every, c.Unit, c.DayMode, c.StartDate, nullable(c.EndDate),
		c.Count, c.GraceDays, c.Archived, c.UpdatedAt, nullableInt(c.DeletedAt), nullable(c.ProvisionFrom), c.AmountVaries, c.SetAside, c.ID))
}

// SetIgnoredPrice records the real price of a charge its User chose not to be told about.
func (l Ledger) SetIgnoredPrice(ctx context.Context, id string, minor int64) error {
	return affected(l.q.ExecContext(ctx, `UPDATE recurring_charges SET ignored_price_minor = ? WHERE id = ?`, minor, id))
}

// RecurringCharge reads a Recurring charge, deleted or not.
func (l Ledger) RecurringCharge(ctx context.Context, id string) (RecurringChargeRow, error) {
	c, err := scanCharge(l.q.QueryRowContext(ctx, `SELECT `+chargeCols+` FROM recurring_charges WHERE id = ?`, id))
	if err != nil {
		return c, err
	}
	list := []RecurringChargeRow{c}
	err = l.fillAmounts(ctx, list)
	return list[0], err
}

// fillAmounts reads the Amounts of charges.
func (l Ledger) fillAmounts(ctx context.Context, cs []RecurringChargeRow) error {
	at := map[string]int{}
	for i, c := range cs {
		at[c.ID] = i
	}
	for start := 0; start < len(cs); start += 500 {
		part := cs[start:min(start+500, len(cs))]
		args := make([]any, len(part))
		for i, c := range part {
			args[i] = c.ID
		}
		if err := func() error {
			rows, err := l.q.QueryContext(ctx, `SELECT charge_id, effective_from, amount_minor FROM recurring_charge_amounts
				WHERE charge_id IN (`+placeholders(len(part))+`) ORDER BY charge_id, effective_from`, args...)
			if err != nil {
				return err
			}
			defer func() { _ = rows.Close() }()
			for rows.Next() {
				var id string
				var a ChargeAmountRow
				if err := rows.Scan(&id, &a.From, &a.Minor); err != nil {
					return err
				}
				cs[at[id]].Amounts = append(cs[at[id]].Amounts, a)
			}
			return rows.Err()
		}(); err != nil {
			return err
		}
	}
	return nil
}

// SetChargeAmounts replaces the Amounts of a charge.
func (l Ledger) SetChargeAmounts(ctx context.Context, chargeID string, as []ChargeAmountRow) error {
	if _, err := l.q.ExecContext(ctx, `DELETE FROM recurring_charge_amounts WHERE charge_id = ?`, chargeID); err != nil {
		return err
	}
	for _, a := range as {
		if _, err := l.q.ExecContext(ctx, `INSERT INTO recurring_charge_amounts (charge_id, effective_from, amount_minor)
			VALUES (?, ?, ?)`, chargeID, a.From, a.Minor); err != nil {
			return err
		}
	}
	return nil
}

func (l Ledger) queryCharges(ctx context.Context, q string, args ...any) ([]RecurringChargeRow, error) {
	rows, err := l.q.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	var out []RecurringChargeRow
	for rows.Next() {
		c, err := scanCharge(rows)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		out = append(out, c)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	return out, l.fillAmounts(ctx, out)
}

// ChargeFilter selects non-deleted Recurring charges. Visibility is decided by the ledger: charges owned by
// OwnerUserID, plus Shared charges of SharedHouseholdIDs. HouseholdID and ChargeID narrow it.
type ChargeFilter struct {
	OwnerUserID        string
	SharedHouseholdIDs []string
	HouseholdID        string
	ChargeID           string
}

// where is the predicate on recurring_charges aliased c, and its arguments.
func (f ChargeFilter) where() (string, []any) {
	vis := `c.owner_user_id = ?`
	args := []any{f.OwnerUserID}
	if len(f.SharedHouseholdIDs) > 0 {
		vis += ` OR (c.owner_user_id IS NULL AND c.household_id IN (` + placeholders(len(f.SharedHouseholdIDs)) + `))`
		for _, h := range f.SharedHouseholdIDs {
			args = append(args, h)
		}
	}
	q := `c.deleted_at IS NULL AND (` + vis + `)`
	if f.HouseholdID != "" {
		q += ` AND c.household_id = ?`
		args = append(args, f.HouseholdID)
	}
	if f.ChargeID != "" {
		q += ` AND c.id = ?`
		args = append(args, f.ChargeID)
	}
	return q, args
}

// RecurringCharges lists the charges matching f, by name then id.
func (l Ledger) RecurringCharges(ctx context.Context, f ChargeFilter) ([]RecurringChargeRow, error) {
	where, args := f.where()
	return l.queryCharges(ctx, `SELECT `+chargeCols+` FROM recurring_charges c WHERE `+where+` ORDER BY c.name, c.id`, args...)
}

// RecurringChargesInCategory are the non-deleted charges in a category.
func (l Ledger) RecurringChargesInCategory(ctx context.Context, categoryID string) ([]RecurringChargeRow, error) {
	return l.queryCharges(ctx, `SELECT `+chargeCols+` FROM recurring_charges WHERE category_id = ? AND deleted_at IS NULL
		ORDER BY id`, categoryID)
}

// CountRecurringCharges counts the non-deleted charges of one owner: a User's own (ownerUserID) or a
// Household's Shared ones (householdID with ownerUserID "").
func (l Ledger) CountRecurringCharges(ctx context.Context, ownerUserID, householdID string) (int, error) {
	var n int
	var err error
	if ownerUserID != "" {
		err = l.q.QueryRowContext(ctx, `SELECT count(*) FROM recurring_charges WHERE owner_user_id = ? AND deleted_at IS NULL`, ownerUserID).Scan(&n)
	} else {
		err = l.q.QueryRowContext(ctx, `SELECT count(*) FROM recurring_charges WHERE owner_user_id IS NULL AND household_id = ?
			AND deleted_at IS NULL`, householdID).Scan(&n)
	}
	return n, err
}

// --- Due items

// dueCols reads due_items d with its Transaction t (LEFT JOIN), in scanTx order after the due columns.
const dueCols = `d.charge_id, d.date, COALESCE(d.transaction_id, ''), d.skipped, COALESCE(d.updated_by, ''), d.updated_at,
	COALESCE(t.id, ''), COALESCE(t.account_id, ''), COALESCE(t.amount_minor, 0), COALESCE(t.currency, ''),
	COALESCE(t.date, ''), COALESCE(t.description, ''), COALESCE(t.household_id, ''), COALESCE(t.owner_user_id, ''),
	COALESCE(t.charged_user_id, ''), COALESCE(t.category_id, ''), COALESCE(t.note, ''), COALESCE(t.tags, '[]'),
	COALESCE(t.transfer_id, ''), COALESCE(t.rate, ''), COALESCE(t.created_by, ''), COALESCE(t.created_at, 0),
	COALESCE(t.updated_at, 0), COALESCE(t.deleted_at, 0), COALESCE(t.category_source, ''), COALESCE(t.merchant_key, '')`

const dueFrom = ` FROM due_items d LEFT JOIN transactions t ON t.id = d.transaction_id`

func scanDue(row interface{ Scan(...any) error }) (DueItemRow, error) {
	var d DueItemRow
	var tags string
	t := &d.Tx
	err := row.Scan(&d.ChargeID, &d.Date, &d.TransactionID, &d.Skipped, &d.UpdatedBy, &d.UpdatedAt,
		&t.ID, &t.AccountID, &t.AmountMinor, &t.Currency, &t.Date, &t.Description, &t.HouseholdID, &t.OwnerUserID,
		&t.ChargedUserID, &t.CategoryID, &t.Note, &tags, &t.TransferID, &t.Rate, &t.CreatedBy, &t.CreatedAt,
		&t.UpdatedAt, &t.DeletedAt, &t.CategorySource, &t.MerchantKey)
	if err != nil {
		return d, one(err)
	}
	return d, jsonTags(tags, &t.Tags)
}

func (l Ledger) queryDue(ctx context.Context, q string, args ...any) ([]DueItemRow, error) {
	rows, err := l.q.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []DueItemRow
	for rows.Next() {
		d, err := scanDue(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// DueItem reads the stored Due item of a charge on a date (ErrNotFound when none is stored).
func (l Ledger) DueItem(ctx context.Context, chargeID, date string) (DueItemRow, error) {
	return scanDue(l.q.QueryRowContext(ctx, `SELECT `+dueCols+dueFrom+` WHERE d.charge_id = ? AND d.date = ?`, chargeID, date))
}

// DueItemOfTransaction reads the Due item a Transaction is linked to (ErrNotFound when none).
func (l Ledger) DueItemOfTransaction(ctx context.Context, transactionID string) (DueItemRow, error) {
	return scanDue(l.q.QueryRowContext(ctx, `SELECT `+dueCols+dueFrom+` WHERE d.transaction_id = ?`, transactionID))
}

// DueItems lists, in one query, the stored Due items within [from, to] ("" for open) of the charges matching
// f, by charge then date.
func (l Ledger) DueItems(ctx context.Context, f ChargeFilter, from, to string) ([]DueItemRow, error) {
	where, args := f.where()
	q := `SELECT ` + dueCols + dueFrom + ` JOIN recurring_charges c ON c.id = d.charge_id WHERE ` + where
	if from != "" {
		q += ` AND d.date >= ?`
		args = append(args, from)
	}
	if to != "" {
		q += ` AND d.date <= ?`
		args = append(args, to)
	}
	return l.queryDue(ctx, q+` ORDER BY d.charge_id, d.date`, args...)
}

// AllDueItems lists every stored Due item of one charge, by date.
func (l Ledger) AllDueItems(ctx context.Context, chargeID string) ([]DueItemRow, error) {
	return l.queryDue(ctx, `SELECT `+dueCols+dueFrom+` WHERE d.charge_id = ? ORDER BY d.date`, chargeID)
}

// PutDueItem stores a Due item's match or skip, replacing any previous one. ErrConflict when the Transaction
// is already linked to another Due item.
func (l Ledger) PutDueItem(ctx context.Context, d DueItemRow) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO due_items (charge_id, date, transaction_id, skipped, updated_by,
		updated_at) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (charge_id, date) DO UPDATE SET
		transaction_id = excluded.transaction_id, skipped = excluded.skipped, updated_by = excluded.updated_by,
		updated_at = excluded.updated_at`, d.ChargeID, d.Date, nullable(d.TransactionID), d.Skipped,
		nullable(d.UpdatedBy), d.UpdatedAt)
	return uniqueViolation(err)
}

// DeleteDueItem removes a stored Due item (it goes back to its computed state).
func (l Ledger) DeleteDueItem(ctx context.Context, chargeID, date string) error {
	_, err := l.q.ExecContext(ctx, `DELETE FROM due_items WHERE charge_id = ? AND date = ?`, chargeID, date)
	return err
}

// MatchCandidates are the Transactions that could settle a Due item of a charge owned by ownerUserID (or Shared
// with householdID when ownerUserID is ""): non-deleted, not Transfer legs, in currency, of the given sign
// (negative or not), dated within [from, to], and not settling a Due item already. A link counts as settling
// only while the Transaction is still matchable to that link's charge (same rule as the ledger's matchable).
//
// vis is the actor's visibility (OwnerUserID and SharedHouseholdIDs, as in Transactions), applied as well for
// defence in depth. The closest dates to dueDate come first, then by id.
func (l Ledger) MatchCandidates(ctx context.Context, vis TransactionFilter, ownerUserID, householdID, currency string, negative bool, dueDate, from, to string) ([]TransactionRow, error) {
	visQ := `owner_user_id = ?`
	args := []any{vis.OwnerUserID}
	if len(vis.SharedHouseholdIDs) > 0 {
		visQ += ` OR (owner_user_id IS NULL AND household_id IN (` + placeholders(len(vis.SharedHouseholdIDs)) + `))`
		for _, h := range vis.SharedHouseholdIDs {
			args = append(args, h)
		}
	}
	q := `SELECT ` + txCols + ` FROM transactions WHERE (` + visQ + `) AND deleted_at IS NULL AND transfer_id IS NULL
		AND currency = ? AND date >= ? AND date <= ?`
	args = append(args, currency, from, to)
	if negative {
		q += ` AND amount_minor < 0`
	} else {
		q += ` AND amount_minor > 0`
	}
	if ownerUserID != "" {
		q += ` AND owner_user_id = ?`
		args = append(args, ownerUserID)
	} else {
		q += ` AND owner_user_id IS NULL AND household_id = ?`
		args = append(args, householdID)
	}
	q += ` AND NOT EXISTS (SELECT 1 FROM due_items d JOIN recurring_charges c ON c.id = d.charge_id
		WHERE d.transaction_id = transactions.id AND c.deleted_at IS NULL AND c.currency = transactions.currency
		AND (c.amount_minor < 0) = (transactions.amount_minor < 0)
		AND (c.owner_user_id = transactions.owner_user_id OR (c.owner_user_id IS NULL
			AND transactions.owner_user_id IS NULL AND c.household_id = transactions.household_id)))
		ORDER BY ABS(julianday(date) - julianday(?)), id LIMIT 1000`
	args = append(args, dueDate)
	return l.queryTx(ctx, q, args...)
}

func jsonTags(s string, out *[]string) error { return json.Unmarshal([]byte(s), out) }
