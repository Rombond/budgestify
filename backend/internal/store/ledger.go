package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// Ledger is the SQL of the ledger (internal/ledger owns the rules: who sees and changes what). Get one from
// LedgerRead (read pool) or inside LedgerWrite (one write transaction). Missing rows are ErrNotFound.
type Ledger struct{ q queryer }

type queryer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// LedgerRead reads on the read pool.
func (s *Store) LedgerRead() Ledger { return Ledger{q: s.read} }

// LedgerWrite runs fn in one write transaction, committed if fn returns nil.
func (s *Store) LedgerWrite(ctx context.Context, fn func(Ledger) error) error {
	return s.inTx(ctx, func(tx *sql.Tx) error { return fn(Ledger{q: tx}) })
}

// HouseholdRow is a row of households.
type HouseholdRow struct {
	ID, Name, ReferenceCurrency, CreatedBy string
	CreatedAt, UpdatedAt                   int64
}

// MemberRow is a row of members joined with its user.
type MemberRow struct {
	HouseholdID, UserID, Login, DisplayName, Role string
	CreatedAt                                     int64
}

// AccountRow is a row of accounts. Exactly one of OwnerUserID and HouseholdID is set.
type AccountRow struct {
	ID, OwnerUserID, HouseholdID, Name, Type, InvestmentSubtype, Currency string
	OpeningBalanceMinor                                                   int64
	Hidden, Archived                                                      bool
	CreatedAt, UpdatedAt, DeletedAt                                       int64 // DeletedAt 0: not deleted
}

// CategoryRow is a row of categories. Exactly one of HouseholdID and OwnerUserID is set.
type CategoryRow struct {
	ID, HouseholdID, OwnerUserID, ParentID, SeedKey, Name string
	CreatedAt, UpdatedAt                                  int64
}

// TransactionRow is a row of transactions. OwnerUserID "" with a HouseholdID means Shared; DeletedAt 0 means
// not deleted.
type TransactionRow struct {
	ID, AccountID        string
	AmountMinor          int64
	Currency, Date       string
	Description          string
	HouseholdID          string
	OwnerUserID          string
	ChargedUserID        string // Personal charge of this Member ("" for none)
	CategoryID, Note     string
	Tags                 []string
	TransferID, Rate     string
	CreatedBy            string
	CreatedAt, UpdatedAt int64
	DeletedAt            int64
}

// AuditRow is a row of audit_log. Before/After are JSON, "" for none.
type AuditRow struct {
	ID, EntityType, EntityID, Action, ActorID string
	At                                        int64
	Before, After                             string
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func one(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func affected(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(ErrNotFound, err)
	}
	return nil
}

// placeholders is "?, ?, ?" for n values.
func placeholders(n int) string { return strings.TrimSuffix(strings.Repeat("?, ", n), ", ") }

// --- Households and Members

func (l Ledger) InsertHousehold(ctx context.Context, h HouseholdRow) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO households (id, name, reference_currency, created_by, created_at,
		updated_at) VALUES (?, ?, ?, ?, ?, ?)`, h.ID, h.Name, h.ReferenceCurrency, nullable(h.CreatedBy), h.CreatedAt, h.UpdatedAt)
	return err
}

func (l Ledger) UpdateHousehold(ctx context.Context, h HouseholdRow) error {
	return affected(l.q.ExecContext(ctx, `UPDATE households SET name = ?, reference_currency = ?, updated_at = ?
		WHERE id = ?`, h.Name, h.ReferenceCurrency, h.UpdatedAt, h.ID))
}

const householdCols = `h.id, h.name, h.reference_currency, COALESCE(h.created_by, ''), h.created_at, h.updated_at`

func scanHousehold(row interface{ Scan(...any) error }) (HouseholdRow, error) {
	var h HouseholdRow
	err := row.Scan(&h.ID, &h.Name, &h.ReferenceCurrency, &h.CreatedBy, &h.CreatedAt, &h.UpdatedAt)
	return h, one(err)
}

func (l Ledger) Household(ctx context.Context, id string) (HouseholdRow, error) {
	return scanHousehold(l.q.QueryRowContext(ctx, `SELECT `+householdCols+` FROM households h WHERE h.id = ?`, id))
}

// HouseholdsOf lists the Households userID is a Member of, by name.
func (l Ledger) HouseholdsOf(ctx context.Context, userID string) ([]HouseholdRow, error) {
	rows, err := l.q.QueryContext(ctx, `SELECT `+householdCols+` FROM households h JOIN members m
		ON m.household_id = h.id WHERE m.user_id = ? ORDER BY h.name, h.id`, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []HouseholdRow
	for rows.Next() {
		h, err := scanHousehold(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (l Ledger) InsertMember(ctx context.Context, m MemberRow) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO members (household_id, user_id, role, created_at) VALUES (?, ?, ?, ?)`,
		m.HouseholdID, m.UserID, m.Role, m.CreatedAt)
	return err
}

