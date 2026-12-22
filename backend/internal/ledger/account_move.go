package ledger

import (
	"context"
	"errors"
	"maps"

	"github.com/Rombond/budgestify/backend/internal/store"
)

// ErrAccountMoveBlocked: an Account cannot change owner while something ties it to the current one.
var ErrAccountMoveBlocked = errors.New("account move blocked")

// MoveReason says why a move is refused (the API's Error.reason).
type MoveReason string

// Reasons a move is refused.
const (
	MoveSharedLines          MoveReason = "shared_lines"
	MovePersonalCharges      MoveReason = "personal_charges"
	MoveMatches              MoveReason = "matches"
	MoveRecurringCharges     MoveReason = "recurring_charges"
	MoveBankConnection       MoveReason = "bank_connection"
	MoveRules                MoveReason = "rules"
	MoveForeignLines         MoveReason = "foreign_lines"
	MoveInvestmentOperations MoveReason = "investment_operations"
	MoveRegisteredInvestment MoveReason = "registered_investment"
	MoveReimbursements       MoveReason = "reimbursements"
)

// MoveBlockedError is the ErrAccountMoveBlocked of one MoveReason.
type MoveBlockedError struct{ Reason MoveReason }

func (e *MoveBlockedError) Error() string { return "account move blocked: " + string(e.Reason) }

// Is makes errors.Is(err, ErrAccountMoveBlocked) true.
func (e *MoveBlockedError) Is(target error) bool { return target == ErrAccountMoveBlocked }

func moveBlocked(r MoveReason) error { return &MoveBlockedError{Reason: r} }

// MoveAccount moves a personal Account of actor into a Household they administer (householdID), or a joint
// Account back to actor's own (householdID ""; actor must administer its Household).
//
// Every line of the Account follows it (ADR 0004): into a Household they become Shared and visible to every
// Member, back out they become actor's private lines and the other Members lose them. Categories are matched to
// the new owner's by their stable key, the others become uncategorised. Refused (ErrAccountMoveBlocked) while the
// move would change Member balances or break a link: Shared lines on a personal Account, Personal charges,
// payers, Split rule overrides, lines matched to a Due item or a Settlement, planned Recurring charges, a bank
// connection mapped to it, lines recorded by another Member (moving out), a registered investment Account (moving
// in: room is personal), Transfers that reimburse a Member from a joint Account (ADR 0013). Every moved line and the Account get an audit row.
func (s *Service) MoveAccount(ctx context.Context, actor, id, householdID string) (Account, error) {
	var row store.AccountRow
	err := s.write(ctx, actor, func(sc scope) error {
		before, err := sc.account(ctx, id, false)
		if err != nil {
			return err
		}
		switch {
		case householdID == "" && before.HouseholdID == "":
			return conflict("the account is already personal")
		case householdID == "":
			if err := sc.admin(before.HouseholdID); err != nil {
				return err
			}
		case before.HouseholdID != "":
			return conflict("a joint account goes back to personal first")
		default: // personal, so the actor's own
			if err := sc.admin(householdID); err != nil {
				return err
			}
			switch InvestmentSubtype(before.InvestmentSubtype) {
			case TFSA, RRSP, FHSA:
				return moveBlocked(MoveRegisteredInvestment)
			}
		}

		facts, err := sc.l.AccountMoveFacts(ctx, id, actor)
		if err != nil {
			return err
		}
		switch {
		case householdID != "" && facts.SharedLines > 0:
			return moveBlocked(MoveSharedLines)
		case facts.PersonalCharge > 0:
			return moveBlocked(MovePersonalCharges)
		case facts.Matches > 0:
			return moveBlocked(MoveMatches)
		case facts.Charges > 0:
			return moveBlocked(MoveRecurringCharges)
		case facts.Connections > 0:
			return moveBlocked(MoveBankConnection)
		case facts.Rules > 0:
			return moveBlocked(MoveRules)
		case householdID == "" && facts.ForeignLines > 0:
			return moveBlocked(MoveForeignLines)
		case householdID == "" && facts.ForeignOps > 0:
			return moveBlocked(MoveInvestmentOperations)
		}

		lines, err := sc.l.AccountLines(ctx, id)
		if err != nil {
			return err
		}

		// a line keeps its category when it is already in the destination's tree (a line on a personal Account
		// recorded in a Household's context uses that Household's), else it follows by stable key
		dstCats, err := sc.l.Categories(ctx, householdID, actor)
		if err != nil {
			return err
		}
		inDst := map[string]bool{}
		byKey := map[string]string{}
		for _, c := range dstCats {
			inDst[c.ID] = true
			if c.SeedKey != "" {
				byKey[c.SeedKey] = c.ID
			}
		}
		household := householdID
		if household == "" {
			household = before.HouseholdID
		}
		owed, err := sc.nets(ctx, household)
		if err != nil {
			return err
		}
		mapped := map[string]string{}
		for _, l := range lines {
			if l.CategoryID == "" {
				continue
			}
			if _, done := mapped[l.CategoryID]; done {
				continue
			}
			if inDst[l.CategoryID] {
				mapped[l.CategoryID] = l.CategoryID
				continue
			}
			c, err := sc.l.Category(ctx, l.CategoryID)
			if err != nil {
				return notFound(err)
			}
			mapped[l.CategoryID] = byKey[c.SeedKey] // "" when it has no key or no twin
		}

		now := s.now().Unix()
		row = before
		row.OwnerUserID, row.HouseholdID, row.UpdatedAt = actor, "", now
		if householdID != "" {
			row.OwnerUserID, row.HouseholdID = "", householdID
		}
		if err := sc.l.SetAccountOwner(ctx, id, row.OwnerUserID, row.HouseholdID, now); err != nil {
			return err
		}
		if err := s.audit(ctx, sc, "account", id, "update", accountSnap(before), accountSnap(row)); err != nil {
			return err
		}
		for _, l := range lines {
			after := l
			after.UpdatedAt = now
			after.CategoryID = mapped[l.CategoryID]
			if after.CategoryID == "" {
				after.CategorySource = ""
			}
			if householdID != "" {
				after.HouseholdID, after.OwnerUserID = householdID, ""
			} else {
				after.HouseholdID, after.OwnerUserID = "", actor
			}
			if err := sc.l.UpdateTransaction(ctx, after); err != nil {
				return err
			}
			if l.DeletedAt != 0 {
				// a deleted line cannot have blocked the move: drop what tied it to the old owner
				after.ChargedUserID = ""
				if err := sc.l.ClearTransactionLinks(ctx, l.ID); err != nil {
					return err
				}
			}
			if err := s.audit(ctx, sc, "transaction", l.ID, "update", lineSnap(l), lineSnap(after)); err != nil {
				return err
			}
		}
		// what is left that moves a balance is a Transfer from a joint Account to a Member's own
		if now, err := sc.nets(ctx, household); err != nil {
			return err
		} else if !maps.Equal(owed, now) {
			return moveBlocked(MoveReimbursements)
		}
		return nil
	})
	return accountOf(row), err
}
