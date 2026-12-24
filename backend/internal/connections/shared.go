package connections

import (
	"context"
	"log/slog"

	"github.com/Rombond/budgestify/backend/internal/store"
)

// A joint bank account shows in the bank login of each of its holders. Once one of them feeds a joint Account from it,
// the others' connections must not bring the same lines again (ADR 0021).

// RecogniseShared looks for the joint bank accounts among all of a User's connections, when they have just joined a
// Household: see recogniseShared. Failures are logged; the periodic sync tries again.
func (s *Service) RecogniseShared(ctx context.Context, user string) {
	rows, err := s.st.BankConnectionsOf(ctx, user)
	if err != nil {
		slog.Warn("recognise shared bank accounts", "err", err)
		return
	}
	for _, r := range rows {
		s.recogniseLocked(ctx, r)
	}
	// they now see the Household's Accounts: their Transfers with them can be told
	if _, err := s.led.Sort(ctx, user); err != nil {
		slog.Warn("automatic sorting", "err", err)
	}
}

// recogniseLocked is recogniseShared for a connection that is not syncing (one that is does it itself).
func (s *Service) recogniseLocked(ctx context.Context, r store.BankConnectionRow) {
	if !s.lock(r.ID) {
		return
	}
	defer s.unlock(r.ID)
	if err := s.recogniseShared(ctx, r); err != nil && ctx.Err() == nil {
		slog.Warn("recognise shared bank accounts", "connection", r.ID, "err", err)
	}
}

// recogniseShared leaves out of a connection the bank accounts another Member's connection already feeds into a joint
// Account of a Household its User belongs to. One not decided yet is ignored. One that already feeds a personal Account
// of the User is too, and that Account goes, when its lines prove it is the same bank account
// (ledger.AbsorbAccount); otherwise nothing changes.
func (s *Service) recogniseShared(ctx context.Context, r store.BankConnectionRow) error {
	if r.UserDisabled {
		return nil // nothing of theirs is moved or removed while they cannot see it
	}
	twins, err := s.st.LedgerRead().SharedTwins(ctx, r.ID)
	if err != nil || len(twins) == 0 {
		return err
	}
	for _, t := range twins {
		if t.Ignored {
			continue
		}
		ignore := func(l store.Ledger) error {
			return l.MapBankAccounts(ctx, r.ID, []store.BankAccountRow{{ExternalID: t.ExternalID, Ignored: true}}, s.now().Unix())
		}
		if t.MappedTo == "" {
			if err := s.st.LedgerWrite(ctx, ignore); err != nil {
				return err
			}
			continue
		}
		gone, err := s.led.AbsorbAccount(ctx, r.UserID, t.MappedTo, t.AccountID, ignore)
		if err != nil {
			return err
		}
		if gone {
			slog.Info("personal account replaced by the joint one", "connection", r.ID)
		}
	}
	return nil
}

// withTwins fills the SharedAccountID of a connection's bank accounts.
func (s *Service) withTwins(ctx context.Context, c Connection) (Connection, error) {
	twins, err := s.st.LedgerRead().SharedTwins(ctx, c.ID)
	if err != nil {
		return c, err
	}
	for _, t := range twins {
		for i := range c.Accounts {
			if c.Accounts[i].ExternalID == t.ExternalID {
				c.Accounts[i].SharedAccountID = t.AccountID
			}
		}
	}
	return c, nil
}
