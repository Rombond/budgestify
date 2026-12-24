package connections

import (
	"context"
	"errors"

	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// A disabled User can neither see nor unlink their banks. Their connections go on feeding joint Accounts, which other
// Members rely on, and nothing personal is read into the ledger any more (ADR 0003, addendum of 2026-12-24).

// setAside splits the bank accounts of a connection: r with those to import, and the external ids of the personal ones a
// disabled User leaves waiting. For any other User r is unchanged.
func setAside(r store.BankConnectionRow) (store.BankConnectionRow, []string) {
	if !r.UserDisabled {
		return r, nil
	}
	var keep []store.BankAccountRow
	var waiting []string
	for _, a := range r.Accounts {
		switch {
		case a.AccountID == "":
		case a.Joint:
			keep = append(keep, a)
		default:
			waiting = append(waiting, a.ExternalID)
		}
	}
	r.Accounts = keep
	return r, waiting
}

// dormant: the connection of a disabled User that feeds no joint Account. The bank is not asked at all; its cursor
// stays, so everything comes if the User is enabled again.
func dormant(r store.BankConnectionRow) bool {
	kept, _ := setAside(r)
	return r.UserDisabled && len(kept.Accounts) == 0
}

// UnlinkAll unlinks every bank of a User, as Delete does for each, telling nothing about them. The caller checks who may
// ask. It goes on after a failure and returns them all.
func (s *Service) UnlinkAll(ctx context.Context, userID string) error {
	rows, err := s.st.BankConnectionsOf(ctx, userID)
	if err != nil {
		return err
	}
	var errs []error
	for _, r := range rows {
		if err := s.Delete(ctx, userID, r.ID); err != nil && !errors.Is(err, ledger.ErrNotFound) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
