// Package store owns the database: opening it and applying the embedded migrations. Only this package touches SQL.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	_ "modernc.org/sqlite" // pure-Go SQLite driver, no CGO
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// dialect holds the few statements that differ between engines. Migrations themselves are portable SQL.
type dialect struct {
	tableExists   string // one bind parameter: the table name
	insertApplied string // version, name, applied_at
}

var sqliteDialect = dialect{
	tableExists:   `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`,
	insertApplied: `INSERT INTO schema_version (version, name, applied_at) VALUES (?, ?, ?)`,
}

// Store wraps the database. SQLite allows one writer: writes go through a single-connection pool whose
// transactions start with BEGIN IMMEDIATE, reads through a separate pool so they never wait behind a write
// transaction (WAL mode).
type Store struct {
	write   *sql.DB
	read    *sql.DB
	dialect dialect
}

// Options of OpenWith. With a BackupDir, the database is copied there before pending migrations, the BackupKeep latest
// copies being kept.
type Options struct {
	BackupDir  string
	BackupKeep int
}

// Open is OpenWith without options.
func Open(ctx context.Context, dbURL string) (*Store, error) { return OpenWith(ctx, dbURL, Options{}) }

// OpenWith connects to the database described by dbURL ("sqlite:<path>") and applies pending migrations.
func OpenWith(ctx context.Context, dbURL string, o Options) (*Store, error) {
	path, ok := strings.CutPrefix(dbURL, "sqlite:")
	if !ok {
		return nil, fmt.Errorf("unsupported database URL (only sqlite:<path> for now)")
	}
	s, err := openSQLite(path)
	if err != nil {
		return nil, fmt.Errorf("open database %s: %w", path, err)
	}
	if err := s.migrate(ctx, migrationsFS, o); err != nil {
		_ = s.Close()
		return nil, fmt.Errorf("migrate %s: %w", path, err)
	}
	if err := s.fillSearchText(ctx); err != nil {
		_ = s.Close()
		return nil, fmt.Errorf("index %s for search: %w", path, err)
	}
	return s, nil
}

func openSQLite(path string) (*Store, error) {
	const pragmas = "_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"
	if path == ":memory:" {
		// every connection would get its own empty database: one connection does everything
		db, err := sql.Open("sqlite", "file::memory:?"+pragmas)
		if err != nil {
			return nil, err
		}
		db.SetMaxOpenConns(1)
		return &Store{write: db, read: db, dialect: sqliteDialect}, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	makePrivate(path)
	dsn := "file:" + path + "?" + pragmas + "&_pragma=journal_mode(WAL)"
	write, err := sql.Open("sqlite", dsn+"&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	write.SetMaxOpenConns(1)
	// fail now, with the path in the message, rather than at the first query
	if err := write.Ping(); err != nil {
		_ = write.Close()
		return nil, err
	}
	read, err := sql.Open("sqlite", dsn)
	if err != nil {
		_ = write.Close()
		return nil, err
	}
	read.SetMaxOpenConns(max(4, runtime.NumCPU()))
	return &Store{write: write, read: read, dialect: sqliteDialect}, nil
}

// makePrivate gives the database and the files SQLite keeps next to it to their owner only: created that way, since SQLite
// copies the database's mode to the others, and corrected when an earlier version left them readable. Best effort, before
// the database opens: a file system or an owner that refuses must not stop the server.
func makePrivate(path string) {
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600); err == nil {
		_ = f.Close() // empty: SQLite makes it a database; an error is left to SQLite, which reports it
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		file := path + suffix
		info, err := os.Stat(file)
		if err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o077 != 0 {
			err = os.Chmod(file, info.Mode().Perm()&0o700)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("the database may be readable by other accounts of this machine", "file", filepath.Base(file), "err", err)
		}
	}
}

// Close closes the database.
func (s *Store) Close() error {
	err := s.write.Close()
	if s.read != s.write {
		if rerr := s.read.Close(); err == nil {
			err = rerr
		}
	}
	return err
}

// Version is the highest applied migration, 0 for an empty database.
func (s *Store) Version(ctx context.Context) (int, error) {
	applied, err := s.applied(ctx)
	if err != nil {
		return 0, err
	}
	v := 0
	for a := range applied {
		v = max(v, a)
	}
	return v, nil
}

// applied is the set of recorded migration versions (empty before migration 001 created schema_version).
func (s *Store) applied(ctx context.Context) (map[int]bool, error) {
	var n int
	if err := s.read.QueryRowContext(ctx, s.dialect.tableExists, "schema_version").Scan(&n); err != nil {
		return nil, err
	}
	out := map[int]bool{}
	if n == 0 {
		return out, nil
	}
	rows, err := s.read.QueryContext(ctx, `SELECT version FROM schema_version`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out[v] = true
	}
	return out, rows.Err()
}
