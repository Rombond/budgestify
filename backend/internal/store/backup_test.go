package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"
)

func TestBackupIsAWholeDatabaseThatOpens(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	src := "sqlite:" + filepath.Join(dir, "live.db")
	s, err := Open(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	// committed, most likely still in the -wal file: a copy of live.db alone would miss it
	if _, err := s.write.ExecContext(ctx, `INSERT INTO users (id, login, login_key, display_name, locale, is_admin, created_at, updated_at)
		VALUES ('u', 'ann', 'ann', 'Ann', 'en', TRUE, 1, 1)`); err != nil {
		t.Fatal(err)
	}
	copyPath := filepath.Join(dir, "out", "copy.db")
	if err := BackupFile(ctx, src, copyPath); err != nil { // from another connection, as the command does
		t.Fatal(err)
	}
	if err := s.Backup(ctx, copyPath); err == nil {
		t.Error("an existing file was overwritten")
	}
	if info, err := os.Stat(copyPath); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, %v", info.Mode(), err)
	}
	restored, err := Open(ctx, "sqlite:"+copyPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = restored.Close() }()
	var n int
	if err := restored.read.QueryRowContext(ctx, `SELECT count(*) FROM users`).Scan(&n); err != nil || n != 1 {
		t.Errorf("users in the copy = %d, %v", n, err)
	}
	if err := BackupFile(ctx, "sqlite:"+filepath.Join(dir, "none.db"), filepath.Join(dir, "x.db")); err == nil {
		t.Error("a missing database was backed up")
	}
}

func TestDailyBackupsAreMadeOnceAndPruned(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	s, err := Open(ctx, "sqlite:"+filepath.Join(dir, "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	out := filepath.Join(dir, "backups")
	if err := os.MkdirAll(out, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "mine.db"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 11, 28, 4, 0, 0, 0, time.UTC)
	for i := range 4 {
		if path, err := s.BackupDaily(ctx, out, day.AddDate(0, 0, i), 2); err != nil || path == "" {
			t.Fatalf("day %d: %q %v", i, path, err)
		}
	}
	if path, err := s.BackupDaily(ctx, out, day.AddDate(0, 0, 3), 2); err != nil || path != "" {
		t.Errorf("a second copy the same day: %q %v", path, err)
	}
	var names []string
	entries, _ := os.ReadDir(out)
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if len(names) != 3 || names[0] != "budgestify-daily-2026-11-30.db" || names[1] != "budgestify-daily-2026-12-01.db" || names[2] != "mine.db" {
		t.Errorf("kept %v", names)
	}
}

func TestACopyIsMadeBeforeMigratingOnlyWhenAsked(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	one := fstest.MapFS{"migrations/001_a.sql": {Data: []byte(`CREATE TABLE schema_version (version INTEGER, name TEXT, applied_at INTEGER)`)}}
	two := fstest.MapFS{"migrations/001_a.sql": one["migrations/001_a.sql"], "migrations/002_b.sql": {Data: []byte(`CREATE TABLE b (x INTEGER)`)}}
	s, err := openSQLite(filepath.Join(dir, "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	o := Options{BackupDir: filepath.Join(dir, "backups"), BackupKeep: 3}
	count := func() int { e, _ := os.ReadDir(o.BackupDir); return len(e) }
	if err := s.migrate(ctx, one, o); err != nil || count() != 0 {
		t.Fatalf("a new database: %v, %d copies", err, count())
	}
	if err := s.migrate(ctx, two, o); err != nil || count() != 1 {
		t.Fatalf("an upgrade: %v, %d copies", err, count())
	}
	if err := s.migrate(ctx, one, o); !errors.Is(err, ErrNewerDatabase) {
		t.Errorf("an older build on a newer database: %v", err)
	}
	if err := s.migrate(ctx, two, o); err != nil || count() != 1 {
		t.Fatalf("nothing pending: %v, %d copies", err, count())
	}
}
