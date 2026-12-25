package store

import (
	"context"
	"database/sql"
	"math/big"
	"strings"
)

// Portfolio and net worth (ADR 0014): securities, investment operations, positions, prices, contribution room
// and net worth snapshots. internal/portfolio owns the rules.

// SecurityRow is a row of securities. Exactly one of OwnerUserID and HouseholdID is set: whose Accounts it is used in.
type SecurityRow struct {
	OwnerUserID, HouseholdID                    string
	ID, Symbol, Name, Currency, Kind, CreatedBy string
	ISIN, CUSIP                                 string // "" when unknown
	Source                                      string // "user" (default) or "connector"
	TradingCurrency                             string // the trading currency when it is not Currency, else ""
	ProviderSymbol                              string // the listing its provider Prices come from; "" while unknown
	CreatedAt                                   int64
}

const securityCols = `id, symbol, name, currency, kind, COALESCE(created_by, ''), created_at, COALESCE(isin, ''), COALESCE(cusip, ''), source, trading_currency, provider_symbol,
	COALESCE(owner_user_id, ''), COALESCE(household_id, '')`

func scanSecurity(row interface{ Scan(...any) error }) (SecurityRow, error) {
	var s SecurityRow
	err := row.Scan(&s.ID, &s.Symbol, &s.Name, &s.Currency, &s.Kind, &s.CreatedBy, &s.CreatedAt, &s.ISIN, &s.CUSIP, &s.Source, &s.TradingCurrency, &s.ProviderSymbol,
		&s.OwnerUserID, &s.HouseholdID)
	return s, one(err)
}

