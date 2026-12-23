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
	Kind                                   string // home | trip
	Timezone                               string // IANA name, "" for the server's default
	CreatedAt, UpdatedAt                   int64
	ArchivedAt                             int64 // 0: not archived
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
	Color, Icon                                                           string // #RRGGBB and a lucide icon name
	CreatedAt, UpdatedAt, DeletedAt                                       int64  // DeletedAt 0: not deleted
}

// CategoryRow is a row of categories. Exactly one of HouseholdID and OwnerUserID is set.
type CategoryRow struct {
	ID, HouseholdID, OwnerUserID, ParentID, SeedKey, Name string
	Kind                                                  string // expense | income
	NameCustom                                            bool   // a seeded category a User renamed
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
	MerchantKey          string // internal/merchant.Key of Description
	CategorySource       string // where CategoryID came from (see SourceUser...); "" when it has no category
	Tags                 []string
	TransferID, Rate     string
	CreatedBy            string
	CreatedAt, UpdatedAt int64
	DeletedAt            int64
	ExternalID           string // provider id of an imported line ("" for typed ones); written on insert only
	ConnectionID         string // the connection that imported it; written on insert only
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
	if h.Kind == "" {
		h.Kind = "home"
	}
	_, err := l.q.ExecContext(ctx, `INSERT INTO households (id, name, reference_currency, created_by, created_at,
		updated_at, kind, timezone) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, h.ID, h.Name, h.ReferenceCurrency, nullable(h.CreatedBy), h.CreatedAt, h.UpdatedAt, h.Kind, h.Timezone)
	return err
}

func (l Ledger) UpdateHousehold(ctx context.Context, h HouseholdRow) error {
	return affected(l.q.ExecContext(ctx, `UPDATE households SET name = ?, reference_currency = ?, timezone = ?, archived_at = ?, updated_at = ?
		WHERE id = ?`, h.Name, h.ReferenceCurrency, h.Timezone, nullableInt(h.ArchivedAt), h.UpdatedAt, h.ID))
}

// HouseholdInUse reports whether anything was ever recorded in a Household: an Account, a Transaction, a Recurring
// charge (deleted ones included) or a Settlement.
func (l Ledger) HouseholdInUse(ctx context.Context, id string) (bool, error) {
	var n int
	err := l.q.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM accounts WHERE household_id = ?) + (SELECT count(*) FROM transactions
		WHERE household_id = ?) + (SELECT count(*) FROM recurring_charges WHERE household_id = ?) + (SELECT count(*) FROM settlements
		WHERE household_id = ?)`, id, id, id, id).Scan(&n)
	return n > 0, err
}

// DeleteHousehold removes a Household and everything that only describes it (categories, Caps, rules, members).
func (l Ledger) DeleteHousehold(ctx context.Context, id string) error {
	return affected(l.q.ExecContext(ctx, `DELETE FROM households WHERE id = ?`, id))
}

const householdCols = `h.id, h.name, h.reference_currency, COALESCE(h.created_by, ''), h.created_at, h.updated_at, h.kind, h.timezone, COALESCE(h.archived_at, 0)`

