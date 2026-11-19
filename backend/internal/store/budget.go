package store

import "context"

// CapRow is a row of caps: the monthly Cap of one category. Exactly one of HouseholdID and OwnerUserID is set,
// as on its category.
type CapRow struct {
	CategoryID, HouseholdID, OwnerUserID string
	AmountMinor                          int64
	Currency, UpdatedBy                  string
	CreatedAt, UpdatedAt                 int64
}

const capCols = `category_id, COALESCE(household_id, ''), COALESCE(owner_user_id, ''), amount_minor, currency,
	COALESCE(updated_by, ''), created_at, updated_at`

func scanCap(row interface{ Scan(...any) error }) (CapRow, error) {
	var c CapRow
	err := row.Scan(&c.CategoryID, &c.HouseholdID, &c.OwnerUserID, &c.AmountMinor, &c.Currency, &c.UpdatedBy,
		&c.CreatedAt, &c.UpdatedAt)
	return c, one(err)
}

// Cap reads the Cap of a category (ErrNotFound when none).
func (l Ledger) Cap(ctx context.Context, categoryID string) (CapRow, error) {
	return scanCap(l.q.QueryRowContext(ctx, `SELECT `+capCols+` FROM caps WHERE category_id = ?`, categoryID))
}

// Caps lists the Caps of a Household (householdID) or of a User's personal categories (ownerUserID), by
// category id.
func (l Ledger) Caps(ctx context.Context, householdID, ownerUserID string) ([]CapRow, error) {
	q, arg := `SELECT `+capCols+` FROM caps WHERE household_id = ? ORDER BY category_id`, householdID
	if householdID == "" {
		q, arg = `SELECT `+capCols+` FROM caps WHERE owner_user_id = ? ORDER BY category_id`, ownerUserID
	}
	rows, err := l.q.QueryContext(ctx, q, arg)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []CapRow
	for rows.Next() {
		c, err := scanCap(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// PutCap inserts or replaces the Cap of a category (CreatedAt kept on replace).
func (l Ledger) PutCap(ctx context.Context, c CapRow) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO caps (category_id, household_id, owner_user_id, amount_minor, currency,
		updated_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (category_id) DO UPDATE SET
		amount_minor = excluded.amount_minor, currency = excluded.currency, updated_by = excluded.updated_by,
		updated_at = excluded.updated_at`, c.CategoryID, nullable(c.HouseholdID), nullable(c.OwnerUserID),
		c.AmountMinor, c.Currency, nullable(c.UpdatedBy), c.CreatedAt, c.UpdatedAt)
	return err
}

// DeleteCap removes the Cap of a category (ErrNotFound when none).
func (l Ledger) DeleteCap(ctx context.Context, categoryID string) error {
	return affected(l.q.ExecContext(ctx, `DELETE FROM caps WHERE category_id = ?`, categoryID))
}

// ScenarioRow is a row of scenarios. Exactly one of HouseholdID and OwnerUserID is set; Overrides is JSON.
type ScenarioRow struct {
	ID, HouseholdID, OwnerUserID, Name, Overrides, CreatedBy string
	CreatedAt, UpdatedAt, DeletedAt                          int64
}

const scenarioCols = `id, COALESCE(household_id, ''), COALESCE(owner_user_id, ''), name, overrides_json,
	COALESCE(created_by, ''), created_at, updated_at, COALESCE(deleted_at, 0)`

func scanScenario(row interface{ Scan(...any) error }) (ScenarioRow, error) {
	var s ScenarioRow
	err := row.Scan(&s.ID, &s.HouseholdID, &s.OwnerUserID, &s.Name, &s.Overrides, &s.CreatedBy, &s.CreatedAt,
		&s.UpdatedAt, &s.DeletedAt)
	return s, one(err)
}

func (l Ledger) InsertScenario(ctx context.Context, s ScenarioRow) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO scenarios (id, household_id, owner_user_id, name, overrides_json,
		created_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, s.ID, nullable(s.HouseholdID),
		nullable(s.OwnerUserID), s.Name, s.Overrides, nullable(s.CreatedBy), s.CreatedAt, s.UpdatedAt)
	return err
}

// UpdateScenario writes the name, overrides, updated and deleted stamps.
func (l Ledger) UpdateScenario(ctx context.Context, s ScenarioRow) error {
	return affected(l.q.ExecContext(ctx, `UPDATE scenarios SET name = ?, overrides_json = ?, updated_at = ?,
		deleted_at = ? WHERE id = ?`, s.Name, s.Overrides, s.UpdatedAt, nullableInt(s.DeletedAt), s.ID))
}

// Scenario reads a Scenario, deleted or not.
func (l Ledger) Scenario(ctx context.Context, id string) (ScenarioRow, error) {
	return scanScenario(l.q.QueryRowContext(ctx, `SELECT `+scenarioCols+` FROM scenarios WHERE id = ?`, id))
}

// Scenarios lists the non-deleted Scenarios of a Household (householdID) or a User's personal ones
// (ownerUserID), by name then id.
func (l Ledger) Scenarios(ctx context.Context, householdID, ownerUserID string) ([]ScenarioRow, error) {
	q, arg := `SELECT `+scenarioCols+` FROM scenarios WHERE household_id = ? AND deleted_at IS NULL ORDER BY name, id`, householdID
	if householdID == "" {
		q, arg = `SELECT `+scenarioCols+` FROM scenarios WHERE owner_user_id = ? AND deleted_at IS NULL ORDER BY name, id`, ownerUserID
	}
	rows, err := l.q.QueryContext(ctx, q, arg)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []ScenarioRow
	for rows.Next() {
		s, err := scanScenario(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// DueItemsSettledBetween lists the stored matches of the charges matching f whose Transaction is dated within
// [from, to] (inclusive), in one query.
func (l Ledger) DueItemsSettledBetween(ctx context.Context, f ChargeFilter, from, to string) ([]DueItemRow, error) {
	where, args := f.where()
	args = append(args, from, to)
	return l.queryDue(ctx, `SELECT `+dueCols+dueFrom+` JOIN recurring_charges c ON c.id = d.charge_id WHERE `+where+
		` AND t.date >= ? AND t.date <= ? ORDER BY d.charge_id, d.date`, args...)
}

// CountScenarios counts every Scenario of a Household (householdID) or a User's personal ones (ownerUserID):
// live, and live plus deleted.
func (l Ledger) CountScenarios(ctx context.Context, householdID, ownerUserID string) (live, total int, err error) {
	q, arg := `SELECT COALESCE(SUM(CASE WHEN deleted_at IS NULL THEN 1 ELSE 0 END), 0), count(*) FROM scenarios WHERE household_id = ?`, householdID
	if householdID == "" {
		q, arg = `SELECT COALESCE(SUM(CASE WHEN deleted_at IS NULL THEN 1 ELSE 0 END), 0), count(*) FROM scenarios WHERE owner_user_id = ?`, ownerUserID
	}
	err = l.q.QueryRowContext(ctx, q, arg).Scan(&live, &total)
	return live, total, err
}