func (l Ledger) querySecurities(ctx context.Context, q string, args ...any) ([]SecurityRow, error) {
	rows, err := l.q.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []SecurityRow
	for rows.Next() {
		s, err := scanSecurity(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// InsertSecurity adds a Security (a unique violation on (owner, symbol, currency, kind) is the caller's to detect first).
func (l Ledger) InsertSecurity(ctx context.Context, s SecurityRow) error {
	source := s.Source
	if source == "" {
		source = "user"
	}
	_, err := l.q.ExecContext(ctx, `INSERT INTO securities (id, symbol, name, currency, kind, created_by, created_at, isin, cusip, source,
		owner_user_id, household_id) VALUES (`+placeholders(12)+`)`, s.ID, s.Symbol, s.Name, s.Currency, s.Kind, nullable(s.CreatedBy), s.CreatedAt,
		nullable(s.ISIN), nullable(s.CUSIP), source, nullable(s.OwnerUserID), nullable(s.HouseholdID))
	return err
}

// SetSecurityFromConnector gives a typed Security the name and kind a Connector reports for it.
func (l Ledger) SetSecurityFromConnector(ctx context.Context, id, name, kind string) error {
	return affected(l.q.ExecContext(ctx, `UPDATE securities SET source = 'connector', name = ?, kind = ? WHERE id = ?`, name, kind, id))
}

// FillSecurityIDs sets the ISIN and CUSIP of a Security that has none yet (never overwrites one).
func (l Ledger) FillSecurityIDs(ctx context.Context, id, isin, cusip string) error {
	_, err := l.q.ExecContext(ctx, `UPDATE securities SET isin = COALESCE(isin, ?), cusip = COALESCE(cusip, ?) WHERE id = ?`,
		nullable(isin), nullable(cusip), id)
	return err
}

// Security reads a Security by id.
func (l Ledger) Security(ctx context.Context, id string) (SecurityRow, error) {
	return scanSecurity(l.q.QueryRowContext(ctx, `SELECT `+securityCols+` FROM securities WHERE id = ?`, id))
}

// SecuritiesBySymbol lists the Securities of a User or a Household (one of the two) with a symbol and currency: at most one
// per kind.
func (l Ledger) SecuritiesBySymbol(ctx context.Context, ownerUserID, householdID, symbol, currency string) ([]SecurityRow, error) {
	return l.querySecurities(ctx, `SELECT `+securityCols+` FROM securities WHERE symbol = ? AND currency = ?
		AND (owner_user_id = ? OR household_id = ?) ORDER BY kind`, symbol, currency, nullable(ownerUserID), nullable(householdID))
}

// SearchSecurities lists the Securities of a User and of Households whose symbol starts with, or whose name contains, q (all
// when empty), the User's own first among those of one symbol, currency and kind.
func (l Ledger) SearchSecurities(ctx context.Context, userID string, householdIDs []string, q string) ([]SecurityRow, error) {
	esc := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.ToLower(q))
	args := append([]any{userID}, anys(householdIDs)...)
	in := `NULL`
	if len(householdIDs) > 0 {
		in = placeholders(len(householdIDs))
	}
	return l.querySecurities(ctx, `SELECT `+securityCols+` FROM securities WHERE (owner_user_id = ? OR household_id IN (`+in+`))
		AND (? = '' OR lower(symbol) LIKE ? ESCAPE '\' OR lower(name) LIKE ? ESCAPE '\')
		ORDER BY symbol, currency, kind, household_id IS NOT NULL, household_id`, append(args, q, esc+"%", "%"+esc+"%")...)
}

// RescopeSecurities makes the Operations and Positions of an Account use the Securities of its new owner (a User or a
// Household): the one with the same symbol, currency and kind, else a copy. One without Prices takes those the Account had.
func (l Ledger) RescopeSecurities(ctx context.Context, accountID, ownerUserID, householdID string, newID func() string) error {
	used, err := l.querySecurities(ctx, `SELECT `+securityCols+` FROM securities WHERE id IN (
		SELECT security_id FROM investment_operations WHERE account_id = ? UNION SELECT security_id FROM positions WHERE account_id = ?)`,
		accountID, accountID)
	if err != nil {
		return err
	}
	for _, from := range used {
		if from.OwnerUserID == ownerUserID && from.HouseholdID == householdID {
			continue
		}
		to, err := l.SecurityIn(ctx, from, ownerUserID, householdID, newID)
		if err != nil {
			return err
		}
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{`UPDATE securities SET trading_currency = ?, provider_symbol = ? WHERE id = ? AND NOT EXISTS (SELECT 1 FROM security_prices
				WHERE security_id = ?)`, []any{from.TradingCurrency, from.ProviderSymbol, to.ID, to.ID}},
			{`INSERT INTO security_price_backfills (security_id, provider, from_date, done_at) SELECT ?, provider, from_date, done_at
				FROM security_price_backfills WHERE security_id = ? AND NOT EXISTS (SELECT 1 FROM security_prices WHERE security_id = ?)
				AND NOT EXISTS (SELECT 1 FROM security_price_backfills WHERE security_id = ?)`, []any{to.ID, from.ID, to.ID, to.ID}},
			{`INSERT INTO security_prices (security_id, date, price, source, trading_price) SELECT ?, date, price, source, trading_price
				FROM security_prices WHERE security_id = ? AND NOT EXISTS (SELECT 1 FROM security_prices WHERE security_id = ?)`,
				[]any{to.ID, from.ID, to.ID}},
			{`UPDATE investment_operations SET security_id = ? WHERE account_id = ? AND security_id = ?`, []any{to.ID, accountID, from.ID}},
			{`UPDATE positions SET security_id = ? WHERE account_id = ? AND security_id = ?`, []any{to.ID, accountID, from.ID}},
		} {
			if _, err := l.q.ExecContext(ctx, q.sql, q.args...); err != nil {
				return err
			}
		}
	}
	return nil
}

// SecurityIn is the Security of a User or a Household that is the same as from (symbol, currency and kind), created when they
// have none. Its Prices are not copied: they tell when its first owner's bank reported them.
func (l Ledger) SecurityIn(ctx context.Context, from SecurityRow, ownerUserID, householdID string, newID func() string) (SecurityRow, error) {
	have, err := l.SecuritiesBySymbol(ctx, ownerUserID, householdID, from.Symbol, from.Currency)
	if err != nil {
		return from, err
	}
	for _, s := range have {
		if s.Kind == from.Kind {
			return s, nil
		}
	}
	to := from
	to.ID, to.OwnerUserID, to.HouseholdID, to.TradingCurrency, to.ProviderSymbol = newID(), ownerUserID, householdID, "", ""
	return to, l.InsertSecurity(ctx, to)
}

// HeldSecurities lists the Securities with at least one live Operation, by symbol.
func (l Ledger) HeldSecurities(ctx context.Context) ([]SecurityRow, error) {
	return l.querySecurities(ctx, `SELECT `+securityCols+` FROM securities WHERE id IN (SELECT security_id FROM
		investment_operations WHERE security_id IS NOT NULL AND deleted_at IS NULL)
		OR id IN (SELECT security_id FROM positions WHERE account_id IN (SELECT account_id FROM investment_feeds))
		ORDER BY symbol, currency`)
}

// --- Operations

// OperationRow is a row of investment_operations; DeletedAt 0 means not deleted. Quantity and Price are "" for none.
type OperationRow struct {
	ID, AccountID, SecurityID, Kind, Date, Quantity, Price, Currency, ExternalID, CreatedBy string
	AmountMinor, FeesMinor, CreatedAt, UpdatedAt, DeletedAt                                 int64
}

const operationCols = `id, account_id, COALESCE(security_id, ''), kind, date, COALESCE(quantity, ''), COALESCE(price, ''),
	amount_minor, fees_minor, currency, COALESCE(external_id, ''), COALESCE(created_by, ''), created_at, updated_at, COALESCE(deleted_at, 0)`

func scanOperation(row interface{ Scan(...any) error }) (OperationRow, error) {
	var o OperationRow
	err := row.Scan(&o.ID, &o.AccountID, &o.SecurityID, &o.Kind, &o.Date, &o.Quantity, &o.Price, &o.AmountMinor,
		&o.FeesMinor, &o.Currency, &o.ExternalID, &o.CreatedBy, &o.CreatedAt, &o.UpdatedAt, &o.DeletedAt)
	return o, one(err)
}

func (l Ledger) InsertOperation(ctx context.Context, o OperationRow) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO investment_operations (id, account_id, security_id, kind, date, quantity,
		price, amount_minor, fees_minor, currency, external_id, created_by, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, o.ID, o.AccountID, nullable(o.SecurityID), o.Kind, o.Date,
		nullable(o.Quantity), nullable(o.Price), o.AmountMinor, o.FeesMinor, o.Currency, nullable(o.ExternalID),
		nullable(o.CreatedBy), o.CreatedAt, o.UpdatedAt)
	return err
}

