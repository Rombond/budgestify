package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
)

// BankConnectionRow is a row of bank_connections. AccessToken is sealed (never the plain token).
type BankConnectionRow struct {
	ID, UserID, Provider, ItemID, AccessToken, InstitutionName string
	Status, ErrorCode, Cursor                                  string
	LastSyncAt, LastAttemptAt                                  int64
	Skipped                                                    int
	SkipReason                                                 string
	FullResync                                                 bool   // a full re-sync is scheduled (ADR 0016)
	ResyncCursor                                               string // where its next step resumes
	ResyncGeneration                                           int64  // bumped by every ScheduleFullResync: a step writes its progress only while it is still the one the step started with
	// Plaid Investments (ADR 0017): InvestmentsStatus unknown|ok|consent_required|not_supported|error.
	InvestmentsStatus, InvestmentsErrorCode string
	HoldingsAttemptAt, HoldingsSyncAt       int64
	InvestmentsEnabled                      bool // the User opted in: holdings are fetched for this connection only then
	HoldingsSkipped                         int
	HoldingsSkipReason                      string
	CreatedAt, UpdatedAt                    int64
	UserDisabled                            bool // its User is disabled (read only)
	Accounts                                []BankAccountRow
}

// BankAccountRow is a provider account of a connection. AccountID "" and !Ignored: not decided yet.
type BankAccountRow struct {
	ExternalID, Name, Mask, Type, Subtype, Currency string
	AccountID                                       string
	Joint                                           bool // AccountID is a joint Account (read only)
	Ignored                                         bool
	ImportHistory                                   bool // its past is still to be imported by the re-sync
}

// KDFSalt reads the passphrase salt, or stores n random bytes when none is stored yet.
func (s *Store) KDFSalt(ctx context.Context, n int, now int64) ([]byte, error) {
	var h string
	err := s.inWrite(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `SELECT kdf_salt FROM server_secrets WHERE id = 1`).Scan(&h)
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		b := make([]byte, n)
		_, _ = rand.Read(b)
		h = hex.EncodeToString(b)
		_, err = tx.ExecContext(ctx, `INSERT INTO server_secrets (id, kdf_salt, created_at) VALUES (1, ?, ?)`, h, now)
		return err
	})
	if err != nil {
		return nil, err
	}
	return hex.DecodeString(h)
}

// InsertBankConnection stores a connection with its accounts. ErrConflict: this provider Item is already
// connected; ErrTooMany: the User already has max connections (counted in the same transaction).
func (s *Store) InsertBankConnection(ctx context.Context, c BankConnectionRow, max int) error {
	return s.LedgerWrite(ctx, func(l Ledger) error {
		var same, mine int
		if err := l.q.QueryRowContext(ctx, `SELECT count(*) FROM bank_connections WHERE provider = ? AND item_id = ?`,
			c.Provider, c.ItemID).Scan(&same); err != nil {
			return err
		}
		if err := l.q.QueryRowContext(ctx, `SELECT count(*) FROM bank_connections WHERE user_id = ?`, c.UserID).Scan(&mine); err != nil {
			return err
		}
		switch {
		case same > 0:
			return ErrConflict
		case mine >= max:
			return ErrTooMany
		}
		if _, err := l.q.ExecContext(ctx, `INSERT INTO bank_connections (id, user_id, provider, item_id, access_token,
			institution_name, status, error_code, cursor, last_sync_at, last_attempt_at, skipped, skip_reason, created_at,
			updated_at) VALUES (`+placeholders(15)+`)`, c.ID, c.UserID, c.Provider, c.ItemID, c.AccessToken, c.InstitutionName,
			c.Status, c.ErrorCode, c.Cursor, c.LastSyncAt, c.LastAttemptAt, c.Skipped, c.SkipReason, c.CreatedAt, c.UpdatedAt); err != nil {
			return err
		}
		return l.PutBankAccounts(ctx, c.ID, c.Accounts)
	})
}

// PutBankAccounts inserts the provider accounts not stored yet and refreshes the others' name and mask (and a
// currency the provider did not give before); mappings are kept.
func (l Ledger) PutBankAccounts(ctx context.Context, connID string, accs []BankAccountRow) error {
	for _, a := range accs {
		if _, err := l.q.ExecContext(ctx, `INSERT INTO bank_connection_accounts (connection_id, external_id, name, mask,
			type, subtype, currency, ignored) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (connection_id, external_id) DO UPDATE SET name = excluded.name, mask = excluded.mask,
			currency = CASE WHEN bank_connection_accounts.currency = '' THEN excluded.currency
				ELSE bank_connection_accounts.currency END`,
			connID, a.ExternalID, a.Name, a.Mask, a.Type, a.Subtype, a.Currency, false); err != nil {
			return err
		}
	}
	return nil
}