func scanHousehold(row interface{ Scan(...any) error }) (HouseholdRow, error) {
	var h HouseholdRow
	err := row.Scan(&h.ID, &h.Name, &h.ReferenceCurrency, &h.CreatedBy, &h.CreatedAt, &h.UpdatedAt, &h.Kind, &h.Timezone, &h.ArchivedAt)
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
	// a former Member's alert preferences about the Household go with the membership
	if _, err := l.q.ExecContext(ctx, `DELETE FROM notification_muted_households WHERE household_id = ? AND user_id = ?`,
		householdID, userID); err != nil {
		return err
	}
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

// UserPersonal is the currency and time zone a User chose for their personal tree ("" for none).
func (l Ledger) UserPersonal(ctx context.Context, userID string) (currency, timezone string, err error) {
	err = l.q.QueryRowContext(ctx, `SELECT COALESCE(currency, ''), COALESCE(timezone, '') FROM users WHERE id = ?`, userID).Scan(&currency, &timezone)
	return currency, timezone, one(err)
}

// UserLocale is a User's locale.
func (l Ledger) UserLocale(ctx context.Context, userID string) (string, error) {
	var loc string
	err := l.q.QueryRowContext(ctx, `SELECT locale FROM users WHERE id = ?`, userID).Scan(&loc)
	return loc, one(err)
}

// --- Accounts

const accountCols = `id, COALESCE(owner_user_id, ''), COALESCE(household_id, ''), name, type,
	COALESCE(investment_subtype, ''), currency, opening_balance_minor, hidden, archived, color, icon, created_at,
	updated_at, COALESCE(deleted_at, 0)`

func scanAccount(row interface{ Scan(...any) error }) (AccountRow, error) {
	var a AccountRow
	err := row.Scan(&a.ID, &a.OwnerUserID, &a.HouseholdID, &a.Name, &a.Type, &a.InvestmentSubtype, &a.Currency,
		&a.OpeningBalanceMinor, &a.Hidden, &a.Archived, &a.Color, &a.Icon, &a.CreatedAt, &a.UpdatedAt, &a.DeletedAt)
	return a, one(err)
}

func (l Ledger) InsertAccount(ctx context.Context, a AccountRow) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO accounts (id, owner_user_id, household_id, name, type,
		investment_subtype, currency, opening_balance_minor, hidden, archived, color, icon, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, a.ID, nullable(a.OwnerUserID), nullable(a.HouseholdID), a.Name,
		a.Type, nullable(a.InvestmentSubtype), a.Currency, a.OpeningBalanceMinor, a.Hidden, a.Archived, a.Color, a.Icon,
		a.CreatedAt, a.UpdatedAt)
	return err
}

// UpdateAccount writes every field but the owner and the currency, which never change here (see MoveAccount).
func (l Ledger) UpdateAccount(ctx context.Context, a AccountRow) error {
	return affected(l.q.ExecContext(ctx, `UPDATE accounts SET name = ?, type = ?, investment_subtype = ?,
		opening_balance_minor = ?, hidden = ?, archived = ?, color = ?, icon = ?, updated_at = ? WHERE id = ?`, a.Name, a.Type,
		nullable(a.InvestmentSubtype), a.OpeningBalanceMinor, a.Hidden, a.Archived, a.Color, a.Icon, a.UpdatedAt, a.ID))
}

// SetAccountOwner moves an Account to a User (personal) or a Household (joint): exactly one of ownerUserID and
// householdID is set.
func (l Ledger) SetAccountOwner(ctx context.Context, id, ownerUserID, householdID string, now int64) error {
	return affected(l.q.ExecContext(ctx, `UPDATE accounts SET owner_user_id = ?, household_id = ?, updated_at = ?
		WHERE id = ?`, nullable(ownerUserID), nullable(householdID), now, id))
}

// AccountLines are every Transaction of an Account, deleted or not.
func (l Ledger) AccountLines(ctx context.Context, accountID string) ([]TransactionRow, error) {
	return l.queryTx(ctx, `SELECT `+txCols+` FROM transactions WHERE account_id = ? ORDER BY id`, accountID)
}

// AccountMoveFacts counts what ties an Account to its current owner beyond the visibility of its lines.
type AccountMoveFacts struct {
	SharedLines     int // live lines owned by a Household (they move Member balances)
	PersonalCharge  int // live lines marked as a Personal charge, or with a payer, or a Split rule override
	SharedElsewhere int // those of another Household than the one it goes to
	OtherMatches    int // live lines settling a Settlement, or a Due item of a charge that will not be with them
	Connections     int // accounts of another User's bank connections mapped to it
	ForeignLines    int // live lines not recorded by the actor (an imported line counts unless the actor's own connection brought it)
	ForeignOps      int // live investment Operations not recorded by the actor
}

