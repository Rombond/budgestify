package store

import (
	"context"
	"errors"
)

// AutoApply modes of categorisation_settings.
const (
	AutoApplyOff  = "off"
	AutoApplyHigh = "high"
	AutoApplyAll  = "all"
)

// AutoApply is the auto-apply mode of one owner (a Household when householdID is set, else the User): all when
// nothing was ever set.
func (l Ledger) AutoApply(ctx context.Context, ownerUserID, householdID string) (string, error) {
	q, arg := `owner_user_id = ?`, ownerUserID
	if householdID != "" {
		q, arg = `household_id = ?`, householdID
	}
	var mode string
	err := l.q.QueryRowContext(ctx, `SELECT auto_apply FROM categorisation_settings WHERE `+q, arg).Scan(&mode)
	if err = one(err); errors.Is(err, ErrNotFound) {
		return AutoApplyAll, nil
	}
	return mode, err
}

// SetAutoApply stores the mode of one owner.
func (l Ledger) SetAutoApply(ctx context.Context, id, ownerUserID, householdID, mode, byUserID string, now int64) error {
	q, arg := `owner_user_id = ?`, ownerUserID
	if householdID != "" {
		q, arg, ownerUserID = `household_id = ?`, householdID, ""
	}
	res, err := l.q.ExecContext(ctx, `UPDATE categorisation_settings SET auto_apply = ?, updated_at = ?, updated_by = ? WHERE `+q, mode, now, byUserID, arg)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	_, err = l.q.ExecContext(ctx, `INSERT INTO categorisation_settings (id, household_id, owner_user_id, auto_apply, updated_at, updated_by)
		VALUES (?, ?, ?, ?, ?, ?)`, id, nullable(householdID), nullable(ownerUserID), mode, now, byUserID)
	return err
}
