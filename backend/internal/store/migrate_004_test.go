package store

import (
	"context"
	"io/fs"
	"testing"
	"testing/fstest"
)

// upTo is the embedded migrations up to version v.
func upTo(t *testing.T, v int) fstest.MapFS {
	t.Helper()
	all, err := loadMigrations(migrationsFS)
	if err != nil {
		t.Fatal(err)
	}
	out := fstest.MapFS{}
	for _, m := range all[:v] {
		b, err := fs.ReadFile(migrationsFS, "migrations/"+m.name)
		if err != nil {
			t.Fatal(err)
		}
		out["migrations/"+m.name] = &fstest.MapFile{Data: b}
	}
	return out
}

// Migration 004 makes the seeded Income root and its whole subtree income, and nothing else.
func TestMigration004BackFillsTheIncomeSubtree(t *testing.T) {
	ctx := context.Background()
	s := openEmpty(t)
	if err := s.migrate(ctx, upTo(t, 3)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.write.ExecContext(ctx, `
INSERT INTO users (id, login, login_key, display_name, locale, is_admin, created_at, updated_at)
	VALUES ('u', 'u', 'u', 'u', 'en', 0, 1, 1);
INSERT INTO categories (id, owner_user_id, parent_id, seed_key, name, created_at, updated_at) VALUES
	('income', 'u', NULL, 'income', 'Income', 1, 1),
	('bonus', 'u', 'income', NULL, 'Bonus', 1, 1),
	('tips', 'u', 'bonus', NULL, 'Tips', 1, 1),
	('other', 'u', NULL, 'other', 'Other', 1, 1),
	('salary', 'u', 'other', 'salary', 'Salary', 1, 1);`); err != nil {
		t.Fatal(err)
	}
	if err := s.migrate(ctx, migrationsFS); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"income": "income", "bonus": "income", "tips": "income", "other": "expense", "salary": "expense"}
	for id, k := range want {
		var got string
		if err := s.read.QueryRowContext(ctx, `SELECT kind FROM categories WHERE id = ?`, id).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != k {
			t.Errorf("%s kind = %q, want %q", id, got, k)
		}
	}
}