// UpdateOperation rewrites everything but the id, Account, external id and creator.
func (l Ledger) UpdateOperation(ctx context.Context, o OperationRow) error {
	return affected(l.q.ExecContext(ctx, `UPDATE investment_operations SET security_id = ?, kind = ?, date = ?,
		quantity = ?, price = ?, amount_minor = ?, fees_minor = ?, currency = ?, updated_at = ? WHERE id = ?`,
		nullable(o.SecurityID), o.Kind, o.Date, nullable(o.Quantity), nullable(o.Price), o.AmountMinor, o.FeesMinor,
		o.Currency, o.UpdatedAt, o.ID))
}

func (l Ledger) SoftDeleteOperation(ctx context.Context, id string, now int64) error {
	return affected(l.q.ExecContext(ctx, `UPDATE investment_operations SET deleted_at = ?, updated_at = ? WHERE id = ?
		AND deleted_at IS NULL`, now, now, id))
}

// Operation reads an Operation, deleted or not.
func (l Ledger) Operation(ctx context.Context, id string) (OperationRow, error) {
	return scanOperation(l.q.QueryRowContext(ctx, `SELECT `+operationCols+` FROM investment_operations WHERE id = ?`, id))
}

// HasExternalOperation reports whether the Account already has an Operation (deleted or not) with this external id.
func (l Ledger) HasExternalOperation(ctx context.Context, accountID, externalID string) (bool, error) {
	var n int
	err := l.q.QueryRowContext(ctx, `SELECT count(*) FROM investment_operations WHERE account_id = ? AND external_id = ?`,
		accountID, externalID).Scan(&n)
	return n > 0, err
}

// OperationFilter narrows Operations; zero fields do not filter. Dates are inclusive.
type OperationFilter struct {
	AccountIDs []string
	SecurityID string
	From, To   string
	Kind       string
	// WithReported adds those a Connector reported (they have an external id), which never count for Positions (ADR 0027).
	WithReported bool
}