func (l Ledger) UpdateMemberRole(ctx context.Context, householdID, userID, role string) error {
	return affected(l.q.ExecContext(ctx, `UPDATE members SET role = ? WHERE household_id = ? AND user_id = ?`,
		role, householdID, userID))
}

func (l Ledger) DeleteMember(ctx context.Context, householdID, userID string) error {
	return affected(l.q.ExecContext(ctx, `DELETE FROM members WHERE household_id = ? AND user_id = ?`, householdID, userID))
}

const memberSelect = `SELECT m.household_id, m.user_id, u.login, u.display_name, m.role, m.created_at
	FROM members m JOIN users u ON u.id = m.user_id`

func scanMember(row interface{ Scan(...any) error }) (MemberRow, error) {
	var m MemberRow
	err := row.Scan(&m.HouseholdID, &m.UserID, &m.Login, &m.DisplayName, &m.Role, &m.CreatedAt)
	return m, one(err)
}

// Member is userID's membership of householdID (ErrNotFound: not a Member).
func (l Ledger) Member(ctx context.Context, householdID, userID string) (MemberRow, error) {
	return scanMember(l.q.QueryRowContext(ctx, memberSelect+` WHERE m.household_id = ? AND m.user_id = ?`, householdID, userID))
}

// Members lists a Household's Members by join date.
func (l Ledger) Members(ctx context.Context, householdID string) ([]MemberRow, error) {
	rows, err := l.q.QueryContext(ctx, memberSelect+` WHERE m.household_id = ? ORDER BY m.created_at, u.login_key`, householdID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []MemberRow
	for rows.Next() {
		m, err := scanMember(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// Memberships lists userID's memberships.
func (l Ledger) Memberships(ctx context.Context, userID string) ([]MemberRow, error) {
	rows, err := l.q.QueryContext(ctx, memberSelect+` WHERE m.user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []MemberRow
	for rows.Next() {
		m, err := scanMember(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// UserIDByLogin finds a User by login, ignoring case.
func (l Ledger) UserIDByLogin(ctx context.Context, login string) (string, error) {
	var id string
	err := l.q.QueryRowContext(ctx, `SELECT id FROM users WHERE login_key = ?`, LoginKey(login)).Scan(&id)
	return id, one(err)
}

// UserLocale is a User's locale.
func (l Ledger) UserLocale(ctx context.Context, userID string) (string, error) {
	var loc string
	err := l.q.QueryRowContext(ctx, `SELECT locale FROM users WHERE id = ?`, userID).Scan(&loc)
	return loc, one(err)
}

// --- Accounts

const accountCols = `id, COALESCE(owner_user_id, ''), COALESCE(household_id, ''), name, type,
	COALESCE(investment_subtype, ''), currency, opening_balance_minor, hidden, archived, created_at, updated_at,
	COALESCE(deleted_at, 0)`

func scanAccount(row interface{ Scan(...any) error }) (AccountRow, error) {
	var a AccountRow
	err := row.Scan(&a.ID, &a.OwnerUserID, &a.HouseholdID, &a.Name, &a.Type, &a.InvestmentSubtype, &a.Currency,
		&a.OpeningBalanceMinor, &a.Hidden, &a.Archived, &a.CreatedAt, &a.UpdatedAt, &a.DeletedAt)
	return a, one(err)
}

func (l Ledger) InsertAccount(ctx context.Context, a AccountRow) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO accounts (id, owner_user_id, household_id, name, type,
		investment_subtype, currency, opening_balance_minor, hidden, archived, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, a.ID, nullable(a.OwnerUserID), nullable(a.HouseholdID), a.Name,
		a.Type, nullable(a.InvestmentSubtype), a.Currency, a.OpeningBalanceMinor, a.Hidden, a.Archived, a.CreatedAt, a.UpdatedAt)
	return err
}

// UpdateAccount writes every field but the owner and the currency, which never change.
func (l Ledger) UpdateAccount(ctx context.Context, a AccountRow) error {
	return affected(l.q.ExecContext(ctx, `UPDATE accounts SET name = ?, type = ?, investment_subtype = ?,
		opening_balance_minor = ?, hidden = ?, archived = ?, updated_at = ? WHERE id = ?`, a.Name, a.Type,
		nullable(a.InvestmentSubtype), a.OpeningBalanceMinor, a.Hidden, a.Archived, a.UpdatedAt, a.ID))
}

// SoftDeleteAccount marks an Account deleted.
func (l Ledger) SoftDeleteAccount(ctx context.Context, id string, now int64) error {
	return affected(l.q.ExecContext(ctx, `UPDATE accounts SET deleted_at = ?, updated_at = ? WHERE id = ?`, now, now, id))
}

func (l Ledger) Account(ctx context.Context, id string) (AccountRow, error) {
	return scanAccount(l.q.QueryRowContext(ctx, `SELECT `+accountCols+` FROM accounts WHERE id = ?`, id))
}

// Accounts lists the non-deleted personal Accounts of ownerUserID and joint Accounts of householdIDs, by name.
func (l Ledger) Accounts(ctx context.Context, ownerUserID string, householdIDs []string) ([]AccountRow, error) {
	q, args := `SELECT `+accountCols+` FROM accounts WHERE deleted_at IS NULL AND (owner_user_id = ?`, []any{ownerUserID}
	if len(householdIDs) > 0 {
		q += ` OR household_id IN (` + placeholders(len(householdIDs)) + `)`
		for _, h := range householdIDs {
			args = append(args, h)
		}
	}
	rows, err := l.q.QueryContext(ctx, q+`) ORDER BY name, id`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []AccountRow
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// AccountHasTransactions reports whether any Transaction, deleted or not, is on the Account.
func (l Ledger) AccountHasTransactions(ctx context.Context, id string) (bool, error) {
	var n int
	err := l.q.QueryRowContext(ctx, `SELECT count(*) FROM transactions WHERE account_id = ?`, id).Scan(&n)
	return n > 0, err
}

// --- Categories

const categoryCols = `id, COALESCE(household_id, ''), COALESCE(owner_user_id, ''), COALESCE(parent_id, ''),
	COALESCE(seed_key, ''), name, created_at, updated_at`

func scanCategory(row interface{ Scan(...any) error }) (CategoryRow, error) {
	var c CategoryRow
	err := row.Scan(&c.ID, &c.HouseholdID, &c.OwnerUserID, &c.ParentID, &c.SeedKey, &c.Name, &c.CreatedAt, &c.UpdatedAt)
	return c, one(err)
}

func (l Ledger) InsertCategory(ctx context.Context, c CategoryRow) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO categories (id, household_id, owner_user_id, parent_id, seed_key,
		name, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, c.ID, nullable(c.HouseholdID),
		nullable(c.OwnerUserID), nullable(c.ParentID), nullable(c.SeedKey), c.Name, c.CreatedAt, c.UpdatedAt)
	return err
}

// UpdateCategory writes the name and the parent.
func (l Ledger) UpdateCategory(ctx context.Context, c CategoryRow) error {
	return affected(l.q.ExecContext(ctx, `UPDATE categories SET name = ?, parent_id = ?, updated_at = ? WHERE id = ?`,
		c.Name, nullable(c.ParentID), c.UpdatedAt, c.ID))
}

func (l Ledger) DeleteCategory(ctx context.Context, id string) error {
	return affected(l.q.ExecContext(ctx, `DELETE FROM categories WHERE id = ?`, id))
}

func (l Ledger) Category(ctx context.Context, id string) (CategoryRow, error) {
	return scanCategory(l.q.QueryRowContext(ctx, `SELECT `+categoryCols+` FROM categories WHERE id = ?`, id))
}

// Categories lists a Household's categories (householdID set) or a User's personal ones, by name.
func (l Ledger) Categories(ctx context.Context, householdID, ownerUserID string) ([]CategoryRow, error) {
	q, arg := `SELECT `+categoryCols+` FROM categories WHERE household_id = ? ORDER BY name, id`, householdID
	if householdID == "" {
		q, arg = `SELECT `+categoryCols+` FROM categories WHERE owner_user_id = ? ORDER BY name, id`, ownerUserID
	}
	rows, err := l.q.QueryContext(ctx, q, arg)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []CategoryRow
	for rows.Next() {
		c, err := scanCategory(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// CategoryHasChildren reports whether a category has subcategories.
func (l Ledger) CategoryHasChildren(ctx context.Context, id string) (bool, error) {
	var n int
	err := l.q.QueryRowContext(ctx, `SELECT count(*) FROM categories WHERE parent_id = ?`, id).Scan(&n)
	return n > 0, err
}

// --- Household invitations

// HouseholdInvitationRow is a row of household_invitations, with the Household's name and the inviter's
// display name when read.
type HouseholdInvitationRow struct {
	ID, HouseholdID, InviteeUserID, Role, InvitedBy, Status string
	HouseholdName, InviterName                              string
	CreatedAt, RespondedAt                                  int64
}

func (l Ledger) InsertHouseholdInvitation(ctx context.Context, r HouseholdInvitationRow) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO household_invitations (id, household_id, invitee_user_id, role,
		invited_by, status, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`, r.ID, r.HouseholdID, r.InviteeUserID, r.Role,
		nullable(r.InvitedBy), r.Status, r.CreatedAt)
	return err
}

const invitationSelect = `SELECT i.id, i.household_id, i.invitee_user_id, i.role, COALESCE(i.invited_by, ''),
	i.status, h.name, COALESCE(u.display_name, ''), i.created_at, COALESCE(i.responded_at, 0)
	FROM household_invitations i JOIN households h ON h.id = i.household_id LEFT JOIN users u ON u.id = i.invited_by`

func scanInvitation(row interface{ Scan(...any) error }) (HouseholdInvitationRow, error) {
	var r HouseholdInvitationRow
	err := row.Scan(&r.ID, &r.HouseholdID, &r.InviteeUserID, &r.Role, &r.InvitedBy, &r.Status, &r.HouseholdName,
		&r.InviterName, &r.CreatedAt, &r.RespondedAt)
	return r, one(err)
}

// HouseholdInvitation reads one invitation.
func (l Ledger) HouseholdInvitation(ctx context.Context, id string) (HouseholdInvitationRow, error) {
	return scanInvitation(l.q.QueryRowContext(ctx, invitationSelect+` WHERE i.id = ?`, id))
}

// HouseholdInvitations lists the invitations with this status of a User (inviteeUserID) or, with householdID
// set, of a Household; oldest first.
func (l Ledger) HouseholdInvitations(ctx context.Context, inviteeUserID, householdID, status string) ([]HouseholdInvitationRow, error) {
	q, arg := invitationSelect+` WHERE i.invitee_user_id = ?`, inviteeUserID
	if householdID != "" {
		q, arg = invitationSelect+` WHERE i.household_id = ?`, householdID
	}
	rows, err := l.q.QueryContext(ctx, q+` AND i.status = ? ORDER BY i.created_at, i.id`, arg, status)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []HouseholdInvitationRow
	for rows.Next() {
		r, err := scanInvitation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RespondHouseholdInvitation sets a pending invitation's status (ErrNotFound if it is not pending).
func (l Ledger) RespondHouseholdInvitation(ctx context.Context, id, status string, now int64) error {
	return affected(l.q.ExecContext(ctx, `UPDATE household_invitations SET status = ?, responded_at = ?
		WHERE id = ? AND status = 'pending'`, status, now, id))
}

// --- Transactions

const txCols = `id, account_id, amount_minor, currency, date, description, COALESCE(household_id, ''),
	COALESCE(owner_user_id, ''), COALESCE(charged_user_id, ''), COALESCE(category_id, ''), note, tags, COALESCE(transfer_id, ''), COALESCE(rate, ''),
	COALESCE(created_by, ''), created_at, updated_at, COALESCE(deleted_at, 0)`

func scanTx(row interface{ Scan(...any) error }) (TransactionRow, error) {
	var t TransactionRow
	var tags string
	err := row.Scan(&t.ID, &t.AccountID, &t.AmountMinor, &t.Currency, &t.Date, &t.Description, &t.HouseholdID,
		&t.OwnerUserID, &t.ChargedUserID, &t.CategoryID, &t.Note, &tags, &t.TransferID, &t.Rate, &t.CreatedBy, &t.CreatedAt,
		&t.UpdatedAt, &t.DeletedAt)
	if err != nil {
		return t, one(err)
	}
	return t, json.Unmarshal([]byte(tags), &t.Tags)
}

func tagsJSON(tags []string) string {
	if tags == nil {
		tags = []string{}
	}
	b, _ := json.Marshal(tags)
	return string(b)
}

func (l Ledger) InsertTransaction(ctx context.Context, t TransactionRow) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO transactions (id, account_id, amount_minor, currency, date,
		description, household_id, owner_user_id, charged_user_id, category_id, note, tags, transfer_id, rate, created_by,
		created_at, updated_at) VALUES (`+placeholders(17)+`)`, t.ID, t.AccountID, t.AmountMinor, t.Currency, t.Date,
		t.Description, nullable(t.HouseholdID), nullable(t.OwnerUserID), nullable(t.ChargedUserID), nullable(t.CategoryID), t.Note, tagsJSON(t.Tags),
		nullable(t.TransferID), nullable(t.Rate), nullable(t.CreatedBy), t.CreatedAt, t.UpdatedAt)
	return err
}

// UpdateTransaction writes every field but the id, the Transfer link and the creation stamps.
func (l Ledger) UpdateTransaction(ctx context.Context, t TransactionRow) error {
	return affected(l.q.ExecContext(ctx, `UPDATE transactions SET account_id = ?, amount_minor = ?, currency = ?,
		date = ?, description = ?, household_id = ?, owner_user_id = ?, charged_user_id = ?, category_id = ?, note = ?,
		tags = ?, updated_at = ?, deleted_at = ? WHERE id = ?`, t.AccountID, t.AmountMinor, t.Currency, t.Date,
		t.Description, nullable(t.HouseholdID), nullable(t.OwnerUserID), nullable(t.ChargedUserID), nullable(t.CategoryID), t.Note, tagsJSON(t.Tags),
		t.UpdatedAt, nullableInt(t.DeletedAt), t.ID))
}

func nullableInt(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}

// Transaction reads a Transaction, deleted or not.
func (l Ledger) Transaction(ctx context.Context, id string) (TransactionRow, error) {
	return scanTx(l.q.QueryRowContext(ctx, `SELECT `+txCols+` FROM transactions WHERE id = ?`, id))
}

// TransactionsInCategory are the Transactions, deleted or not, in a category.
func (l Ledger) TransactionsInCategory(ctx context.Context, categoryID string) ([]TransactionRow, error) {
	return l.queryTx(ctx, `SELECT `+txCols+` FROM transactions WHERE category_id = ? ORDER BY id`, categoryID)
}

// TransferLegs are the Transactions of a Transfer, deleted or not.
func (l Ledger) TransferLegs(ctx context.Context, transferID string) ([]TransactionRow, error) {
	return l.queryTx(ctx, `SELECT `+txCols+` FROM transactions WHERE transfer_id = ? ORDER BY amount_minor, id`, transferID)
}

func (l Ledger) queryTx(ctx context.Context, q string, args ...any) ([]TransactionRow, error) {
	rows, err := l.q.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []TransactionRow
	for rows.Next() {
		t, err := scanTx(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// TransactionFilter selects non-deleted Transactions, newest first (date, then id, descending). Visibility is
// decided by the ledger and passed in: lines owned by OwnerUserID, plus Shared lines of SharedHouseholdIDs.
type TransactionFilter struct {
	OwnerUserID        string
	SharedHouseholdIDs []string
	AccountID          string
	HouseholdID        string
	CategoryID         string
	From, To           string // civil dates, inclusive; "" for open
	// AfterDate/AfterID: the last row of the previous page ("" for the first page).
	AfterDate, AfterID string
	Limit              int // 0: no limit
}

// Transactions lists Transactions matching f.
func (l Ledger) Transactions(ctx context.Context, f TransactionFilter) ([]TransactionRow, error) {
	vis := `owner_user_id = ?`
	args := []any{f.OwnerUserID}
	if len(f.SharedHouseholdIDs) > 0 {
		vis += ` OR (owner_user_id IS NULL AND household_id IN (` + placeholders(len(f.SharedHouseholdIDs)) + `))`
		for _, h := range f.SharedHouseholdIDs {
			args = append(args, h)
		}
	}
	q := `SELECT ` + txCols + ` FROM transactions WHERE deleted_at IS NULL AND (` + vis + `)`
	add := func(cond string, v any) {
		q += ` AND ` + cond
		args = append(args, v)
	}
	if f.AccountID != "" {
		add(`account_id = ?`, f.AccountID)
	}
	if f.HouseholdID != "" {
		add(`household_id = ?`, f.HouseholdID)
	}
	if f.CategoryID != "" {
		add(`category_id = ?`, f.CategoryID)
	}
	if f.From != "" {
		add(`date >= ?`, f.From)
	}
	if f.To != "" {
		add(`date <= ?`, f.To)
	}
	if f.AfterID != "" {
		q += ` AND (date < ? OR (date = ? AND id < ?))`
		args = append(args, f.AfterDate, f.AfterDate, f.AfterID)
	}
	q += ` ORDER BY date DESC, id DESC`
	if f.Limit > 0 {
		q += ` LIMIT ?`
		args = append(args, f.Limit)
	}
	return l.queryTx(ctx, q, args...)
}

// --- Audit

func (l Ledger) InsertAudit(ctx context.Context, a AuditRow) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO audit_log (id, entity_type, entity_id, action, actor_id, at,
		before_json, after_json) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, a.ID, a.EntityType, a.EntityID, a.Action,
		nullable(a.ActorID), a.At, nullable(a.Before), nullable(a.After))
	return err
}

// Audit lists an entity's audit rows, newest first (ids are time-ordered).
func (l Ledger) Audit(ctx context.Context, entityType, entityID string) ([]AuditRow, error) {
	rows, err := l.q.QueryContext(ctx, `SELECT id, entity_type, entity_id, action, COALESCE(actor_id, ''), at,
		COALESCE(before_json, ''), COALESCE(after_json, '') FROM audit_log WHERE entity_type = ? AND entity_id = ?
		ORDER BY at DESC, id DESC`, entityType, entityID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []AuditRow
	for rows.Next() {
		var a AuditRow
		if err := rows.Scan(&a.ID, &a.EntityType, &a.EntityID, &a.Action, &a.ActorID, &a.At, &a.Before, &a.After); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
