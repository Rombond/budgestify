package store

import (
	"context"
	"testing"
)

// Migration 056 gives each User and Household that holds a Security its own row: every Operation, Position and Price stays,
// and who only typed a symbol gets nothing of what the holders' bank reported (#186).
func TestMigration056GivesEachOwnerItsSecurities(t *testing.T) {
	ctx := context.Background()
	s := openEmpty(t)
	if err := s.migrate(ctx, upTo(t, 55), Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.write.ExecContext(ctx, `
INSERT INTO users (id, login, login_key, display_name, locale, is_admin, created_at, updated_at) VALUES
	('ann', 'ann', 'ann', 'ann', 'en', 0, 1, 1), ('bob', 'bob', 'bob', 'bob', 'en', 0, 1, 1), ('cid', 'cid', 'cid', 'cid', 'en', 0, 1, 1);
INSERT INTO households (id, name, reference_currency, created_at, updated_at) VALUES ('home', 'Home', 'CAD', 1, 1);
INSERT INTO accounts (id, owner_user_id, household_id, name, type, currency, opening_balance_minor, hidden, archived, created_at, updated_at) VALUES
	('a', 'ann', NULL, 'a', 'investment', 'CAD', 0, 0, 0, 1, 1), ('b', 'bob', NULL, 'b', 'investment', 'CAD', 0, 0, 0, 1, 1),
	('j', NULL, 'home', 'j', 'investment', 'CAD', 0, 0, 0, 1, 1);
INSERT INTO securities (id, symbol, name, currency, kind, created_by, created_at, isin, source) VALUES
	('vfv', 'VFV', 'typed by cid', 'CAD', 'etf', 'cid', 1, 'CA92205Y1051', 'user'),
	('zag', 'ZAG', 'Bonds', 'CAD', 'etf', 'ann', 1, NULL, 'connector'),
	('idle', 'IDLE', 'Idle', 'CAD', 'stock', 'bob', 1, NULL, 'user');
INSERT INTO investment_operations (id, account_id, security_id, kind, date, quantity, price, amount_minor, currency, created_at, updated_at, deleted_at) VALUES
	('o1', 'b', 'vfv', 'buy', '2026-01-01', '1', '2', 200, 'CAD', 1, 1, NULL), ('o2', 'j', 'vfv', 'buy', '2026-01-01', '3', '2', 600, 'CAD', 1, 1, NULL),
	('o3', 'b', 'zag', 'buy', '2026-01-01', '1', '2', 200, 'CAD', 1, 1, 5), ('o4', 'b', NULL, 'contribution', '2026-01-01', NULL, NULL, 200, 'CAD', 1, 1, NULL);
INSERT INTO positions (account_id, security_id, quantity, cost_basis_minor, realized_minor, currency, updated_at, cost_known) VALUES
	('a', 'vfv', '10', 5, 0, 'CAD', 1, 0), ('a', 'zag', '7', 5, 0, 'CAD', 1, 1), ('b', 'vfv', '1', 200, 0, 'CAD', 1, 1), ('j', 'vfv', '3', 600, 0, 'CAD', 1, 1);
INSERT INTO security_prices (security_id, date, price, source, trading_price) VALUES
	('vfv', '2026-01-02', '150', 'connector', ''), ('vfv', '2026-01-03', '151', 'yahoo', '110'), ('zag', '2026-01-02', '14', 'connector', '');
INSERT INTO security_price_backfills (security_id, provider, from_date, done_at) VALUES ('vfv', 'yahoo', '2021-01-01', 1);`); err != nil {
		t.Fatal(err)
	}
	if err := s.migrate(ctx, migrationsFS, Options{}); err != nil {
		t.Fatal(err)
	}
	l := s.LedgerRead()
	for _, c := range []struct {
		account, owner, household string
		quantities                map[string]string // by symbol
	}{
		{"a", "ann", "", map[string]string{"VFV": "10", "ZAG": "7"}},
		{"b", "bob", "", map[string]string{"VFV": "1"}},
		{"j", "", "home", map[string]string{"VFV": "3"}},
	} {
		ps, err := l.Positions(ctx, c.account)
		if err != nil || len(ps) != len(c.quantities) {
			t.Fatalf("%s: positions = %+v %v", c.account, ps, err)
		}
		for _, p := range ps {
			sec, err := l.Security(ctx, p.SecurityID)
			if err != nil || sec.OwnerUserID != c.owner || sec.HouseholdID != c.household || c.quantities[sec.Symbol] != p.Quantity || p.CostUnknown != (c.account == "a" && sec.Symbol == "VFV") {
				t.Errorf("%s: %+v of %+v %v", c.account, p, sec, err)
			}
			prices, _ := l.Prices(ctx, sec.ID, "", "")
			done, _ := l.PriceBackfilled(ctx, sec.ID, "yahoo")
			if want := map[string]int{"VFV": 2, "ZAG": 1}[sec.Symbol]; len(prices) != want || done != (sec.Symbol == "VFV") {
				t.Errorf("%s %s: prices = %+v, backfilled %v", c.account, sec.Symbol, prices, done)
			}
			if sec.Symbol == "VFV" && (sec.ISIN != "CA92205Y1051" || prices[1].TradingPrice != "110") {
				t.Errorf("%s: %+v %+v", c.account, sec, prices)
			}
		}
	}
	for id, owner := range map[string]string{"o1": "bob", "o2": "home", "o3": "bob"} {
		o, err := l.Operation(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if sec, err := l.Security(ctx, o.SecurityID); err != nil || sec.OwnerUserID+sec.HouseholdID != owner {
			t.Errorf("%s is on %+v %v", id, sec, err)
		}
	}
	if o, err := l.Operation(ctx, "o4"); err != nil || o.SecurityID != "" || o.AmountMinor != 200 {
		t.Errorf("contribution = %+v %v", o, err)
	}
	cid, err := l.SearchSecurities(ctx, "cid", nil, "")
	if err != nil || len(cid) != 1 || cid[0].Name != "typed by cid" || cid[0].ISIN != "" {
		t.Fatalf("cid's = %+v %v", cid, err)
	}
	if prices, _ := l.Prices(ctx, cid[0].ID, "", ""); len(prices) != 0 {
		t.Errorf("cid got the holders' prices: %+v", prices)
	}
	if got, err := l.SearchSecurities(ctx, "bob", []string{"home"}, "idle"); err != nil || len(got) != 1 || got[0].ID != "idle" {
		t.Errorf("bob's idle = %+v %v", got, err)
	}
	var broken int
	if err := s.write.QueryRowContext(ctx, `SELECT count(*) FROM pragma_foreign_key_check`).Scan(&broken); err != nil || broken != 0 {
		t.Errorf("foreign keys: %d broken, %v", broken, err)
	}
	var refs int
	if err := s.write.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE sql LIKE '%_new%' OR name LIKE '%security_scopes%'`).Scan(&refs); err != nil || refs != 0 {
		t.Errorf("%d leftovers of the rebuild, %v", refs, err)
	}
}
