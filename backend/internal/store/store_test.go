package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestOpenMigratesOnce(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "b.db")
	all, err := loadMigrations(migrationsFS)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 { // re-open: migrations must not re-run
		s, err := Open(ctx, "sqlite:"+path)
		if err != nil {
			t.Fatal(err)
		}
		v, err := s.Version(ctx)
		if err != nil || v != len(all) {
			t.Fatalf("version = %d, %v; want %d", v, err, len(all))
		}
		_ = s.Close()
	}
}

func migrationFS(files map[string]string) fstest.MapFS {
	fsys := fstest.MapFS{}
	for name, body := range files {
		fsys["migrations/"+name] = &fstest.MapFile{Data: []byte(body)}
	}
	return fsys
}

const createSchemaVersion = `CREATE TABLE schema_version (version INTEGER NOT NULL PRIMARY KEY, name VARCHAR(191) NOT NULL, applied_at BIGINT NOT NULL);`

func openEmpty(t *testing.T) *Store {
	t.Helper()
	s, err := openSQLite(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// A file runs as a whole: a trigger body and a ';' inside a string literal must not be split.
func TestMigrationFileRunsWhole(t *testing.T) {
	ctx := context.Background()
	s := openEmpty(t)
	fsys := migrationFS(map[string]string{
		"001_schema_version.sql": createSchemaVersion,
		"002_trigger.sql": `
CREATE TABLE note (id VARCHAR(191) NOT NULL PRIMARY KEY, body TEXT NOT NULL);
CREATE TABLE note_log (body TEXT NOT NULL);
CREATE TRIGGER note_logged AFTER INSERT ON note BEGIN
	INSERT INTO note_log (body) VALUES (NEW.body);
END;
INSERT INTO note (id, body) VALUES ('a', 'semi; colon');
`,
	})
	if err := s.migrate(ctx, fsys, Options{}); err != nil {
		t.Fatal(err)
	}
	var body string
	if err := s.read.QueryRowContext(ctx, `SELECT body FROM note_log`).Scan(&body); err != nil {
		t.Fatal(err)
	}
	if body != "semi; colon" {
		t.Fatalf("logged body = %q", body)
	}
}

func TestLoadMigrationsRejectsDuplicatesAndGaps(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"duplicate": {"001_a.sql": "", "001_b.sql": ""},
		"gap":       {"001_a.sql": "", "003_c.sql": ""},
	} {
		if _, err := loadMigrations(migrationFS(files)); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

// A migration missing below the highest applied version is an error, not silently applied.
func TestMigrateRefusesHoleBelowMax(t *testing.T) {
	ctx := context.Background()
	s := openEmpty(t)
	if _, err := s.write.ExecContext(ctx, createSchemaVersion+
		`INSERT INTO schema_version VALUES (1, '001_schema_version.sql', 0), (3, '003_c.sql', 0);`); err != nil {
		t.Fatal(err)
	}
	fsys := migrationFS(map[string]string{
		"001_schema_version.sql": createSchemaVersion,
		"002_b.sql":              "CREATE TABLE b (id INTEGER);",
		"003_c.sql":              "CREATE TABLE c (id INTEGER);",
	})
	err := s.migrate(ctx, fsys, Options{})
	if err == nil || !strings.Contains(err.Error(), "002_b.sql") {
		t.Fatalf("err = %v, want a refusal naming 002_b.sql", err)
	}
}

// Reads are not blocked by an open write transaction.
func TestReadDuringWriteTransaction(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, "sqlite:"+filepath.Join(t.TempDir(), "r.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	tx, err := s.write.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := s.Version(ctx); err != nil {
		t.Fatal(err)
	}
}
