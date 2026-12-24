package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// The database and its WAL files are for their owner only, new or left readable by an earlier version.
func TestTheDatabaseIsPrivate(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "t.db")
	files := []string{path, path + "-wal", path + "-shm"}
	check := func(when string) {
		t.Helper()
		for _, f := range files {
			info, err := os.Stat(f)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != 0o600 {
				t.Errorf("%s: %s has the mode %o, want 600", when, filepath.Base(f), info.Mode().Perm())
			}
		}
	}
	first, err := Open(ctx, "sqlite:"+path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = first.Close() }) // open meanwhile, so the WAL files exist when the next one starts
	check("new")
	for _, f := range files {
		if err := os.Chmod(f, 0o644); err != nil { //nolint:gosec // what earlier versions left
			t.Fatal(err)
		}
	}
	second, err := Open(ctx, "sqlite:"+path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = second.Close() })
	check("corrected")
}
