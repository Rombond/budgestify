package ledger

import (
	"context"
	"errors"
	"maps"
	"strings"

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
// the new owner's by their stable key or name, the others become uncategorised. What is attached to the Account follows
// too (ADR 0021): actor's bank connection keeps feeding it, the Recurring charges planned on it and the rules that name
// it go to the Household, the lines that settle those charges still do; moving out, the Household's charges stay its own. Refused (ErrAccountMoveBlocked) while the move
// would change Member balances or break a link: Shared lines of another Household or that someone owes for, Personal
// charges, payers, Split rule overrides, lines matched to a Settlement or to a charge that stays behind, charges that
// belong to someone else, another User's bank connection, a rule whose category or charge has no counterpart, lines
// recorded by another Member (moving out), a registered investment Account (moving in: room is personal), Transfers
// that reimburse a Member from a joint Account (ADR 0013). Every moved line and the Account get an audit row.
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

		facts, err := sc.l.AccountMoveFacts(ctx, id, actor, householdID)
		if err != nil {
			return err
		}
		charges, err := sc.l.ChargesOnAccount(ctx, id)
		if err != nil {
			return err
		}
		rules, err := sc.l.RulesOnAccount(ctx, id)
		if err != nil {
			return err
		}
		// every charge on a joint Account is its Household's: actor's own follow it in. Out of it they stay the
		// Household's, planned on a Member's Account
		inPlace := func(c store.RecurringChargeRow) bool {
			return householdID == "" || c.OwnerUserID == "" && c.HouseholdID == householdID
		}
		for _, c := range charges {
			if inPlace(c) {
				continue
			}
			if c.HouseholdID != "" || c.OwnerUserID != actor {
				return moveBlocked(MoveRecurringCharges)
			}
			// the rules that settle it go with it, whether they name the Account or not
			with, err := sc.l.RulesOnCharge(ctx, c.ID)
			if err != nil {
				return err
			}
			for _, r := range with {
				if r.AccountID == id {
					continue // among rules already
				}
				if r.AccountID != "" {
					return moveBlocked(MoveRules)
				}
				rules = append(rules, r)
			}
		}
		switch {
		case householdID != "" && facts.SharedElsewhere > 0:
			return moveBlocked(MoveSharedLines)
		case facts.PersonalCharge > 0:
			return moveBlocked(MovePersonalCharges)
		case facts.OtherMatches > 0:
			return moveBlocked(MoveMatches)
		case facts.Connections > 0:
			return moveBlocked(MoveBankConnection)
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
		byKey, byName := map[string]string{}, map[string]string{}
		for _, c := range dstCats {
			inDst[c.ID] = true
			if c.SeedKey != "" {
				byKey[c.SeedKey] = c.ID
			} else {
				byName[nameKey(c)] = c.ID
			}
		}
		household := householdID
		if household == "" {
			household = before.HouseholdID
		}
		if facts.SharedLines > 0 && householdID != "" {
			// the balances must be known to tell that the move leaves them alone
			if b, err := sc.balances(ctx, household); err != nil {
				return err
			} else if !b.Complete {
				return moveBlocked(MoveSharedLines)
			}
		}
		owed, err := sc.nets(ctx, household)
		if err != nil {
			return err
		}
		mapped := map[string]string{"": ""}
		mapCategory := func(id string) (string, error) {
			if to, done := mapped[id]; done {
				return to, nil
			}
			if inDst[id] {
				mapped[id] = id
				return id, nil
			}
			c, err := sc.l.Category(ctx, id)
			if err != nil {
				return "", notFound(err)
			}
			mapped[id] = byKey[c.SeedKey] // "" when it has no key or no twin
			if c.SeedKey == "" {
				mapped[id] = byName[nameKey(c)]
			}
			return mapped[id], nil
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
		if err := sc.l.RescopeSecurities(ctx, id, row.OwnerUserID, row.HouseholdID, newID); err != nil {
			return err
		}
		if err := s.audit(ctx, sc, "account", id, "update", accountSnap(before), accountSnap(row)); err != nil {
			return err
		}
		if err := s.moveAttached(ctx, sc, charges, rules, inPlace, before, row, mapCategory, now); err != nil {
			return err
		}
		for _, l := range lines {
			after := l
			after.UpdatedAt = now
			if after.CategoryID, err = mapCategory(l.CategoryID); err != nil {
				return err
			}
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
		// what is left that moves a balance is a Shared expense its owner paid from this Account, or a Transfer from a
		// joint Account to a Member's own
		if now, err := sc.nets(ctx, household); err != nil {
			return err
		} else if !maps.Equal(owed, now) {
			if householdID != "" && facts.SharedLines > 0 {
				return moveBlocked(MoveSharedLines)
			}
			return moveBlocked(MoveReimbursements)
		}
		return nil
	})
	if err == nil {
		s.sortQuietly(ctx, actor) // on a joint Account a Transfer with someone's own account is one on its own
	}
	return accountOf(row), err
}

// moveAttached gives the Recurring charges planned on a moved Account and the rules that name it to its new owner (before
// and row are the Account before and after the move).
func (s *Service) moveAttached(ctx context.Context, sc scope, charges []store.RecurringChargeRow, rules []store.RuleRow,
	inPlace func(store.RecurringChargeRow) bool, before, row store.AccountRow, mapCategory func(string) (string, error), now int64) error {
	for _, c := range charges {
		if inPlace(c) {
			continue
		}
		cat, err := mapCategory(c.CategoryID)
		if err != nil {
			return err
		}
		if err := sc.l.SetChargeOwner(ctx, c.ID, row.OwnerUserID, row.HouseholdID, cat, now); err != nil {
			return err
		}
		after := c
		after.OwnerUserID, after.HouseholdID, after.CategoryID, after.UpdatedAt = row.OwnerUserID, row.HouseholdID, cat, now
		if err := s.audit(ctx, sc, "recurring_charge", c.ID, "update", chargeSnap(c), chargeSnap(after)); err != nil {
			return err
		}
	}
	for _, r := range rules {
		if r.OwnerUserID == row.OwnerUserID && r.HouseholdID == row.HouseholdID {
			continue
		}
		cat, err := mapCategory(r.CategoryID)
		if err != nil {
			return err
		}
		if cat == "" || r.ShareHouseholdID != "" || r.OwnerUserID != before.OwnerUserID || r.HouseholdID != before.HouseholdID {
			return moveBlocked(MoveRules)
		}
		if r.ChargeID != "" {
			c, err := sc.l.RecurringCharge(ctx, r.ChargeID)
			if err != nil {
				return notFound(err)
			}
			if c.OwnerUserID != row.OwnerUserID || c.HouseholdID != row.HouseholdID {
				return moveBlocked(MoveRules)
			}
		}
		if err := sc.l.SetRuleOwner(ctx, r.ID, row.OwnerUserID, row.HouseholdID, cat, now); err != nil {
			return err
		}
	}
	return nil
}

// nameKey is what makes two categories without a stable key the same one in two sets.
func nameKey(c store.CategoryRow) string {
	return c.Kind + " " + strings.ToLower(strings.TrimSpace(c.Name))
}