// AccountMoveFacts reads the AccountMoveFacts of an Account for actor, moving it to a Household or ("") to their own.
func (l Ledger) AccountMoveFacts(ctx context.Context, id, actor, householdID string) (AccountMoveFacts, error) {
	var f AccountMoveFacts
	live := `FROM transactions t WHERE t.account_id = ? AND t.deleted_at IS NULL`
	for _, q := range []struct {
		dst  *int
		sql  string
		args []any
	}{
		{&f.SharedLines, `SELECT count(*) ` + live + ` AND t.owner_user_id IS NULL`, nil},
		{&f.PersonalCharge, `SELECT count(*) ` + live + ` AND (t.charged_user_id IS NOT NULL
			OR EXISTS (SELECT 1 FROM transaction_payers p WHERE p.transaction_id = t.id)
			OR EXISTS (SELECT 1 FROM split_rules r WHERE r.scope = 'transaction' AND r.scope_id = t.id))`, nil},
		{&f.SharedElsewhere, `SELECT count(*) ` + live + ` AND t.owner_user_id IS NULL AND t.household_id <> ?`, []any{householdID}},
		{&f.OtherMatches, `SELECT count(*) ` + live + ` AND (EXISTS (SELECT 1 FROM due_items d JOIN recurring_charges c ON c.id = d.charge_id
				WHERE d.transaction_id = t.id AND NOT (
					(? <> '' AND ((c.owner_user_id IS NULL AND c.household_id = ?) OR (c.owner_user_id = ? AND c.household_id IS NULL AND c.account_id = t.account_id)))
					OR (? = '' AND c.owner_user_id = ? AND c.household_id IS NULL)))
			OR EXISTS (SELECT 1 FROM settlements s WHERE t.id IN (s.transaction_id, s.paid_transaction_id)))`,
			[]any{householdID, householdID, actor, householdID, actor}},
		{&f.Connections, `SELECT count(*) FROM bank_connection_accounts b JOIN bank_connections c ON c.id = b.connection_id
			WHERE b.account_id = ? AND c.user_id <> ?`, []any{actor}},
		{&f.ForeignLines, `SELECT count(*) ` + live + ` AND (
			(t.created_by IS NOT NULL AND t.created_by <> ?)
			OR (t.created_by IS NULL AND NOT EXISTS (SELECT 1 FROM bank_connections c
				WHERE c.id = t.connection_id AND c.user_id = ?)))`, []any{actor, actor}},
		{&f.ForeignOps, `SELECT count(*) FROM investment_operations o WHERE o.account_id = ? AND o.deleted_at IS NULL
			AND (o.created_by IS NULL OR o.created_by <> ?)`, []any{actor}},
	} {
		if err := l.q.QueryRowContext(ctx, q.sql, append([]any{id}, q.args...)...).Scan(q.dst); err != nil {
			return f, err
		}
	}
	return f, nil
}

