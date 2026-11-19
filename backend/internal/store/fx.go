package store

import "context"

// FXRateRow is a row of fx_rate: Rate units of To per one From on Date ("YYYY-MM-DD"), as published by Source.
type FXRateRow struct {
	Date, From, To, Rate, Source string
}

// HouseholdFXRow is a row of household_fx_rate: a forced rate of a Household.
type HouseholdFXRow struct {
	HouseholdID, From, To, Rate, UpdatedBy string
	UpdatedAt                              int64
}

// FXRateOnOrBefore is the rate of from→to on the latest date in [notBefore, onOrBefore] (ErrNotFound when none).
func (l Ledger) FXRateOnOrBefore(ctx context.Context, from, to, onOrBefore, notBefore string) (FXRateRow, error) {
	var r FXRateRow
	err := l.q.QueryRowContext(ctx, `SELECT date, from_currency, to_currency, rate, source FROM fx_rate
		WHERE from_currency = ? AND to_currency = ? AND date <= ? AND date >= ? ORDER BY date DESC LIMIT 1`,
		from, to, onOrBefore, notBefore).Scan(&r.Date, &r.From, &r.To, &r.Rate, &r.Source)
	return r, one(err)
}

// HouseholdFXRate is the forced rate of from→to of a Household (ErrNotFound when none).
func (l Ledger) HouseholdFXRate(ctx context.Context, householdID, from, to string) (HouseholdFXRow, error) {
	var r HouseholdFXRow
	err := l.q.QueryRowContext(ctx, `SELECT household_id, from_currency, to_currency, rate, COALESCE(updated_by, ''),
		updated_at FROM household_fx_rate WHERE household_id = ? AND from_currency = ? AND to_currency = ?`,
		householdID, from, to).Scan(&r.HouseholdID, &r.From, &r.To, &r.Rate, &r.UpdatedBy, &r.UpdatedAt)
	return r, one(err)
}

// HouseholdFXRates lists the forced rates of a Household, by currencies.
func (l Ledger) HouseholdFXRates(ctx context.Context, householdID string) ([]HouseholdFXRow, error) {
	rows, err := l.q.QueryContext(ctx, `SELECT household_id, from_currency, to_currency, rate, COALESCE(updated_by, ''),
		updated_at FROM household_fx_rate WHERE household_id = ? ORDER BY from_currency, to_currency`, householdID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []HouseholdFXRow
	for rows.Next() {
		var r HouseholdFXRow
		if err := rows.Scan(&r.HouseholdID, &r.From, &r.To, &r.Rate, &r.UpdatedBy, &r.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// PutHouseholdFXRate inserts or replaces a forced rate.
func (l Ledger) PutHouseholdFXRate(ctx context.Context, r HouseholdFXRow) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO household_fx_rate (household_id, from_currency, to_currency, rate,
		updated_by, updated_at) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (household_id, from_currency, to_currency)
		DO UPDATE SET rate = excluded.rate, updated_by = excluded.updated_by, updated_at = excluded.updated_at`,
		r.HouseholdID, r.From, r.To, r.Rate, nullable(r.UpdatedBy), r.UpdatedAt)
	return err
}

// DeleteHouseholdFXRate removes a forced rate (ErrNotFound when none).
func (l Ledger) DeleteHouseholdFXRate(ctx context.Context, householdID, from, to string) error {
	return affected(l.q.ExecContext(ctx, `DELETE FROM household_fx_rate WHERE household_id = ? AND from_currency = ?
		AND to_currency = ?`, householdID, from, to))
}

// DeleteHouseholdFXRates removes every forced rate of a Household.
func (l Ledger) DeleteHouseholdFXRates(ctx context.Context, householdID string) error {
	_, err := l.q.ExecContext(ctx, `DELETE FROM household_fx_rate WHERE household_id = ?`, householdID)
	return err
}

// HouseholdCurrencies lists the currencies of a Household's joint Accounts, Shared lines and Recurring charges.
func (l Ledger) HouseholdCurrencies(ctx context.Context, householdID string) ([]string, error) {
	rows, err := l.q.QueryContext(ctx, `SELECT currency FROM accounts WHERE household_id = ? AND deleted_at IS NULL
		UNION SELECT currency FROM transactions WHERE household_id = ? AND deleted_at IS NULL
		UNION SELECT currency FROM recurring_charges WHERE household_id = ? ORDER BY 1`, householdID, householdID, householdID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// fxChunk is how many rates one transaction stores (the first backfill holds tens of thousands).
const fxChunk = 5000

// PutFXRates stores automatic rates, fxChunk per transaction; a rate already stored for a date and pair is replaced.
func (s *Store) PutFXRates(ctx context.Context, rows []FXRateRow) error {
	for len(rows) > 0 {
		n := min(fxChunk, len(rows))
		if err := s.putFXRates(ctx, rows[:n]); err != nil {
			return err
		}
		rows = rows[n:]
	}
	return nil
}

func (s *Store) putFXRates(ctx context.Context, rows []FXRateRow) error {
	return s.LedgerWrite(ctx, func(l Ledger) error {
		for _, r := range rows {
			if _, err := l.q.ExecContext(ctx, `INSERT INTO fx_rate (date, from_currency, to_currency, rate, source)
				VALUES (?, ?, ?, ?, ?) ON CONFLICT (date, from_currency, to_currency) DO UPDATE SET
				rate = excluded.rate, source = excluded.source`, r.Date, r.From, r.To, r.Rate, r.Source); err != nil {
				return err
			}
		}
		return nil
	})
}

// LatestFXDate is the latest date stored for a source ("" when none).
func (s *Store) LatestFXDate(ctx context.Context, source string) (string, error) {
	var d *string
	if err := s.read.QueryRowContext(ctx, `SELECT MAX(date) FROM fx_rate WHERE source = ?`, source).Scan(&d); err != nil {
		return "", err
	}
	if d == nil {
		return "", nil
	}
	return *d, nil
}
