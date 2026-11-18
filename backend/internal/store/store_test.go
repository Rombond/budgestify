package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestOpenMigratesOnce(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "b.db")
	for range 2 { // re-open: migrations must not re-run
		s, err := Open(ctx, "sqlite:"+path)
		if err != nil {
			t.Fatal(err)
		}
		v, err := s.Version(ctx)
		if err != nil || v != 1 {
			t.Fatalf("version = %d, %v; want 1", v, err)
		}
		_ = s.Close()
	}
}