// ClearTransactionLinks drops the Personal charge, payer and Split rule override of a Transaction.
func (l Ledger) ClearTransactionLinks(ctx context.Context, id string) error {
	for _, q := range []string{
		`UPDATE transactions SET charged_user_id = NULL WHERE id = ?`,
		`DELETE FROM transaction_payers WHERE transaction_id = ?`,
		`DELETE FROM split_rules WHERE scope = 'transaction' AND scope_id = ?`,
	} {
		if _, err := l.q.ExecContext(ctx, q, id); err != nil {
			return err
		}
	}
	return nil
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
	COALESCE(seed_key, ''), name, kind, name_custom, created_at, updated_at`

func scanCategory(row interface{ Scan(...any) error }) (CategoryRow, error) {
	var c CategoryRow
	err := row.Scan(&c.ID, &c.HouseholdID, &c.OwnerUserID, &c.ParentID, &c.SeedKey, &c.Name, &c.Kind, &c.NameCustom, &c.CreatedAt, &c.UpdatedAt)
	return c, one(err)
}

func (l Ledger) InsertCategory(ctx context.Context, c CategoryRow) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO categories (id, household_id, owner_user_id, parent_id, seed_key,
		name, kind, name_custom, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, c.ID,
		nullable(c.HouseholdID), nullable(c.OwnerUserID), nullable(c.ParentID), nullable(c.SeedKey), c.Name, c.Kind,
		c.NameCustom, c.CreatedAt, c.UpdatedAt)
	return err
}

// UpdateCategory writes the name, the parent, the kind and whether the name is custom.
func (l Ledger) UpdateCategory(ctx context.Context, c CategoryRow) error {
	return affected(l.q.ExecContext(ctx, `UPDATE categories SET name = ?, parent_id = ?, kind = ?, name_custom = ?,
		updated_at = ? WHERE id = ?`, c.Name, nullable(c.ParentID), c.Kind, c.NameCustom, c.UpdatedAt, c.ID))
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

// HouseholdInvitationRow is a row of household_invitations, with the Household's name and the inviter's display
// name when read. InviteeUserID is "" when no User can accept it (unknown login, or one who declined too often).
// Status: pending | accepted | declined | revoked.
type HouseholdInvitationRow struct {
	ID, HouseholdID, InviteeUserID, InviteeLogin, Role, InvitedBy, Status string
	HouseholdName, InviterName                                            string
	JoinsFrom                                                             string // civil date, "" for none
	CreatedAt, ExpiresAt, RespondedAt                                     int64
}

func (l Ledger) InsertHouseholdInvitation(ctx context.Context, r HouseholdInvitationRow) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO household_invitations (id, household_id, invitee_user_id,
		invitee_login, invitee_login_key, role, invited_by, status, created_at, expires_at, joins_from)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, r.ID, r.HouseholdID, nullable(r.InviteeUserID), r.InviteeLogin,
		LoginKey(r.InviteeLogin), r.Role, nullable(r.InvitedBy), r.Status, r.CreatedAt, r.ExpiresAt, nullable(r.JoinsFrom))
	return err
}

const invitationSelect = `SELECT i.id, i.household_id, COALESCE(i.invitee_user_id, ''), i.invitee_login, i.role,
	COALESCE(i.invited_by, ''), i.status, h.name, COALESCE(u.display_name, ''), i.created_at, i.expires_at,
	COALESCE(i.responded_at, 0), COALESCE(i.joins_from, '')
	FROM household_invitations i JOIN households h ON h.id = i.household_id LEFT JOIN users u ON u.id = i.invited_by`

// liveInvitation: pending, not expired at ?, and its inviter is still an admin of the Household. liveSent also
// takes the undelivered ones (the invitee declined too often): only the Household's admins ever see those.
const (
	liveInvitation = ` AND i.status = 'pending'` + liveRest
	liveSent       = ` AND i.status IN ('pending', 'undelivered')` + liveRest
	liveRest       = ` AND i.expires_at > ? AND EXISTS (SELECT 1 FROM members ma
	WHERE ma.household_id = i.household_id AND ma.user_id = i.invited_by AND ma.role = 'admin')`
)

func scanInvitation(row interface{ Scan(...any) error }) (HouseholdInvitationRow, error) {
	var r HouseholdInvitationRow
	err := row.Scan(&r.ID, &r.HouseholdID, &r.InviteeUserID, &r.InviteeLogin, &r.Role, &r.InvitedBy, &r.Status,
		&r.HouseholdName, &r.InviterName, &r.CreatedAt, &r.ExpiresAt, &r.RespondedAt, &r.JoinsFrom)
	return r, one(err)
}

func (l Ledger) queryInvitations(ctx context.Context, live, where string, args ...any) ([]HouseholdInvitationRow, error) {
	rows, err := l.q.QueryContext(ctx, invitationSelect+` WHERE `+where+live+` ORDER BY i.created_at, i.id`, args...)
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

// LiveInvitationsOfUser lists the live invitations (pending, unexpired at now, inviter still an admin) addressed
// to a User, oldest first.
func (l Ledger) LiveInvitationsOfUser(ctx context.Context, userID string, now int64) ([]HouseholdInvitationRow, error) {
	return l.queryInvitations(ctx, liveInvitation, `i.invitee_user_id = ?`, userID, now)
}

// LiveInvitationsOfHousehold lists a Household's live invitations, oldest first.
func (l Ledger) LiveInvitationsOfHousehold(ctx context.Context, householdID string, now int64) ([]HouseholdInvitationRow, error) {
	return l.queryInvitations(ctx, liveSent, `i.household_id = ?`, householdID, now)
}

// LiveInvitationsOfLogin lists a Household's live invitations to this login (case ignored), oldest first.
func (l Ledger) LiveInvitationsOfLogin(ctx context.Context, householdID, login string, now int64) ([]HouseholdInvitationRow, error) {
	return l.queryInvitations(ctx, liveSent, `i.household_id = ? AND i.invitee_login_key = ?`, householdID, LoginKey(login), now)
}

// LiveSentInvitation reads one live invitation, undelivered ones included (ErrNotFound otherwise).
func (l Ledger) LiveSentInvitation(ctx context.Context, id string, now int64) (HouseholdInvitationRow, error) {
	return scanInvitation(l.q.QueryRowContext(ctx, invitationSelect+` WHERE i.id = ?`+liveSent, id, now))
}

// LiveHouseholdInvitation reads one live invitation (ErrNotFound otherwise).
func (l Ledger) LiveHouseholdInvitation(ctx context.Context, id string, now int64) (HouseholdInvitationRow, error) {
	return scanInvitation(l.q.QueryRowContext(ctx, invitationSelect+` WHERE i.id = ?`+liveInvitation, id, now))
}

// DeclinedHouseholdInvitations counts the invitations of householdID that userID declined.
func (l Ledger) DeclinedHouseholdInvitations(ctx context.Context, householdID, userID string) (int, error) {
	var n int
	err := l.q.QueryRowContext(ctx, `SELECT count(*) FROM household_invitations WHERE household_id = ?
		AND invitee_user_id = ? AND status = 'declined'`, householdID, userID).Scan(&n)
	return n, err
}

// RespondHouseholdInvitation sets a pending or undelivered invitation's status (ErrNotFound otherwise).
func (l Ledger) RespondHouseholdInvitation(ctx context.Context, id, status string, now int64) error {
	return affected(l.q.ExecContext(ctx, `UPDATE household_invitations SET status = ?, responded_at = ?
		WHERE id = ? AND status IN ('pending', 'undelivered')`, status, now, id))
}

// RevokeInvitationsBy revokes every pending or undelivered invitation that inviterID sent for householdID.
func (l Ledger) RevokeInvitationsBy(ctx context.Context, householdID, inviterID string, now int64) error {
	_, err := l.q.ExecContext(ctx, `UPDATE household_invitations SET status = 'revoked', responded_at = ?
		WHERE household_id = ? AND invited_by = ? AND status IN ('pending', 'undelivered')`, now, householdID, inviterID)
	return err
}

// --- Transactions

const txCols = `id, account_id, amount_minor, currency, date, description, COALESCE(household_id, ''),
	COALESCE(owner_user_id, ''), COALESCE(charged_user_id, ''), COALESCE(category_id, ''), note, tags, COALESCE(transfer_id, ''), COALESCE(rate, ''),
	COALESCE(created_by, ''), created_at, updated_at, COALESCE(deleted_at, 0), COALESCE(category_source, ''), merchant_key`

// scanTx scans txCols, then extra.
func scanTx(row interface{ Scan(...any) error }, extra ...any) (TransactionRow, error) {
	var t TransactionRow
	var tags string
	err := row.Scan(append([]any{&t.ID, &t.AccountID, &t.AmountMinor, &t.Currency, &t.Date, &t.Description, &t.HouseholdID,
		&t.OwnerUserID, &t.ChargedUserID, &t.CategoryID, &t.Note, &tags, &t.TransferID, &t.Rate, &t.CreatedBy, &t.CreatedAt,
		&t.UpdatedAt, &t.DeletedAt, &t.CategorySource, &t.MerchantKey}, extra...)...)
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
		created_at, updated_at, external_id, connection_id, category_source, merchant_key, search_text) VALUES (`+placeholders(22)+`)`, t.ID, t.AccountID, t.AmountMinor, t.Currency, t.Date,
		t.Description, nullable(t.HouseholdID), nullable(t.OwnerUserID), nullable(t.ChargedUserID), nullable(t.CategoryID), t.Note, tagsJSON(t.Tags),
		nullable(t.TransferID), nullable(t.Rate), nullable(t.CreatedBy), t.CreatedAt, t.UpdatedAt, nullable(t.ExternalID), nullable(t.ConnectionID), categorySource(t), t.MerchantKey, searchText(t))
	return err
}

