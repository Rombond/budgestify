package store

import (
	"context"
	"testing"
)

// Migration 022 marks as legacy every Account already linked to a bank, or that ever received a line from a
// connection (an unlinked one), so none is anchored silently (ADR 0018). Others get no row.
func TestMigration022MarksLinkedAndImportedAccountsLegacy(t *testing.T) {
	ctx := context.Background()
	s := openEmpty(t)
	if err := s.migrate(ctx, upTo(t, 21), Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.write.ExecContext(ctx, `
INSERT INTO users (id, login, login_key, display_name, locale, is_admin, created_at, updated_at)
	VALUES ('u', 'u', 'u', 'u', 'en', 0, 1, 1);
INSERT INTO accounts (id, owner_user_id, name, type, currency, opening_balance_minor, hidden, archived, created_at, updated_at) VALUES
	('mapped', 'u', 'm', 'checking', 'CAD', 0, 0, 0, 1, 1),
	('unlinked', 'u', 'x', 'checking', 'CAD', 0, 0, 0, 1, 1),
	('plain', 'u', 'p', 'checking', 'CAD', 0, 0, 0, 1, 1),
	('typed', 'u', 't', 'checking', 'CAD', 0, 0, 0, 1, 1);
INSERT INTO bank_connections (id, user_id, provider, item_id, access_token, institution_name, status, error_code, cursor,
	last_sync_at, last_attempt_at, skipped, skip_reason, created_at, updated_at)
	VALUES ('c', 'u', 'plaid', 'i', 'tok', 'Bank', 'ok', '', '', 0, 0, 0, '', 1, 1);
INSERT INTO bank_connection_accounts (connection_id, external_id, name, mask, type, subtype, currency, account_id, ignored) VALUES
	('c', 'e1', 'n', '', 'depository', '', 'CAD', 'mapped', 0),
	('c', 'e2', 'n', '', 'depository', '', 'CAD', NULL, 1);
INSERT INTO transactions (id, account_id, amount_minor, currency, date, description, owner_user_id, note, tags, created_at, updated_at, connection_id) VALUES
	('t1', 'unlinked', -100, 'CAD', '2026-01-01', 'd', 'u', '', '[]', 1, 1, 'gone'),
	('t2', 'typed', -100, 'CAD', '2026-01-01', 'd', 'u', '', '[]', 1, 1, NULL);`); err != nil {
		t.Fatal(err)
	}
	if err := s.migrate(ctx, migrationsFS, Options{}); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"mapped": "legacy", "unlinked": "legacy"}
	rows, err := s.read.QueryContext(ctx, `SELECT account_id, anchor_state FROM account_bank_balances`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	got := map[string]string{}
	for rows.Next() {
		var id, st string
		if err := rows.Scan(&id, &st); err != nil {
			t.Fatal(err)
		}
		got[id] = st
	}
	if len(got) != len(want) || got["mapped"] != "legacy" || got["unlinked"] != "legacy" {
		t.Fatalf("rows = %v, want %v", got, want)
	}
}
