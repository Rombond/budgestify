package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ErrNewerDatabase: the database was migrated by a newer Budgestify. Running on a schema this build does not know would
// write rows the newer version misreads, so it refuses to start.
var ErrNewerDatabase = errors.New("this database was upgraded by a newer Budgestify")

type migration struct {
	version int
	name    string
}

// loadMigrations lists migrations/NNN_name.sql in fsys. Versions must be unique and run 1, 2, 3… with no gap.
func loadMigrations(fsys fs.FS) ([]migration, error) {
	entries, err := fs.ReadDir(fsys, "migrations")
	if err != nil {
		return nil, err
	}
	var out []migration
	for _, e := range entries {
		num, _, ok := strings.Cut(e.Name(), "_")
		v, err := strconv.Atoi(num)
		if !ok || err != nil || v < 1 || !strings.HasSuffix(e.Name(), ".sql") {
			return nil, fmt.Errorf("bad migration file name %q (want NNN_name.sql)", e.Name())
		}
		out = append(out, migration{version: v, name: e.Name()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].version < out[j].version })
	for i, m := range out {
		if i > 0 && m.version == out[i-1].version {
			return nil, fmt.Errorf("duplicate migration version %d: %s and %s", m.version, out[i-1].name, m.name)
		}
		if m.version != i+1 {
			return nil, fmt.Errorf("migration versions have a gap: %s, want version %d", m.name, i+1)
		}
	}
	return out, nil
}

// migrate applies, in order, every migration not yet recorded in schema_version, each file in one transaction.
// Migration 001 creates schema_version itself. A missing version below the highest applied one means the
// database and the binary disagree: that is an error, never silently patched.
//
// TODO(postgres): take pg_advisory_lock around the run so two instances never migrate at once.
func (s *Store) migrate(ctx context.Context, fsys fs.FS, o Options) error {
	all, err := loadMigrations(fsys)
	if err != nil {
		return err
	}
	applied, err := s.applied(ctx)
	if err != nil {
		return err
	}
	top := 0
	for v := range applied {
		top = max(top, v)
	}
	if known := all[len(all)-1].version; top > known {
		return fmt.Errorf("%w: it is at schema version %d, this build knows up to %d. Run the newer version again, or restore a copy made before the upgrade",
			ErrNewerDatabase, top, known)
	}
	if err := s.backupBeforeMigration(ctx, o, top, all[len(all)-1].version); err != nil {
		return err
	}
	for _, m := range all {
		if applied[m.version] {
			continue
		}
		if m.version < top {
			return fmt.Errorf("%s is not applied but version %d is: refusing to run migrations out of order", m.name, top)
		}
		body, err := fs.ReadFile(fsys, "migrations/"+m.name)
		if err != nil {
			return err
		}
		tx, err := s.write.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		// the whole file in one Exec: the driver runs every statement (triggers and ';' in strings included)
		if _, err := tx.ExecContext(ctx, string(body)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("%s: %w", m.name, err)
		}
		if _, err := tx.ExecContext(ctx, s.dialect.insertApplied, m.version, m.name, time.Now().Unix()); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("%s: record: %w", m.name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("%s: commit: %w", m.name, err)
		}
	}
	return nil
}