// Operations lists live Operations by date, then creation (the replay order).
func (l Ledger) Operations(ctx context.Context, f OperationFilter) ([]OperationRow, error) {
	if len(f.AccountIDs) == 0 {
		return nil, nil
	}
	q, args := `SELECT `+operationCols+` FROM investment_operations WHERE deleted_at IS NULL AND account_id IN (`+
		placeholders(len(f.AccountIDs))+`)`, []any{}
	for _, a := range f.AccountIDs {
		args = append(args, a)
	}
	if !f.WithReported {
		q += " AND external_id IS NULL"
	}
	add := func(cond, v string) {
		if v != "" {
			q += " AND " + cond
			args = append(args, v)
		}
	}
	add("security_id = ?", f.SecurityID)
	add("date >= ?", f.From)
	add("date <= ?", f.To)
	add("kind = ?", f.Kind)
	rows, err := l.q.QueryContext(ctx, q+` ORDER BY date, created_at, id`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []OperationRow
	for rows.Next() {
		o, err := scanOperation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// --- Positions

// PositionRow is a row of positions.
type PositionRow struct {
	AccountID, SecurityID, Quantity, Currency string
	CostBasisMinor, RealizedMinor, UpdatedAt  int64
	CostUnknown                               bool // the Connector did not report the cost (CostBasisMinor is 0)
}

// ReplacePositions makes the positions of an Account exactly rows.
func (l Ledger) ReplacePositions(ctx context.Context, accountID string, rows []PositionRow) error {
	if _, err := l.q.ExecContext(ctx, `DELETE FROM positions WHERE account_id = ?`, accountID); err != nil {
		return err
	}
	for _, r := range rows {
		if _, err := l.q.ExecContext(ctx, `INSERT INTO positions (account_id, security_id, quantity, cost_basis_minor,
			realized_minor, currency, updated_at, cost_known) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, accountID, r.SecurityID, r.Quantity,
			r.CostBasisMinor, r.RealizedMinor, r.Currency, r.UpdatedAt, !r.CostUnknown); err != nil {
			return err
		}
	}
	return nil
}

// Positions lists the stored positions of an Account, by security id.
func (l Ledger) Positions(ctx context.Context, accountID string) ([]PositionRow, error) {
	rows, err := l.q.QueryContext(ctx, `SELECT account_id, security_id, quantity, cost_basis_minor, realized_minor,
		currency, updated_at, NOT cost_known FROM positions WHERE account_id = ? ORDER BY security_id`, accountID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []PositionRow
	for rows.Next() {
		var p PositionRow
		if err := rows.Scan(&p.AccountID, &p.SecurityID, &p.Quantity, &p.CostBasisMinor, &p.RealizedMinor, &p.Currency, &p.UpdatedAt, &p.CostUnknown); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// --- Prices

// PriceRow is a row of security_prices.
type PriceRow struct {
	SecurityID, Date, Price, Source string
	TradingPrice                    string // the close in the Security's quote currency, "" when it has none
}

// PutPrices inserts or replaces prices.
func (l Ledger) PutPrices(ctx context.Context, rows []PriceRow) error {
	for _, r := range rows {
		if _, err := l.q.ExecContext(ctx, `INSERT INTO security_prices (security_id, date, price, source, trading_price)
			VALUES (?, ?, ?, ?, ?) ON CONFLICT (security_id, date) DO UPDATE SET price = excluded.price,
			source = excluded.source, trading_price = excluded.trading_price`,
			r.SecurityID, r.Date, r.Price, r.Source, r.TradingPrice); err != nil {
			return err
		}
	}
	return nil
}

// PriceSourceConnector marks a Price a Connector's Holdings snapshot reported.
const PriceSourceConnector = "connector"

// PutConnectorPrices inserts Prices from a Holdings snapshot: a day's Price from a provider or an Operation is
// never replaced, only an earlier connector Price of that day is.
func (l Ledger) PutConnectorPrices(ctx context.Context, rows []PriceRow) error {
	for _, r := range rows {
		if _, err := l.q.ExecContext(ctx, `INSERT INTO security_prices (security_id, date, price, source) VALUES (?, ?, ?, ?)
			ON CONFLICT (security_id, date) DO UPDATE SET price = excluded.price WHERE security_prices.source = ?`,
			r.SecurityID, r.Date, r.Price, PriceSourceConnector, PriceSourceConnector); err != nil {
			return err
		}
	}
	return nil
}

// PriceOnOrBefore is the latest price on or before date (ErrNotFound when none).
func (l Ledger) PriceOnOrBefore(ctx context.Context, securityID, date string) (PriceRow, error) {
	var p PriceRow
	err := l.q.QueryRowContext(ctx, `SELECT security_id, date, price, source, trading_price FROM security_prices
		WHERE security_id = ? AND date <= ? ORDER BY date DESC LIMIT 1`, securityID, date).Scan(&p.SecurityID, &p.Date, &p.Price, &p.Source, &p.TradingPrice)
	return p, one(err)
}

// Prices lists prices from..to (inclusive; "" for open), oldest first.
func (l Ledger) Prices(ctx context.Context, securityID, from, to string) ([]PriceRow, error) {
	rows, err := l.q.QueryContext(ctx, `SELECT security_id, date, price, source, trading_price FROM security_prices WHERE security_id = ?
		AND (? = '' OR date >= ?) AND (? = '' OR date <= ?) ORDER BY date`, securityID, from, from, to, to)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []PriceRow
	for rows.Next() {
		var p PriceRow
		if err := rows.Scan(&p.SecurityID, &p.Date, &p.Price, &p.Source, &p.TradingPrice); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// PriceBefore is the latest provider or connector price strictly before date (ErrNotFound when none).
func (l Ledger) PriceBefore(ctx context.Context, securityID, date string) (PriceRow, error) {
	var p PriceRow
	err := l.q.QueryRowContext(ctx, `SELECT security_id, date, price, source, trading_price FROM security_prices
		WHERE security_id = ? AND date < ? AND source NOT IN ('operation', 'cash') ORDER BY date DESC LIMIT 1`,
		securityID, date).Scan(&p.SecurityID, &p.Date, &p.Price, &p.Source, &p.TradingPrice)
	return p, one(err)
}

// PriceBackfilled reports whether provider already backfilled the Security's history.
func (l Ledger) PriceBackfilled(ctx context.Context, securityID, provider string) (bool, error) {
	var n int
	err := l.q.QueryRowContext(ctx, `SELECT count(*) FROM security_price_backfills WHERE security_id = ? AND provider = ?`,
		securityID, provider).Scan(&n)
	return n > 0, err
}

// SetProviderSymbol records which listing a Security's provider Prices come from.
func (l Ledger) SetProviderSymbol(ctx context.Context, id, symbol string) error {
	return affected(l.q.ExecContext(ctx, `UPDATE securities SET provider_symbol = ? WHERE id = ?`, symbol, id))
}

// MarkPriceBackfilled records that provider backfilled the Security's history from fromDate.
func (l Ledger) MarkPriceBackfilled(ctx context.Context, securityID, provider, fromDate string, at int64) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO security_price_backfills (security_id, provider, from_date, done_at)
		VALUES (?, ?, ?, ?) ON CONFLICT (security_id, provider) DO UPDATE SET from_date = excluded.from_date,
		done_at = excluded.done_at`, securityID, provider, fromDate, at)
	return err
}

// ForgetProviderPrices deletes a Security's Prices from provider and its backfill mark: the next refresh fetches the
// whole window again.
func (l Ledger) ForgetProviderPrices(ctx context.Context, securityID, provider string) error {
	if _, err := l.q.ExecContext(ctx, `DELETE FROM security_prices WHERE security_id = ? AND source = ?`, securityID, provider); err != nil {
		return err
	}
	_, err := l.q.ExecContext(ctx, `DELETE FROM security_price_backfills WHERE security_id = ? AND provider = ?`, securityID, provider)
	return err
}

// LatestPriceDate is the date of the newest stored price of a Security ("" when none).
func (l Ledger) LatestPriceDate(ctx context.Context, securityID string) (string, error) {
	var d *string
	err := l.q.QueryRowContext(ctx, `SELECT max(date) FROM security_prices WHERE security_id = ?`, securityID).Scan(&d)
	if d == nil {
		return "", err
	}
	return *d, err
}

// --- Contribution room

// RoomRow is a row of contribution_room.
type RoomRow struct {
	UserID, Subtype, Currency string
	Year                      int
	LimitMinor, UpdatedAt     int64
}

// PutRoom inserts or replaces a yearly limit.
func (l Ledger) PutRoom(ctx context.Context, r RoomRow) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO contribution_room (user_id, subtype, year, limit_minor, currency, updated_at)
		VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (user_id, subtype, year) DO UPDATE SET limit_minor = excluded.limit_minor,
		currency = excluded.currency, updated_at = excluded.updated_at`, r.UserID, r.Subtype, r.Year, r.LimitMinor, r.Currency, r.UpdatedAt)
	return err
}

// Room is the limit of a User's subtype and year (ErrNotFound when none was entered).
func (l Ledger) Room(ctx context.Context, userID, subtype string, year int) (RoomRow, error) {
	var r RoomRow
	err := l.q.QueryRowContext(ctx, `SELECT user_id, subtype, year, limit_minor, currency, updated_at FROM contribution_room
		WHERE user_id = ? AND subtype = ? AND year = ?`, userID, subtype, year).Scan(&r.UserID, &r.Subtype, &r.Year, &r.LimitMinor, &r.Currency, &r.UpdatedAt)
	return r, one(err)
}

// Rooms lists the limits of a User for a year, by subtype.
func (l Ledger) Rooms(ctx context.Context, userID string, year int) ([]RoomRow, error) {
	rows, err := l.q.QueryContext(ctx, `SELECT user_id, subtype, year, limit_minor, currency, updated_at FROM contribution_room
		WHERE user_id = ? AND year = ? ORDER BY subtype`, userID, year)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []RoomRow
	for rows.Next() {
		var r RoomRow
		if err := rows.Scan(&r.UserID, &r.Subtype, &r.Year, &r.LimitMinor, &r.Currency, &r.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// --- Net worth

// BalanceRow is an Account's balance on a date: its opening balance plus its live Transactions up to then.
type BalanceRow struct {
	AccountID, Currency string
	Minor               int64
	Overflow            bool // the sum does not fit: Minor is 0
}

// sumHalves selects the sum of an amount column as two sums that cannot overflow (SUM fails the whole query when it
// does); joinSum puts them back together.
func sumHalves(col string) string {
	return `COALESCE(SUM(` + col + ` / 1000000000), 0), COALESCE(SUM(` + col + ` % 1000000000), 0)`
}

// joinSum is start plus the sum read as sumHalves; 0 and false when it does not fit.
func joinSum(start, hi, lo int64) (int64, bool) {
	n := new(big.Int).Mul(big.NewInt(hi), big.NewInt(1_000_000_000))
	n.Add(n, big.NewInt(lo)).Add(n, big.NewInt(start))
	if !n.IsInt64() {
		return 0, false
	}
	return n.Int64(), true
}

// AccountBalances is the balance of each Account on date (inclusive), every live Transaction counted.
func (l Ledger) AccountBalances(ctx context.Context, accountIDs []string, date string) ([]BalanceRow, error) {
	return l.balances(ctx, "", nil, false, accountIDs, date)
}

// AccountBalancesFor is AccountBalances restricted to the Transactions the reader sees: those they own, and the
// household lines (no owner) of their Households.
func (l Ledger) AccountBalancesFor(ctx context.Context, userID string, householdIDs []string, accountIDs []string, date string) ([]BalanceRow, error) {
	return l.balances(ctx, userID, householdIDs, true, accountIDs, date)
}

func (l Ledger) balances(ctx context.Context, userID string, householdIDs []string, visible bool, accountIDs []string, date string) ([]BalanceRow, error) {
	if len(accountIDs) == 0 {
		return nil, nil
	}
	args := []any{date}
	vis := ""
	if visible {
		vis = ` AND (t.owner_user_id = ?`
		args = append(args, userID)
		if len(householdIDs) > 0 {
			vis += ` OR (t.owner_user_id IS NULL AND t.household_id IN (` + placeholders(len(householdIDs)) + `))`
			for _, h := range householdIDs {
				args = append(args, h)
			}
		}
		vis += `)`
	}
	for _, a := range accountIDs {
		args = append(args, a)
	}
	rows, err := l.q.QueryContext(ctx, `SELECT a.id, a.currency, a.opening_balance_minor, `+sumHalves("t.amount_minor")+`
		FROM accounts a LEFT JOIN transactions t ON t.account_id = a.id AND t.deleted_at IS NULL AND t.date <= ?`+vis+`
		WHERE a.id IN (`+placeholders(len(accountIDs))+`) GROUP BY a.id, a.currency, a.opening_balance_minor ORDER BY a.id`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []BalanceRow
	for rows.Next() {
		var b BalanceRow
		var opening, hi, lo int64
		if err := rows.Scan(&b.AccountID, &b.Currency, &opening, &hi, &lo); err != nil {
			return nil, err
		}
		n, ok := joinSum(opening, hi, lo)
		b.Minor, b.Overflow = n, !ok
		out = append(out, b)
	}
	return out, rows.Err()
}

// EarliestDataDate is the first date (YYYY-MM-DD) any of the Accounts has data: its creation, a live Transaction or
// an Operation. "" when there are no Accounts.
func (l Ledger) EarliestDataDate(ctx context.Context, accountIDs []string) (string, error) {
	if len(accountIDs) == 0 {
		return "", nil
	}
	in := placeholders(len(accountIDs))
	args := make([]any, 0, 3*len(accountIDs))
	for i := 0; i < 3; i++ {
		for _, a := range accountIDs {
			args = append(args, a)
		}
	}
	var d sql.NullString
	err := l.q.QueryRowContext(ctx, `SELECT MIN(d) FROM (
		SELECT date(created_at, 'unixepoch') AS d FROM accounts WHERE id IN (`+in+`)
		UNION ALL SELECT date FROM transactions WHERE deleted_at IS NULL AND account_id IN (`+in+`)
		UNION ALL SELECT date FROM investment_operations WHERE deleted_at IS NULL AND external_id IS NULL AND account_id IN (`+in+`))`, args...).Scan(&d)
	return d.String, err
}

// SnapshotRow is a row of net_worth_snapshots.
type SnapshotRow struct {
	Scope, ScopeID, Date, Currency                  string
	AssetsMinor, InvestmentsMinor, LiabilitiesMinor int64
	CreatedAt                                       int64
}

// AccountValueRow is a row of account_value_snapshots.
// Cost and Gain are nil on a day stored before they were (migration 059).
type AccountValueRow struct {
	AccountID, Date, Currency string
	Minor, CreatedAt          int64
	Cost, Gain                *int64
}

// PutAccountValue inserts or replaces what an Account was worth on a day.
func (l Ledger) PutAccountValue(ctx context.Context, v AccountValueRow) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO account_value_snapshots (account_id, date, currency, value_minor, cost_minor, gain_minor, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT (account_id, date) DO UPDATE SET currency = excluded.currency,
		value_minor = excluded.value_minor, cost_minor = excluded.cost_minor, gain_minor = excluded.gain_minor,
		created_at = excluded.created_at`, v.AccountID, v.Date, v.Currency, v.Minor, v.Cost, v.Gain, v.CreatedAt)
	return err
}

// AccountValues lists the stored values of Accounts from..to inclusive.
func (l Ledger) AccountValues(ctx context.Context, accountIDs []string, from, to string) ([]AccountValueRow, error) {
	if len(accountIDs) == 0 {
		return nil, nil
	}
	args := make([]any, 0, len(accountIDs)+2)
	for _, id := range accountIDs {
		args = append(args, id)
	}
	rows, err := l.q.QueryContext(ctx, `SELECT account_id, date, currency, value_minor, cost_minor, gain_minor, created_at FROM account_value_snapshots
		WHERE account_id IN (`+placeholders(len(accountIDs))+`) AND date >= ? AND date <= ?`, append(args, from, to)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []AccountValueRow
	for rows.Next() {
		var v AccountValueRow
		if err := rows.Scan(&v.AccountID, &v.Date, &v.Currency, &v.Minor, &v.Cost, &v.Gain, &v.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Snapshots lists the snapshots of a scope in a currency from..to inclusive, oldest first.
func (l Ledger) Snapshots(ctx context.Context, scope, scopeID, currency, from, to string) ([]SnapshotRow, error) {
	rows, err := l.q.QueryContext(ctx, `SELECT scope, scope_id, date, currency, assets_minor, investments_minor,
		liabilities_minor, created_at FROM net_worth_snapshots WHERE scope = ? AND scope_id = ? AND currency = ?
		AND date >= ? AND date <= ? ORDER BY date`, scope, scopeID, currency, from, to)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []SnapshotRow
	for rows.Next() {
		var s SnapshotRow
		if err := rows.Scan(&s.Scope, &s.ScopeID, &s.Date, &s.Currency, &s.AssetsMinor, &s.InvestmentsMinor, &s.LiabilitiesMinor, &s.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// UserIDs lists every User id.
func (l Ledger) UserIDs(ctx context.Context) ([]string, error) {
	return l.strings(ctx, `SELECT id FROM users ORDER BY id`)
}

// HouseholdIDs lists every Household id.
func (l Ledger) HouseholdIDs(ctx context.Context) ([]string, error) {
	return l.strings(ctx, `SELECT id FROM households ORDER BY id`)
}

func (l Ledger) strings(ctx context.Context, q string) ([]string, error) {
	rows, err := l.q.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// SecurityInAccounts reports whether a live Operation on the Security exists in any of the Accounts.
func (l Ledger) SecurityInAccounts(ctx context.Context, accountIDs []string, securityID string) (bool, error) {
	if len(accountIDs) == 0 {
		return false, nil
	}
	args := []any{securityID}
	for _, a := range accountIDs {
		args = append(args, a)
	}
	var n int
	err := l.q.QueryRowContext(ctx, `SELECT count(*) FROM investment_operations WHERE security_id = ? AND deleted_at IS NULL
		AND account_id IN (`+placeholders(len(accountIDs))+`)`, args...).Scan(&n)
	if err != nil || n > 0 {
		return n > 0, err
	}
	err = l.q.QueryRowContext(ctx, `SELECT count(*) FROM positions WHERE security_id = ? AND account_id IN (`+
		placeholders(len(accountIDs))+`) AND account_id IN (SELECT account_id FROM investment_feeds)`, args...).Scan(&n)
	return n > 0, err
}

// --- Investment feeds (ADR 0017)

// FeedRow says an Account's Positions come from a connection's Holdings snapshot.
type FeedRow struct {
	AccountID, ConnectionID, AsOf, FedSince string
	// KnownFrom is the first day from which every movement was reported ("": none was), see ADR 0027.
	KnownFrom string
	SyncedAt  int64
}

// PutFeed makes accountID's Positions come from the connection (or records a newer snapshot).
func (l Ledger) PutFeed(ctx context.Context, f FeedRow) error {
	// fed_since keeps the day the feed began, unless another connection takes the Account over
	_, err := l.q.ExecContext(ctx, `INSERT INTO investment_feeds (account_id, connection_id, as_of, synced_at, fed_since) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (account_id) DO UPDATE SET as_of = excluded.as_of, synced_at = excluded.synced_at,
		fed_since = CASE WHEN investment_feeds.connection_id = excluded.connection_id THEN investment_feeds.fed_since
			ELSE excluded.fed_since END,
		known_from = CASE WHEN investment_feeds.connection_id = excluded.connection_id THEN investment_feeds.known_from
			ELSE '' END, connection_id = excluded.connection_id`,
		f.AccountID, f.ConnectionID, f.AsOf, f.SyncedAt, f.FedSince)
	return err
}

// SetFeedKnownFrom records the first day from which every movement of a fed Account is known.
func (l Ledger) SetFeedKnownFrom(ctx context.Context, accountID, day string) error {
	return affected(l.q.ExecContext(ctx, `UPDATE investment_feeds SET known_from = ? WHERE account_id = ?`, day, accountID))
}

// DeleteReportedOperations deletes the Operations a Connector reported on an Account: those dated from from on, but keep.
func (l Ledger) DeleteReportedOperations(ctx context.Context, accountID, from string, keep map[string]bool) error {
	rows, err := l.Operations(ctx, OperationFilter{AccountIDs: []string{accountID}, From: from, WithReported: true})
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.ExternalID == "" || keep[r.ExternalID] {
			continue
		}
		if _, err := l.q.ExecContext(ctx, `DELETE FROM investment_operations WHERE id = ?`, r.ID); err != nil {
			return err
		}
	}
	return nil
}

// DeleteFeed returns accountID's Positions to its Operations.
func (l Ledger) DeleteFeed(ctx context.Context, accountID string) error {
	_, err := l.q.ExecContext(ctx, `DELETE FROM investment_feeds WHERE account_id = ?`, accountID)
	return err
}

// Feed reads the feed of an Account (ErrNotFound when its Positions come from Operations).
func (l Ledger) Feed(ctx context.Context, accountID string) (FeedRow, error) {
	var f FeedRow
	err := l.q.QueryRowContext(ctx, `SELECT account_id, connection_id, as_of, synced_at, fed_since, known_from FROM investment_feeds WHERE account_id = ?`,
		accountID).Scan(&f.AccountID, &f.ConnectionID, &f.AsOf, &f.SyncedAt, &f.FedSince, &f.KnownFrom)
	return f, one(err)
}

// Feeds lists the feeds among accountIDs, by Account.
func (l Ledger) Feeds(ctx context.Context, accountIDs []string) (map[string]FeedRow, error) {
	out := map[string]FeedRow{}
	if len(accountIDs) == 0 {
		return out, nil
	}
	rows, err := l.q.QueryContext(ctx, `SELECT account_id, connection_id, as_of, synced_at, fed_since, known_from FROM investment_feeds
		WHERE account_id IN (`+placeholders(len(accountIDs))+`)`, anys(accountIDs)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var f FeedRow
		if err := rows.Scan(&f.AccountID, &f.ConnectionID, &f.AsOf, &f.SyncedAt, &f.FedSince, &f.KnownFrom); err != nil {
			return nil, err
		}
		out[f.AccountID] = f
	}
	return out, rows.Err()
}

// FeedsOfConnection lists the feeds a connection holds.
func (l Ledger) FeedsOfConnection(ctx context.Context, connID string) ([]FeedRow, error) {
	rows, err := l.q.QueryContext(ctx, `SELECT account_id, connection_id, as_of, synced_at, fed_since, known_from FROM investment_feeds
		WHERE connection_id = ? ORDER BY account_id`, connID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []FeedRow
	for rows.Next() {
		var f FeedRow
		if err := rows.Scan(&f.AccountID, &f.ConnectionID, &f.AsOf, &f.SyncedAt, &f.FedSince, &f.KnownFrom); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// ContributionOperations lists the live contribution Operations of a User's own personal Accounts of a kind in
// from..to, whatever the state of those Accounts (archived or deleted ones still count).
func (l Ledger) ContributionOperations(ctx context.Context, userID, subtype, from, to string) ([]OperationRow, error) {
	rows, err := l.q.QueryContext(ctx, `SELECT `+operationCols+` FROM investment_operations WHERE deleted_at IS NULL
		AND kind = 'contribution' AND date >= ? AND date <= ? AND account_id IN (SELECT id FROM accounts
		WHERE owner_user_id = ? AND type = 'investment' AND investment_subtype = ?) ORDER BY date, created_at, id`,
		from, to, userID, subtype)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []OperationRow
	for rows.Next() {
		o, err := scanOperation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// LastTradeOnOrBefore is the latest buy or sale of a Security in the Accounts on or before date (ErrNotFound when none).
func (l Ledger) LastTradeOnOrBefore(ctx context.Context, accountIDs []string, securityID, date string) (OperationRow, error) {
	if len(accountIDs) == 0 {
		return OperationRow{}, ErrNotFound
	}
	args := []any{securityID, date}
	for _, a := range accountIDs {
		args = append(args, a)
	}
	return scanOperation(l.q.QueryRowContext(ctx, `SELECT `+operationCols+` FROM investment_operations WHERE security_id = ?
		AND deleted_at IS NULL AND external_id IS NULL AND kind IN ('buy', 'sell') AND price IS NOT NULL AND date <= ? AND account_id IN (`+
		placeholders(len(accountIDs))+`) ORDER BY date DESC, created_at DESC, id DESC LIMIT 1`, args...))
}

// CountSecuritiesBy counts the Securities a User typed at or after since (unix seconds).
func (l Ledger) CountSecuritiesBy(ctx context.Context, userID string, since int64) (int, error) {
	var n int
	err := l.q.QueryRowContext(ctx, `SELECT count(*) FROM securities WHERE owner_user_id = ? AND source = 'user' AND created_at >= ?`, userID, since).Scan(&n)
	return n, err
}

// OrphanFeeds lists the feeds whose connection no longer exists (an interrupted unlink).
func (l Ledger) OrphanFeeds(ctx context.Context) ([]FeedRow, error) {
	rows, err := l.q.QueryContext(ctx, `SELECT account_id, connection_id, as_of, synced_at, fed_since, known_from FROM investment_feeds
		WHERE connection_id NOT IN (SELECT id FROM bank_connections) ORDER BY account_id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []FeedRow
	for rows.Next() {
		var f FeedRow
		if err := rows.Scan(&f.AccountID, &f.ConnectionID, &f.AsOf, &f.SyncedAt, &f.FedSince, &f.KnownFrom); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// FeedsNotOfProvider lists the feeds whose connection is not a live one of provider ("" matches none: every feed).
func (l Ledger) FeedsNotOfProvider(ctx context.Context, provider string) ([]FeedRow, error) {
	rows, err := l.q.QueryContext(ctx, `SELECT account_id, connection_id, as_of, synced_at, fed_since, known_from FROM investment_feeds
		WHERE connection_id NOT IN (SELECT id FROM bank_connections WHERE provider = ?) ORDER BY account_id`, provider)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []FeedRow
	for rows.Next() {
		var f FeedRow
		if err := rows.Scan(&f.AccountID, &f.ConnectionID, &f.AsOf, &f.SyncedAt, &f.FedSince, &f.KnownFrom); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// RelabelFedCosts says that the costs a Connector gave for a Security in currency from are in currency to.
func (l Ledger) RelabelFedCosts(ctx context.Context, securityID, from, to string) error {
	_, err := l.q.ExecContext(ctx, `UPDATE positions SET currency = ? WHERE security_id = ? AND currency = ?
		AND account_id IN (SELECT account_id FROM investment_feeds)`, to, securityID, from)
	return err
}

// SetTradingCurrency records the currency a Security trades in when it is not its own ("" resets it) and drops
// its Connector Prices when one is set: a Connector reports those in the holding's currency label, which is
// then not what the number is in.
func (l Ledger) SetTradingCurrency(ctx context.Context, id, currency string) error {
	if _, err := l.q.ExecContext(ctx, `UPDATE securities SET trading_currency = ? WHERE id = ?`, currency, id); err != nil {
		return err
	}
	if currency == "" {
		return nil
	}
	_, err := l.q.ExecContext(ctx, `DELETE FROM security_prices WHERE security_id = ? AND source = ?`, id, PriceSourceConnector)
	return err
}

// LatestConnectorPrice is a Security's newest Price from a Connector's snapshot ("" when none).
func (l Ledger) LatestConnectorPrice(ctx context.Context, securityID string) (string, error) {
	var p string
	err := l.q.QueryRowContext(ctx, `SELECT price FROM security_prices WHERE security_id = ? AND source = ?
		ORDER BY date DESC LIMIT 1`, securityID, PriceSourceConnector).Scan(&p)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return p, err
}
