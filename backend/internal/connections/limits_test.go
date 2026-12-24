package connections_test

import (
	"errors"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/connections"
	"github.com/Rombond/budgestify/backend/internal/ledger"
)

// Each of these is a call to the provider on the server's credentials, whose limits every User shares.
func TestNewConnectionsAndFullResyncsAreLimitedPerUser(t *testing.T) {
	f := newFixture(t)
	c := f.connect("bob", "item-b", f.account("bob", "", "Everyday").ID)
	for range connections.LinksPerWindow {
		if _, err := f.svc.Create(ctx, "ann", "invented"); !errors.Is(err, ledger.ErrInvalid) {
			t.Fatalf("invented token: %v", err)
		}
	}
	if _, err := f.svc.Create(ctx, "ann", "invented"); !errors.Is(err, connections.ErrThrottled) {
		t.Fatalf("past the limit: %v, want ErrThrottled", err)
	}
	if _, err := f.svc.Create(ctx, "bob", "invented"); !errors.Is(err, ledger.ErrInvalid) {
		t.Fatalf("another User: %v", err)
	}
	for range connections.SyncsPerWindow {
		if err := f.svc.Refresh(ctx, "bob", c.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.svc.Refresh(ctx, "bob", c.ID); !errors.Is(err, connections.ErrThrottled) {
		t.Fatalf("past the limit: %v, want ErrThrottled", err)
	}
	f.advance(connections.RateWindow)
	if err := f.svc.Refresh(ctx, "bob", c.ID); err != nil {
		t.Fatal(err)
	}
}