// PutBankAccounts is Ledger.PutBankAccounts in its own transaction.
func (s *Store) PutBankAccounts(ctx context.Context, connID string, accs []BankAccountRow) error {
	return s.LedgerWrite(ctx, func(l Ledger) error { return l.PutBankAccounts(ctx, connID, accs) })
}

// MapBankAccounts records where each listed provider account's transactions go.
func (l Ledger) MapBankAccounts(ctx context.Context, connID string, accs []BankAccountRow, now int64) error {
	for _, a := range accs {
		if err := affected(l.q.ExecContext(ctx, `UPDATE bank_connection_accounts SET account_id = ?, ignored = ?,
			import_history = ? WHERE connection_id = ? AND external_id = ?`, nullable(a.AccountID), a.Ignored, a.ImportHistory, connID, a.ExternalID)); err != nil {
			return err
		}
	}
	return affected(l.q.ExecContext(ctx, `UPDATE bank_connections SET updated_at = ? WHERE id = ?`, now, connID))
}

// PostponeBankAccounts marks provider accounts whose lines a sync left behind while moving the cursor past them: the full
// re-sync it schedules (over again if one was under way) brings them.
func (l Ledger) PostponeBankAccounts(ctx context.Context, connID string, externalIDs []string, now int64) error {
	if len(externalIDs) == 0 {
		return nil
	}
	if _, err := l.q.ExecContext(ctx, `UPDATE bank_connection_accounts SET import_history = ? WHERE connection_id = ?
		AND external_id IN (`+placeholders(len(externalIDs))+`)`, append([]any{true, connID}, anys(externalIDs)...)...); err != nil {
		return err
	}
	return l.ScheduleFullResync(ctx, connID, now)
}

// UnmapBankAccounts makes the connection's accounts that go to accountIDs undecided again.
func (l Ledger) UnmapBankAccounts(ctx context.Context, connID string, accountIDs []string) error {
	if len(accountIDs) == 0 {
		return nil
	}
	args := append([]any{connID}, anys(accountIDs)...)
	_, err := l.q.ExecContext(ctx, `UPDATE bank_connection_accounts SET account_id = NULL, ignored = ?
		WHERE connection_id = ? AND account_id IN (`+placeholders(len(accountIDs))+`)`, append([]any{false}, args...)...)
	return err
}

// UnmapBankAccounts is Ledger.UnmapBankAccounts in its own transaction.
func (s *Store) UnmapBankAccounts(ctx context.Context, connID string, accountIDs []string) error {
	return s.LedgerWrite(ctx, func(l Ledger) error { return l.UnmapBankAccounts(ctx, connID, accountIDs) })
}

