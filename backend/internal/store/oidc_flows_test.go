package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
)

// Past the cap the oldest login in progress is forgotten, never the new one refused, and links in progress stay.
func TestOIDCFlowsAreCapped(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, "sqlite:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if _, err := s.CreateUser(ctx, NewUser{User: User{ID: "ann", Login: "ann", DisplayName: "Ann", Locale: "en"}, SkipInvitation: true}); err != nil {
		t.Fatal(err)
	}
	put := func(hash, link string, expires int64) {
		t.Helper()
		if err := s.CreateOIDCFlow(ctx, OIDCFlow{StateHash: hash, Nonce: "n", Verifier: "v", LinkUserID: link, ExpiresAt: expires}, 1, 3); err != nil {
			t.Fatal(err)
		}
	}
	put("link", "ann", 10)
	for i := range 5 {
		put(fmt.Sprintf("login%d", i), "", int64(100+i))
	}
	for hash, kept := range map[string]bool{"link": true, "login0": false, "login1": false, "login2": true, "login3": true, "login4": true} {
		if _, err := s.TakeOIDCFlow(ctx, hash, 1); (err == nil) != kept || (err != nil && !errors.Is(err, ErrNotFound)) {
			t.Errorf("%s: %v, want kept = %v", hash, err, kept)
		}
	}
}
