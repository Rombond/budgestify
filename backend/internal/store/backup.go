package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Names of the copies in a backup directory. Only files with these names are ever pruned.
const (
	dailyPrefix     = "budgestify-daily-"
	migrationPrefix = "budgestify-before-v"
)

// Backup writes a consistent copy of the database to path, which must not exist, while the server keeps running: a
// file-level copy of a live WAL database may be torn. The copy is checked, then put in place with a rename, so path is
// either complete or absent. Only its owner may read it.
func (s *Store) Backup(ctx context.Context, path string) error {
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("%s already exists", path)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	// a private directory next to the target: same file system for the rename, and nobody else reads the copy meanwhile
	tmp, err := os.MkdirTemp(dir, ".budgestify-backup-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	file := filepath.Join(tmp, "copy.db")
	if _, err := s.read.ExecContext(ctx, `VACUUM INTO ?`, file); err != nil {
		return fmt.Errorf("copy the database: %w", err)
	}
	if err := os.Chmod(file, 0o600); err != nil {
		return err
	}
	if err := checkCopy(ctx, file); err != nil {
		return err
	}
	return os.Rename(file, path)
}

func checkCopy(ctx context.Context, file string) error {
	db, err := sql.Open("sqlite", "file:"+file+"?mode=ro")
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	var res string
	if err := db.QueryRowContext(ctx, `PRAGMA integrity_check(1)`).Scan(&res); err != nil || res != "ok" {
		return fmt.Errorf("the copy is damaged: %s", errors.Join(errors.New(res), err))
	}
	return nil
}

// BackupFile is Backup of a database that this process has not opened (the command line). It migrates nothing.
func BackupFile(ctx context.Context, dbURL, path string) error {
	src, ok := strings.CutPrefix(dbURL, "sqlite:")
	if !ok || src == ":memory:" {
		return errors.New("only a sqlite:<path> database can be copied")
	}
	if _, err := os.Stat(src); err != nil {
		return err // never create an empty database to back it up
	}
	s, err := openSQLite(src)
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	return s.Backup(ctx, path)
}

// BackupDaily makes the day's copy in dir when it is missing, then keeps only the keep most recent daily ones. It
// returns the path of a new copy, "" when the day already had one.
func (s *Store) BackupDaily(ctx context.Context, dir string, day time.Time, keep int) (string, error) {
	path := filepath.Join(dir, dailyPrefix+day.Format(time.DateOnly)+".db")
	if _, err := os.Stat(path); err == nil {
		return "", nil
	}
	if err := s.Backup(ctx, path); err != nil {
		return "", err
	}
	return path, prune(dir, dailyPrefix, keep)
}

// backupBeforeMigration copies a database that has data and pending migrations, when a backup directory is set.
func (s *Store) backupBeforeMigration(ctx context.Context, o Options, top, next int) error {
	if o.BackupDir == "" || top == 0 || next <= top {
		return nil
	}
	name := fmt.Sprintf("%s%03d-%s.db", migrationPrefix, next, time.Now().UTC().Format("20060102T150405Z"))
	if err := s.Backup(ctx, filepath.Join(o.BackupDir, name)); err != nil {
		return fmt.Errorf("backup before migrating: %w", err)
	}
	return prune(o.BackupDir, migrationPrefix, o.BackupKeep)
}

// prune removes the oldest copies with this prefix (names sort by age), keeping at least one.
func prune(dir, prefix string, keep int) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var names []string
	for _, e := range entries {
		if e.Type().IsRegular() && strings.HasPrefix(e.Name(), prefix) && strings.HasSuffix(e.Name(), ".db") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for len(names) > max(keep, 1) {
		if err := os.Remove(filepath.Join(dir, names[0])); err != nil {
			return err
		}
		names = names[1:]
	}
	return nil
}