func anys(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

const connCols = `id, user_id, provider, item_id, access_token, institution_name, status, error_code, cursor,
	last_sync_at, last_attempt_at, skipped, skip_reason, created_at, updated_at, full_resync, resync_cursor, resync_generation,
	investments_status, investments_error_code, holdings_attempt_at, holdings_sync_at, investments_enabled, holdings_skipped, holdings_skip_reason,
	EXISTS (SELECT 1 FROM users u WHERE u.id = bank_connections.user_id AND u.disabled_at IS NOT NULL)`

func (s *Store) bankConnections(ctx context.Context, where string, args ...any) ([]BankConnectionRow, error) {
	rows, err := s.read.QueryContext(ctx, `SELECT `+connCols+` FROM bank_connections `+where+` ORDER BY created_at, id`, args...)
	if err != nil {
		return nil, err
	}
	var out []BankConnectionRow
	for rows.Next() {
		var c BankConnectionRow
		if err := rows.Scan(&c.ID, &c.UserID, &c.Provider, &c.ItemID, &c.AccessToken, &c.InstitutionName, &c.Status,
			&c.ErrorCode, &c.Cursor, &c.LastSyncAt, &c.LastAttemptAt, &c.Skipped, &c.SkipReason, &c.CreatedAt, &c.UpdatedAt, &c.FullResync, &c.ResyncCursor, &c.ResyncGeneration,
			&c.InvestmentsStatus, &c.InvestmentsErrorCode, &c.HoldingsAttemptAt, &c.HoldingsSyncAt,
			&c.InvestmentsEnabled, &c.HoldingsSkipped, &c.HoldingsSkipReason, &c.UserDisabled); err != nil {
			_ = rows.Close()
			return nil, err
		}
		out = append(out, c)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Accounts, err = s.bankAccounts(ctx, out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) bankAccounts(ctx context.Context, connID string) ([]BankAccountRow, error) {
	rows, err := s.read.QueryContext(ctx, `SELECT external_id, name, mask, type, subtype, currency,
		COALESCE(account_id, ''), ignored, import_history,
		EXISTS (SELECT 1 FROM accounts a WHERE a.id = account_id AND a.household_id IS NOT NULL)
		FROM bank_connection_accounts WHERE connection_id = ? ORDER BY name, external_id`, connID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []BankAccountRow
	for rows.Next() {
		var a BankAccountRow
		if err := rows.Scan(&a.ExternalID, &a.Name, &a.Mask, &a.Type, &a.Subtype, &a.Currency, &a.AccountID, &a.Ignored, &a.ImportHistory, &a.Joint); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// BankConnection reads one connection with its accounts.
func (s *Store) BankConnection(ctx context.Context, id string) (BankConnectionRow, error) {
	cs, err := s.bankConnections(ctx, `WHERE id = ?`, id)
	if err != nil {
		return BankConnectionRow{}, err
	}
	if len(cs) == 0 {
		return BankConnectionRow{}, ErrNotFound
	}
	return cs[0], nil
}

// BankConnectionsOf lists a User's connections, oldest first.
func (s *Store) BankConnectionsOf(ctx context.Context, userID string) ([]BankConnectionRow, error) {
	return s.bankConnections(ctx, `WHERE user_id = ?`, userID)
}

// AllBankConnections lists every connection (the periodic sync).
func (s *Store) AllBankConnections(ctx context.Context) ([]BankConnectionRow, error) {
	return s.bankConnections(ctx, ``)
}

// SetBankConnectionStatus records a failed attempt: status and error code.
func (s *Store) SetBankConnectionStatus(ctx context.Context, id, status, errorCode string, now int64) error {
	return s.LedgerWrite(ctx, func(l Ledger) error {
		return affected(l.q.ExecContext(ctx, `UPDATE bank_connections SET status = ?, error_code = ?, last_attempt_at = ?,
			updated_at = ? WHERE id = ?`, status, errorCode, now, now, id))
	})
}

// TouchBankConnection records an attempt that changed nothing (a transient failure).
func (s *Store) TouchBankConnection(ctx context.Context, id string, now int64) error {
	return s.LedgerWrite(ctx, func(l Ledger) error {
		return affected(l.q.ExecContext(ctx, `UPDATE bank_connections SET last_attempt_at = ? WHERE id = ?`, now, id))
	})
}

// SetBankConnectionToken stores a re-sealed access token (key rotation).
func (s *Store) SetBankConnectionToken(ctx context.Context, id, sealed string) error {
	return s.LedgerWrite(ctx, func(l Ledger) error {
		return affected(l.q.ExecContext(ctx, `UPDATE bank_connections SET access_token = ? WHERE id = ?`, sealed, id))
	})
}

// SetBankConnectionSynced records a successful sync inside the import's transaction: its new cursor, status ok,
// what was skipped.
func (l Ledger) SetBankConnectionSynced(ctx context.Context, id, cursor, institution string, skipped int, reason string, now int64) error {
	return affected(l.q.ExecContext(ctx, `UPDATE bank_connections SET cursor = ?, institution_name = ?, status = 'ok',
		error_code = '', last_sync_at = ?, last_attempt_at = ?, skipped = ?, skip_reason = ?, updated_at = ? WHERE id = ?`,
		cursor, institution, now, now, skipped, reason, now, id))
}

// ScheduleFullResync asks for a full re-sync from the first cursor (restarting one already under way).
func (s *Store) ScheduleFullResync(ctx context.Context, id string, now int64) error {
	return s.LedgerWrite(ctx, func(l Ledger) error { return l.ScheduleFullResync(ctx, id, now) })
}

// ScheduleFullResync is Store.ScheduleFullResync inside a transaction. Every schedule bumps the connection's
// re-sync generation, so a step started before it knows its progress is stale.
func (l Ledger) ScheduleFullResync(ctx context.Context, id string, now int64) error {
	return affected(l.q.ExecContext(ctx, `UPDATE bank_connections SET full_resync = ?, resync_cursor = '', resync_generation = resync_generation + 1, updated_at = ?
		WHERE id = ?`, true, now, id))
}

// SetResyncProgress records, inside the step's import transaction, where the next step of a full re-sync
// resumes; done ends it. The connection's own cursor is untouched. gen is the re-sync generation the step
// started with: when a mapping scheduled a new replay meanwhile, the step read the mapping before the new
// Account and its pages end past the Account's lines — nothing is written, and the next tick restarts from
// the first cursor.
func (l Ledger) SetResyncProgress(ctx context.Context, id, cursor string, done bool, gen int64, now int64) error {
	var cur int64
	if err := l.q.QueryRowContext(ctx, `SELECT resync_generation FROM bank_connections WHERE id = ?`, id).Scan(&cur); err != nil {
		return err
	}
	if cur != gen {
		return nil // superseded mid-step: the next tick restarts from the first cursor
	}
	if done {
		if _, err := l.q.ExecContext(ctx, `UPDATE bank_connection_accounts SET import_history = ? WHERE connection_id = ?`, false, id); err != nil {
			return err
		}
	}
	return affected(l.q.ExecContext(ctx, `UPDATE bank_connections SET full_resync = ?, resync_cursor = ?, updated_at = ?
		WHERE id = ?`, !done, cursor, now, id))
}

// ResetResyncCursor restarts a full re-sync from the first cursor (the provider's data changed under it).
func (s *Store) ResetResyncCursor(ctx context.Context, id string) error {
	return s.LedgerWrite(ctx, func(l Ledger) error {
		return affected(l.q.ExecContext(ctx, `UPDATE bank_connections SET resync_cursor = '' WHERE id = ?`, id))
	})
}

// SetInvestmentsState records the outcome of a holdings attempt: its status and code, the attempt time and, on
// success, the sync time. It never touches the transaction sync's status.
func (s *Store) SetInvestmentsState(ctx context.Context, id, status, code string, now int64, synced bool) error {
	return s.LedgerWrite(ctx, func(l Ledger) error { return l.SetInvestmentsState(ctx, id, status, code, now, synced) })
}

// EnableInvestments records the User's opt-in and resets the state to unknown (the consent was just given).
func (s *Store) EnableInvestments(ctx context.Context, id string, now int64) error {
	return s.LedgerWrite(ctx, func(l Ledger) error {
		return affected(l.q.ExecContext(ctx, `UPDATE bank_connections SET investments_enabled = ?, investments_status = 'unknown',
			investments_error_code = '', holdings_attempt_at = 0, updated_at = ? WHERE id = ?`, true, now, id))
	})
}

// SetHoldingsSkipped records what the last snapshot left out.
func (l Ledger) SetHoldingsSkipped(ctx context.Context, id string, n int, reason string) error {
	return affected(l.q.ExecContext(ctx, `UPDATE bank_connections SET holdings_skipped = ?, holdings_skip_reason = ? WHERE id = ?`, n, reason, id))
}

// ConnectionMapsAccount reports whether the live connection still maps a bank account to accountID.
func (l Ledger) ConnectionMapsAccount(ctx context.Context, connID, accountID string) (bool, error) {
	var n int
	err := l.q.QueryRowContext(ctx, `SELECT count(*) FROM bank_connection_accounts a JOIN bank_connections c ON c.id = a.connection_id
		WHERE a.connection_id = ? AND a.account_id = ? AND a.ignored = ?`, connID, accountID, false).Scan(&n)
	return n > 0, err
}

// SetInvestmentsState is Store.SetInvestmentsState inside a transaction (the snapshot's own).
func (l Ledger) SetInvestmentsState(ctx context.Context, id, status, code string, now int64, synced bool) error {
	q := `UPDATE bank_connections SET investments_status = ?, investments_error_code = ?, holdings_attempt_at = ?`
	args := []any{status, code, now}
	if synced {
		q += `, holdings_sync_at = ?`
		args = append(args, now)
	}
	return affected(l.q.ExecContext(ctx, q+` WHERE id = ?`, append(args, id)...))
}

// DeleteBankConnection deletes a connection and its account mappings (within runs first, in the transaction) (imported Transactions stay; their
// connection_id no longer names a live connection).
func (s *Store) DeleteBankConnection(ctx context.Context, id string, within func(Ledger) error) error {
	return s.LedgerWrite(ctx, func(l Ledger) error {
		if within != nil { // in the same transaction: what the connection fed is released as it goes
			if err := within(l); err != nil {
				return err
			}
		}
		if _, err := l.q.ExecContext(ctx, `DELETE FROM bank_connection_accounts WHERE connection_id = ?`, id); err != nil {
			return err
		}
		if _, err := l.q.ExecContext(ctx, `DELETE FROM investment_feeds WHERE connection_id = ?`, id); err != nil {
			return err
		}
		return affected(l.q.ExecContext(ctx, `DELETE FROM bank_connections WHERE id = ?`, id))
	})
}

// AdoptionCandidates are the Transactions on an Account, deleted or not, with this amount and a date in
// [from, to], and with no live link to a connection (typed by a User, or imported by a
// connection since deleted), ordered by date then id. Also the lines whose provider id is in replaced: the same sync
// removes them, so a line like one of them is its replacement.
func (l Ledger) AdoptionCandidates(ctx context.Context, accountID string, amountMinor int64, from, to string, replaced []string) ([]TransactionRow, error) {
	args, or := []any{accountID, amountMinor, from, to}, ``
	if len(replaced) > 0 {
		or = ` OR (deleted_at IS NULL AND external_id IN (` + placeholders(len(replaced)) + `))`
		for _, id := range replaced {
			args = append(args, id)
		}
	}
	return l.queryTx(ctx, `SELECT `+txCols+` FROM transactions WHERE account_id = ? AND amount_minor = ?
		AND date >= ? AND date <= ?
		AND (connection_id IS NULL OR connection_id NOT IN (SELECT id FROM bank_connections)`+or+`)
		ORDER BY date, id`, args...)
}

// ConnectorDescription is the description the Connector last gave a line, "" when unknown.
func (l Ledger) ConnectorDescription(ctx context.Context, id string) (string, error) {
	var d string
	err := l.q.QueryRowContext(ctx, `SELECT COALESCE(connector_description, '') FROM transactions WHERE id = ?`, id).Scan(&d)
	return d, one(err)
}

// SetConnectorDescription records it.
func (l Ledger) SetConnectorDescription(ctx context.Context, id, description string) error {
	return affected(l.q.ExecContext(ctx, `UPDATE transactions SET connector_description = ? WHERE id = ?`, nullable(description), id))
}

// LinkTransaction gives a Transaction its provider id and connection (adoption by a re-linked bank).
func (l Ledger) LinkTransaction(ctx context.Context, id, externalID, connectionID string) error {
	return affected(l.q.ExecContext(ctx, `UPDATE transactions SET external_id = ?, connection_id = ? WHERE id = ?`,
		externalID, connectionID, id))
}

// AccountLinkedElsewhere reports whether accountID is the target of another connection than connID.
func (l Ledger) AccountLinkedElsewhere(ctx context.Context, accountID, connID string) (bool, error) {
	var n int
	err := l.q.QueryRowContext(ctx, `SELECT count(*) FROM bank_connection_accounts WHERE account_id = ? AND connection_id <> ?`,
		accountID, connID).Scan(&n)
	return n > 0, err
}

// HasBankConnections reports whether any bank connection exists (its token needs the key that sealed it).
func (s *Store) HasBankConnections(ctx context.Context) (bool, error) {
	var n int
	err := s.read.QueryRowContext(ctx, `SELECT count(*) FROM bank_connections`).Scan(&n)
	return n > 0, err
}

// BankUpdates is when the bank feeding each Account last synced (unix seconds), for those a connection feeds.
func (l Ledger) BankUpdates(ctx context.Context, accountIDs []string) (map[string]int64, error) {
	out := map[string]int64{}
	if len(accountIDs) == 0 {
		return out, nil
	}
	rows, err := l.q.QueryContext(ctx, `SELECT a.account_id, c.last_sync_at FROM bank_connection_accounts a
		JOIN bank_connections c ON c.id = a.connection_id WHERE c.last_sync_at > 0 AND a.account_id IN (`+placeholders(len(accountIDs))+`)`, anys(accountIDs)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		var at int64
		if err := rows.Scan(&id, &at); err != nil {
			return nil, err
		}
		out[id] = max(out[id], at)
	}
	return out, rows.Err()
}