// UpdateTransaction writes every field but the id, the Transfer link and the creation stamps.
func (l Ledger) UpdateTransaction(ctx context.Context, t TransactionRow) error {
	return affected(l.q.ExecContext(ctx, `UPDATE transactions SET account_id = ?, amount_minor = ?, currency = ?,
		date = ?, description = ?, household_id = ?, owner_user_id = ?, charged_user_id = ?, category_id = ?, note = ?,
		tags = ?, updated_at = ?, deleted_at = ?, category_source = ?, merchant_key = ?, search_text = ? WHERE id = ?`, t.AccountID, t.AmountMinor, t.Currency, t.Date,
		t.Description, nullable(t.HouseholdID), nullable(t.OwnerUserID), nullable(t.ChargedUserID), nullable(t.CategoryID), t.Note, tagsJSON(t.Tags),
		t.UpdatedAt, nullableInt(t.DeletedAt), categorySource(t), t.MerchantKey, searchText(t), t.ID))
}

// Category sources (ADR 0016).
const (
	SourceUser      = "user"
	SourceRule      = "rule"
	SourceLearned   = "learned"
	SourceConnector = "connector"
	SourceBuiltin   = "builtin"
)

// categorySource is the value stored: NULL without a category, and 'user' for a category written without a source
// (the safe reading: an automatic source is never assumed).
func categorySource(t TransactionRow) any {
	switch {
	case t.CategoryID == "":
		return nil
	case t.CategorySource == "":
		return SourceUser
	}
	return t.CategorySource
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

// TransactionByExternalID reads an imported Transaction, deleted or not, by its provider id.
func (l Ledger) TransactionByExternalID(ctx context.Context, externalID string) (TransactionRow, error) {
	t, err := scanTx(l.q.QueryRowContext(ctx, `SELECT `+txCols+` FROM transactions WHERE external_id = ?`, externalID))
	t.ExternalID = externalID
	return t, err
}

// TransactionsInCategory are the non-deleted Transactions in a category.
func (l Ledger) TransactionsInCategory(ctx context.Context, categoryID string) ([]TransactionRow, error) {
	return l.queryTx(ctx, `SELECT `+txCols+` FROM transactions WHERE category_id = ? AND deleted_at IS NULL
		ORDER BY id`, categoryID)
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
	// ChargedHouseholdIDs adds the Shared lines of these Households that are a Personal charge of OwnerUserID.
	ChargedHouseholdIDs []string
	AccountID           string
	HouseholdID         string
	CategoryID          string
	// Uncategorised keeps only lines with no category that are not Transfer legs.
	Uncategorised bool
	// Transfers filters on the Connector's Transfer hint (see TransferHintSQL): "possible" keeps only lines the
	// Connector tags as a move between Accounts, "none" drops them, "" does not look.
	Transfers string
	// MerchantKey keeps only lines with this Merchant key.
	MerchantKey string
	// PersonalOnly keeps only lines outside any Household; Sign ("in" or "out") only inflows or outflows.
	PersonalOnly bool
	// SharedOnly keeps only Shared lines that are nobody's Personal charge; ExcludeTransfers drops Transfer legs and the
	// lines that pay a Settlement.
	SharedOnly, ExcludeTransfers bool
	// Search keeps the lines with every word of it (see searchCondition), or of the absolute amount SearchMinor when
	// set; Tag those with this tag.
	Search      string
	SearchMinor *int64
	Tag         string
	Sign        string
	From, To    string // civil dates, inclusive; "" for open
	// AfterDate/AfterID: the last row of the previous page ("" for the first page).
	AfterDate, AfterID string
	Limit              int // 0: no limit
}

// Transactions lists Transactions matching f.
func (l Ledger) Transactions(ctx context.Context, f TransactionFilter) ([]TransactionRow, error) {
	q, args := f.query(txCols)
	return l.queryTx(ctx, q, args...)
}

// SpendingRow is a Transaction with the kind of its category ("" when uncategorised).
type SpendingRow struct {
	TransactionRow
	CategoryKind string
}

// SettlementTransfer is the TransferID SpendingRows gives a line that pays a Settlement: money moved between two Members,
// neither income nor spending, like a Transfer leg.
const SettlementTransfer = "settlement"

// settlementPayment is the SQL condition "the line (alias prefix p) paid or received a Settlement that counts".
func settlementPayment(p string) string {
	if p == "" {
		p = "transactions."
	}
	return `EXISTS (SELECT 1 FROM settlements st WHERE st.status <> 'cancelled' AND ` + p + `id IN (st.transaction_id, st.paid_transaction_id))`
}

// SpendingRows lists Transactions matching f, each with its category's kind, in one query.
func (l Ledger) SpendingRows(ctx context.Context, f TransactionFilter) ([]SpendingRow, error) {
	q, args := f.query(txCols + `, COALESCE((SELECT c.kind FROM categories c WHERE c.id = transactions.category_id), ''), ` + settlementPayment(``))
	rows, err := l.q.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []SpendingRow
	for rows.Next() {
		var r SpendingRow
		var settlement bool
		if r.TransactionRow, err = scanTx(rows, &r.CategoryKind, &settlement); err != nil {
			return nil, err
		}
		if settlement && r.TransferID == "" {
			r.TransferID = SettlementTransfer
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// query is the SQL selecting cols of the Transactions matching f, and its arguments.
func (f TransactionFilter) query(cols string) (string, []any) {
	where, args := f.where()
	q := `SELECT ` + cols + ` FROM transactions WHERE ` + where
	q += ` ORDER BY date DESC, id DESC`
	if f.Limit > 0 {
		q += ` LIMIT ?`
		args = append(args, f.Limit)
	}
	return q, args
}

// where is the condition (no WHERE keyword) matching f's visibility and filters, with its arguments. Paging
// (AfterDate/AfterID) is part of it; ordering and Limit are not.
func (f TransactionFilter) where() (string, []any) { return f.whereAs("") }

// whereAs is where with every column prefixed by alias ("t." when the table is joined).
func (f TransactionFilter) whereAs(p string) (string, []any) {
	vis := `` + p + `owner_user_id = ?`
	args := []any{f.OwnerUserID}
	if len(f.SharedHouseholdIDs) > 0 {
		vis += ` OR (` + p + `owner_user_id IS NULL AND ` + p + `household_id IN (` + placeholders(len(f.SharedHouseholdIDs)) + `))`
		for _, h := range f.SharedHouseholdIDs {
			args = append(args, h)
		}
	}
	if len(f.ChargedHouseholdIDs) > 0 {
		vis += ` OR (` + p + `owner_user_id IS NULL AND ` + p + `charged_user_id = ? AND ` + p + `household_id IN (` + placeholders(len(f.ChargedHouseholdIDs)) + `))`
		args = append(args, f.OwnerUserID)
		for _, h := range f.ChargedHouseholdIDs {
			args = append(args, h)
		}
	}
	q := `` + p + `deleted_at IS NULL AND (` + vis + `)`
	add := func(cond string, v any) {
		q += ` AND ` + cond
		args = append(args, v)
	}
	if f.AccountID != "" {
		add(``+p+`account_id = ?`, f.AccountID)
	}
	if f.HouseholdID != "" {
		add(``+p+`household_id = ?`, f.HouseholdID)
	}
	if f.PersonalOnly {
		q += ` AND ` + p + `household_id IS NULL`
	}
	if f.Search != "" {
		cond, vs := searchCondition(p, f.Search, f.SearchMinor)
		q += ` AND (` + cond + `)`
		args = append(args, vs...)
	}
	if f.Tag != "" {
		add(p+`tags LIKE ? ESCAPE '\'`, tagLike(f.Tag))
	}
	if f.SharedOnly {
		q += ` AND ` + p + `owner_user_id IS NULL AND ` + p + `charged_user_id IS NULL`
	}
	if f.ExcludeTransfers {
		q += ` AND ` + p + `transfer_id IS NULL AND NOT ` + settlementPayment(p)
	}
	if f.CategoryID != "" {
		// the whole subtree; UNION (not UNION ALL) ends on a cycle
		add(``+p+`category_id IN (WITH RECURSIVE sub(id) AS (SELECT id FROM categories WHERE id = ?
			UNION SELECT c.id FROM categories c JOIN sub ON c.parent_id = sub.id) SELECT id FROM sub)`, f.CategoryID)
	}
	if f.MerchantKey != "" {
		add(``+p+`merchant_key = ?`, f.MerchantKey)
	}
	switch f.Sign {
	case "in":
		q += ` AND ` + p + `amount_minor > 0`
	case "out":
		q += ` AND ` + p + `amount_minor < 0`
	}
	switch f.Transfers {
	case "possible":
		q += ` AND ` + TransferHintSQL(p)
	case "none":
		q += ` AND NOT ` + TransferHintSQL(p)
	}
	if f.Uncategorised {
		q += ` AND ` + p + `category_id IS NULL AND ` + p + `transfer_id IS NULL AND NOT ` + settlementPayment(p)
	}
	if f.From != "" {
		add(``+p+`date >= ?`, f.From)
	}
	if f.To != "" {
		add(``+p+`date <= ?`, f.To)
	}
	if f.AfterID != "" {
		q += ` AND (` + p + `date < ? OR (` + p + `date = ? AND ` + p + `id < ?))`
		args = append(args, f.AfterDate, f.AfterDate, f.AfterID)
	}
	return q, args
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
