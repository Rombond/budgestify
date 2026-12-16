package store

import "context"

// RunRow is a row of categorisation_runs. HouseholdID "" is a run over the actor's personal set (or over every
// set they see); UndoneAt 0 means not undone.
type RunRow struct {
	ID, ActorID, HouseholdID, Mode, Kind string
	CreatedAt, UndoneAt                  int64
	Categorised, Settled, Skipped        int
}

// RunLineRow is what a run did to one line. Stamp is the line's updated_at right after the run wrote it.
type RunLineRow struct {
	RunID, TransactionID           string
	BeforeCategoryID, BeforeSource string
	AfterCategoryID, AfterSource   string
	Stamp                          int64
	SettledChargeID, SettledDate   string
	BeforeSharing                  string // how the run found a line it shared or made private, "" otherwise
}

// RunsKept and RunsKeptSeconds bound the runs kept per actor: the newest 50, none older than 90 days.
const (
	RunsKept        = 50
	RunsKeptSeconds = 90 * 24 * 3600
)

func (l Ledger) InsertRun(ctx context.Context, r RunRow) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO categorisation_runs (id, actor_id, household_id, mode, kind, created_at, categorised,
		settled, skipped) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, r.ID, r.ActorID, nullable(r.HouseholdID), r.Mode, r.Kind, r.CreatedAt,
		r.Categorised, r.Settled, r.Skipped)
	return err
}

// SetRunCounts stores a run's running totals.
func (l Ledger) SetRunCounts(ctx context.Context, id string, categorised, settled, skipped int) error {
	return affected(l.q.ExecContext(ctx, `UPDATE categorisation_runs SET categorised = ?, settled = ?, skipped = ? WHERE id = ?`,
		categorised, settled, skipped, id))
}

func (l Ledger) MarkRunUndone(ctx context.Context, id string, at int64) error {
	return affected(l.q.ExecContext(ctx, `UPDATE categorisation_runs SET undone_at = ? WHERE id = ?`, at, id))
}

func (l Ledger) InsertRunLine(ctx context.Context, r RunLineRow) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO categorisation_run_lines (run_id, transaction_id, before_category_id,
		before_source, after_category_id, after_source, stamp, settled_charge_id, settled_date,
		before_sharing) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, r.RunID, r.TransactionID, nullable(r.BeforeCategoryID), nullable(r.BeforeSource),
		r.AfterCategoryID, r.AfterSource, r.Stamp, nullable(r.SettledChargeID), nullable(r.SettledDate), nullable(r.BeforeSharing))
	return err
}

const runCols = `id, actor_id, COALESCE(household_id, ''), mode, kind, created_at, COALESCE(undone_at, 0), categorised, settled, skipped`

func scanRun(row interface{ Scan(...any) error }) (RunRow, error) {
	var r RunRow
	err := row.Scan(&r.ID, &r.ActorID, &r.HouseholdID, &r.Mode, &r.Kind, &r.CreatedAt, &r.UndoneAt, &r.Categorised, &r.Settled, &r.Skipped)
	return r, one(err)
}

func (l Ledger) Run(ctx context.Context, id string) (RunRow, error) {
	return scanRun(l.q.QueryRowContext(ctx, `SELECT `+runCols+` FROM categorisation_runs WHERE id = ?`, id))
}

// RunsOf lists an actor's runs made at or after since (unix seconds), newest first.
func (l Ledger) RunsOf(ctx context.Context, actorID string, since int64, limit int) ([]RunRow, error) {
	rows, err := l.q.QueryContext(ctx, `SELECT `+runCols+` FROM categorisation_runs WHERE actor_id = ? AND created_at >= ?
		ORDER BY created_at DESC, id DESC LIMIT ?`, actorID, since, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []RunRow
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RunLines reads up to limit lines of a run after the transaction id afterID, in id order.
func (l Ledger) RunLines(ctx context.Context, runID, afterID string, limit int) ([]RunLineRow, error) {
	rows, err := l.q.QueryContext(ctx, `SELECT run_id, transaction_id, COALESCE(before_category_id, ''), COALESCE(before_source, ''),
		after_category_id, after_source, stamp, COALESCE(settled_charge_id, ''), COALESCE(settled_date, ''), COALESCE(before_sharing, '')
		FROM categorisation_run_lines WHERE run_id = ? AND transaction_id > ? ORDER BY transaction_id LIMIT ?`, runID, afterID, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []RunLineRow
	for rows.Next() {
		var r RunLineRow
		if err := rows.Scan(&r.RunID, &r.TransactionID, &r.BeforeCategoryID, &r.BeforeSource, &r.AfterCategoryID, &r.AfterSource,
			&r.Stamp, &r.SettledChargeID, &r.SettledDate, &r.BeforeSharing); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// PruneRuns deletes an actor's runs beyond the newest RunsKept or older than cutoff (unix seconds); their lines
// go with them.
func (l Ledger) PruneRuns(ctx context.Context, actorID string, cutoff int64) error {
	if _, err := l.q.ExecContext(ctx, `DELETE FROM categorisation_runs WHERE actor_id = ? AND created_at < ?`, actorID, cutoff); err != nil {
		return err
	}
	rows, err := l.q.QueryContext(ctx, `SELECT id FROM categorisation_runs WHERE actor_id = ?
		ORDER BY created_at DESC, id DESC LIMIT 1000 OFFSET ?`, actorID, RunsKept)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := l.q.ExecContext(ctx, `DELETE FROM categorisation_runs WHERE id = ?`, id); err != nil {
			return err
		}
	}
	return rows.Err()
}
