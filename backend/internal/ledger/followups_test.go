package ledger_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/money"
)

func ptrTo(s string) *string { return &s }

func (f *fixture) invitations(user string) []ledger.HouseholdInvitation {
	f.t.Helper()
	return must[[]ledger.HouseholdInvitation](f.t)(f.l.HouseholdInvitations(ctx, user))
}

func TestAHouseholdInvitationExpires(t *testing.T) {
	f := newFixture(t)
	h := must[ledger.Household](t)(f.l.CreateHousehold(ctx, "ann", ledger.HouseholdInput{Name: "Home", ReferenceCurrency: "EUR"}))
	if err := f.l.InviteMember(ctx, "ann", h.ID, "bob", ledger.RoleMember, ""); err != nil {
		t.Fatal(err)
	}
	inv := f.invitations("bob")
	if len(inv) != 1 || !inv[0].ExpiresAt.Equal(f.now.Add(7*24*time.Hour)) {
		t.Fatalf("invitations = %+v, want one expiring in 7 days", inv)
	}
	f.now = f.now.Add(7*24*time.Hour + time.Second)
	if got := f.invitations("bob"); len(got) != 0 {
		t.Errorf("expired invitation still listed: %+v", got)
	}
	if _, err := f.l.AcceptHouseholdInvitation(ctx, "bob", inv[0].ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("accepting an expired invitation: %v, want ErrNotFound", err)
	}
	// an expired invitation does not block a new one
	if err := f.l.InviteMember(ctx, "ann", h.ID, "bob", ledger.RoleMember, ""); err != nil {
		t.Fatal(err)
	}
	if got := f.invitations("bob"); len(got) != 1 || got[0].ID == inv[0].ID {
		t.Errorf("re-invite after expiry = %+v", got)
	}
}

func TestHouseholdAdminsListAndRevokeTheirHouseholdsInvitations(t *testing.T) {
	f := newFixture(t)
	h := f.household() // bob is a plain Member
	for _, login := range []string{"CID", "ghost"} {
		if err := f.l.InviteMember(ctx, "ann", h.ID, login, ledger.RoleAdmin, ""); err != nil {
			t.Fatal(err)
		}
	}
	// an unknown login is listed exactly like a known one: the list is no login oracle
	sent := must[[]ledger.HouseholdInvitation](t)(f.l.SentInvitations(ctx, "ann", h.ID))
	if len(sent) != 2 || sent[0].InviteeLogin != "CID" || sent[1].InviteeLogin != "ghost" || sent[0].Role != ledger.RoleAdmin || sent[0].InvitedByName != "ann" {
		t.Fatalf("sent = %+v", sent)
	}
	if err := f.l.InviteMember(ctx, "ann", h.ID, "Ghost", ledger.RoleAdmin, ""); err != nil {
		t.Fatal(err)
	}
	if got := must[[]ledger.HouseholdInvitation](t)(f.l.SentInvitations(ctx, "ann", h.ID)); len(got) != 2 {
		t.Errorf("re-inviting a live unknown login added a row: %+v", got)
	}
	if err := f.l.RevokeHouseholdInvitation(ctx, "ann", h.ID, sent[1].ID); err != nil {
		t.Errorf("revoking an unknown login's invitation: %v", err)
	}
	if _, err := f.l.SentInvitations(ctx, "bob", h.ID); !errors.Is(err, ledger.ErrForbidden) {
		t.Errorf("plain member listing: %v, want ErrForbidden", err)
	}
	if _, err := f.l.SentInvitations(ctx, "cid", h.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("non-member listing: %v, want ErrNotFound", err)
	}
	if err := f.l.RevokeHouseholdInvitation(ctx, "bob", h.ID, sent[0].ID); !errors.Is(err, ledger.ErrForbidden) {
		t.Errorf("plain member revoking: %v, want ErrForbidden", err)
	}
	other := must[ledger.Household](t)(f.l.CreateHousehold(ctx, "ann", ledger.HouseholdInput{Name: "Trip", ReferenceCurrency: "EUR"}))
	if err := f.l.RevokeHouseholdInvitation(ctx, "ann", other.ID, sent[0].ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("revoking through another household: %v, want ErrNotFound", err)
	}
	if err := f.l.RevokeHouseholdInvitation(ctx, "ann", h.ID, sent[0].ID); err != nil {
		t.Fatal(err)
	}
	if got := f.invitations("cid"); len(got) != 0 {
		t.Errorf("revoked invitation still listed for cid: %+v", got)
	}
	if _, err := f.l.AcceptHouseholdInvitation(ctx, "cid", sent[0].ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("accepting a revoked invitation: %v, want ErrNotFound", err)
	}
	if err := f.l.RevokeHouseholdInvitation(ctx, "ann", h.ID, sent[0].ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("revoking twice: %v, want ErrNotFound", err)
	}
}

func TestAcceptingNeedsTheInviterToStillBeAnAdmin(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	must[ledger.Member](t)(f.l.SetMemberRole(ctx, "ann", h.ID, "bob", ledger.RoleAdmin))
	if err := f.l.InviteMember(ctx, "bob", h.ID, "cid", ledger.RoleAdmin, ""); err != nil {
		t.Fatal(err)
	}
	inv := f.invitations("cid")
	must[ledger.Member](t)(f.l.SetMemberRole(ctx, "ann", h.ID, "bob", ledger.RoleMember))
	if got := f.invitations("cid"); len(got) != 0 {
		t.Errorf("invitation from a demoted admin still listed: %+v", got)
	}
	if _, err := f.l.AcceptHouseholdInvitation(ctx, "cid", inv[0].ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("accepting after the inviter lost the admin role: %v, want ErrNotFound", err)
	}
	if _, err := f.l.Members(ctx, "cid", h.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("cid became a member: %v", err)
	}
	// demoting revoked bob's invitation: re-promoting him does not revive it
	if err := f.l.InviteMember(ctx, "ann", h.ID, "cid", ledger.RoleMember, ""); err != nil {
		t.Fatal(err)
	}
	must[ledger.Member](t)(f.l.SetMemberRole(ctx, "ann", h.ID, "bob", ledger.RoleAdmin))
	if got := f.invitations("cid"); len(got) != 1 || got[0].InvitedByName != "ann" {
		t.Errorf("after re-promoting bob cid has %+v, want only ann's invitation", got)
	}
}

func TestAMemberWhoLeavesTakesTheirInvitationsAlong(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	must[ledger.Member](t)(f.l.SetMemberRole(ctx, "ann", h.ID, "bob", ledger.RoleAdmin))
	if err := f.l.InviteMember(ctx, "bob", h.ID, "cid", ledger.RoleMember, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.l.RemoveMember(ctx, "ann", h.ID, "bob"); err != nil {
		t.Fatal(err)
	}
	if err := f.l.InviteMember(ctx, "ann", h.ID, "bob", ledger.RoleAdmin, ""); err != nil {
		t.Fatal(err)
	}
	must[ledger.Household](t)(f.l.AcceptHouseholdInvitation(ctx, "bob", f.invitations("bob")[0].ID))
	if got := f.invitations("cid"); len(got) != 0 {
		t.Errorf("bob's invitation came back with him: %+v", got)
	}
}

func TestInvitingIsRateLimitedPerAdmin(t *testing.T) {
	f := newFixture(t)
	h := must[ledger.Household](t)(f.l.CreateHousehold(ctx, "ann", ledger.HouseholdInput{Name: "Home", ReferenceCurrency: "EUR"}))
	for i := range 20 { // unknown logins count as much as real ones
		if err := f.l.InviteMember(ctx, "ann", h.ID, fmt.Sprintf("ghost%d", i), ledger.RoleMember, ""); err != nil {
			t.Fatalf("invite %d: %v", i, err)
		}
	}
	if err := f.l.InviteMember(ctx, "ann", h.ID, "bob", ledger.RoleMember, ""); !errors.Is(err, ledger.ErrRateLimited) {
		t.Errorf("21st invite in an hour: %v, want ErrRateLimited", err)
	}
	if got := f.invitations("bob"); len(got) != 0 {
		t.Errorf("a rate-limited invite was sent: %+v", got)
	}
	cidHome := must[ledger.Household](t)(f.l.CreateHousehold(ctx, "cid", ledger.HouseholdInput{Name: "Cid", ReferenceCurrency: "EUR"}))
	if err := f.l.InviteMember(ctx, "cid", cidHome.ID, "bob", ledger.RoleMember, ""); err != nil {
		t.Errorf("another admin is not limited: %v", err)
	}
	f.now = f.now.Add(time.Hour + time.Second)
	if err := f.l.InviteMember(ctx, "ann", h.ID, "bob", ledger.RoleMember, ""); err != nil {
		t.Errorf("after the window: %v", err)
	}
}

func TestReInvitesAreUndeliveredAfterFiveDeclines(t *testing.T) {
	f := newFixture(t)
	h := must[ledger.Household](t)(f.l.CreateHousehold(ctx, "ann", ledger.HouseholdInput{Name: "Home", ReferenceCurrency: "EUR"}))
	for i := range 5 {
		if err := f.l.InviteMember(ctx, "ann", h.ID, "bob", ledger.RoleMember, ""); err != nil {
			t.Fatal(err)
		}
		inv := f.invitations("bob")
		if len(inv) != 1 {
			t.Fatalf("round %d: invitations = %+v", i, inv)
		}
		if got := must[[]ledger.HouseholdInvitation](t)(f.l.SentInvitations(ctx, "ann", h.ID)); len(got) != 1 || got[0].Undelivered {
			t.Fatalf("round %d: admins' list = %+v, want one delivered row", i, got)
		}
		if err := f.l.DeclineHouseholdInvitation(ctx, "bob", inv[0].ID); err != nil {
			t.Fatal(err)
		}
	}
	// the sixth is answered like any other, stored as undelivered for the admins, and never reaches bob
	if err := f.l.InviteMember(ctx, "ann", h.ID, "bob", ledger.RoleMember, ""); err != nil {
		t.Fatalf("sixth invite: %v, want nil (same answer)", err)
	}
	if got := f.invitations("bob"); len(got) != 0 {
		t.Errorf("sixth invite reached bob: %+v", got)
	}
	sent := must[[]ledger.HouseholdInvitation](t)(f.l.SentInvitations(ctx, "ann", h.ID))
	if len(sent) != 1 || sent[0].InviteeLogin != "bob" || !sent[0].Undelivered {
		t.Fatalf("admins' list = %+v, want one undelivered row for bob", sent)
	}
	// a second invite while it is live stores nothing; an admin may revoke it
	if err := f.l.InviteMember(ctx, "ann", h.ID, "bob", ledger.RoleMember, ""); err != nil {
		t.Fatal(err)
	}
	if got := must[[]ledger.HouseholdInvitation](t)(f.l.SentInvitations(ctx, "ann", h.ID)); len(got) != 1 {
		t.Errorf("repeat invite stored another row: %+v", got)
	}
	if err := f.l.RevokeHouseholdInvitation(ctx, "ann", h.ID, sent[0].ID); err != nil {
		t.Errorf("revoking an undelivered invitation: %v", err)
	}
	// an unknown login stays an ordinary-looking pending row
	if err := f.l.InviteMember(ctx, "ann", h.ID, "nobody", ledger.RoleMember, ""); err != nil {
		t.Fatal(err)
	}
	if got := must[[]ledger.HouseholdInvitation](t)(f.l.SentInvitations(ctx, "ann", h.ID)); len(got) != 1 || got[0].Undelivered {
		t.Errorf("unknown login row = %+v, want one pending row", got)
	}
}

func TestAPersonalChargeIsSetByTheRecorderOrAnAdminAndClearedOnlyByAnAdmin(t *testing.T) {
	f := newFixture(t)
	h := f.household() // ann admin, bob member
	joint := f.account("ann", h.ID, "Joint", "EUR")
	line := ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -1500), Date: "2026-11-01", Description: "shoes"}
	annLine := f.record("ann", line)
	bobLine := f.record("bob", line)
	check := func(name string, err, want error) {
		t.Helper()
		if !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", name, err, want)
		}
	}
	charge := func(who string) ledger.TransactionInput { in := line; in.PersonalChargeUserID = ptrTo(who); return in }

	_, err := f.l.Update(ctx, "bob", annLine.ID, charge("bob"))
	check("member setting a charge on a line they did not record", err, ledger.ErrForbidden)
	got := must[ledger.Transaction](t)(f.l.Update(ctx, "bob", bobLine.ID, charge("bob")))
	if got.PersonalChargeUserID != "bob" {
		t.Errorf("recorder setting a charge: %q", got.PersonalChargeUserID)
	}
	_, err = f.l.Update(ctx, "bob", bobLine.ID, charge("ann"))
	check("recorder changing an existing charge to another member", err, ledger.ErrForbidden)
	got = must[ledger.Transaction](t)(f.l.Update(ctx, "ann", annLine.ID, charge("bob")))
	if got.PersonalChargeUserID != "bob" {
		t.Errorf("admin setting a charge: %q", got.PersonalChargeUserID)
	}
	// omitted keeps the charge, whoever edits
	edit := line
	edit.Description = "red shoes"
	got = must[ledger.Transaction](t)(f.l.Update(ctx, "bob", annLine.ID, edit))
	if got.PersonalChargeUserID != "bob" || got.Description != "red shoes" {
		t.Errorf("omitted charge: %+v", got)
	}
	_, err = f.l.Update(ctx, "bob", bobLine.ID, charge(""))
	check("member clearing a charge, even on their own line", err, ledger.ErrForbidden)
	got = must[ledger.Transaction](t)(f.l.Update(ctx, "ann", bobLine.ID, charge("")))
	if got.PersonalChargeUserID != "" {
		t.Errorf("admin clearing: %q", got.PersonalChargeUserID)
	}
	// an unchanged charge is not re-validated: bob leaves, the line keeps his charge and stays editable
	f.forgive(h, "ann", "bob")
	if err := f.l.RemoveMember(ctx, "bob", h.ID, "bob"); err != nil {
		t.Fatal(err)
	}
	got = must[ledger.Transaction](t)(f.l.Update(ctx, "ann", annLine.ID, charge("bob")))
	if got.PersonalChargeUserID != "bob" {
		t.Errorf("unchanged charge on a former member: %q", got.PersonalChargeUserID)
	}
	_, err = f.l.Update(ctx, "ann", bobLine.ID, charge("bob"))
	check("setting a charge to a former member", err, ledger.ErrInvalid)
}

func (f *fixture) categoriesByID(user, householdID string) map[string]ledger.Category {
	f.t.Helper()
	out := map[string]ledger.Category{}
	var walk func([]ledger.Category)
	walk = func(cs []ledger.Category) {
		for _, c := range cs {
			out[c.ID] = c
			if c.SeedKey != "" {
				out[c.SeedKey] = c
			}
			walk(c.Children)
		}
	}
	walk(must[[]ledger.Category](f.t)(f.l.Categories(ctx, user, householdID)))
	return out
}

func TestCategoriesHaveAKindInheritedBySubcategories(t *testing.T) {
	f := newFixture(t)
	cats := f.categoriesByID("ann", "")
	for key, want := range map[string]ledger.CategoryKind{"income": ledger.KindIncome, "salary": ledger.KindIncome, "food": ledger.KindExpense, "groceries": ledger.KindExpense} {
		if got := cats[key].Kind; got != want {
			t.Errorf("%s kind = %q, want %q", key, got, want)
		}
	}
	bonus := must[ledger.Category](t)(f.l.CreateCategory(ctx, "ann", ledger.CategoryInput{ParentID: cats["income"].ID, Name: "Bonus"}))
	if bonus.Kind != ledger.KindIncome {
		t.Errorf("a subcategory of income is %q", bonus.Kind)
	}
	if _, err := f.l.CreateCategory(ctx, "ann", ledger.CategoryInput{ParentID: cats["income"].ID, Name: "x", Kind: ledger.KindExpense}); !errors.Is(err, ledger.ErrInvalid) {
		t.Errorf("subcategory with another kind than its parent: %v, want ErrInvalid", err)
	}
	gifts := must[ledger.Category](t)(f.l.CreateCategory(ctx, "ann", ledger.CategoryInput{Name: "Gifts received", Kind: ledger.KindIncome}))
	if gifts.Kind != ledger.KindIncome {
		t.Errorf("top-level income category is %q", gifts.Kind)
	}
	if _, err := f.l.CreateCategory(ctx, "ann", ledger.CategoryInput{Name: "x", Kind: "savings"}); !errors.Is(err, ledger.ErrInvalid) {
		t.Errorf("unknown kind: %v, want ErrInvalid", err)
	}
	// moving a subtree under an expense parent makes all of it expense; an omitted kind keeps a top-level one
	must[ledger.Category](t)(f.l.UpdateCategory(ctx, "ann", cats["income"].ID, ledger.CategoryInput{ParentID: cats["other"].ID, Name: "Income"}))
	if got := f.categoriesByID("ann", "")[bonus.ID].Kind; got != ledger.KindExpense {
		t.Errorf("after moving under an expense parent bonus is %q", got)
	}
	if got := must[ledger.Category](t)(f.l.UpdateCategory(ctx, "ann", gifts.ID, ledger.CategoryInput{Name: "Gifts"})); got.Kind != ledger.KindIncome {
		t.Errorf("renaming changed the kind to %q", got.Kind)
	}
	// changing a top-level category's kind changes its whole subtree
	cash := must[ledger.Category](t)(f.l.CreateCategory(ctx, "ann", ledger.CategoryInput{ParentID: gifts.ID, Name: "Cash"}))
	must[ledger.Category](t)(f.l.UpdateCategory(ctx, "ann", gifts.ID, ledger.CategoryInput{Name: "Gifts", Kind: ledger.KindExpense}))
	if got := f.categoriesByID("ann", "")[cash.ID].Kind; got != ledger.KindExpense {
		t.Errorf("after changing its parent's kind cash is %q", got)
	}
}

func TestSpendingExcludesIncomeCategoriesAndCountsUncategorisedOutflowsGross(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Ann checking", "EUR")
	cats := f.categoriesByID("ann", "")
	for _, l := range []struct {
		minor int64
		cat   string
	}{
		{-3000, "groceries"}, {500, "groceries"}, // a refund nets inside its category: 2500
		{-1000, "restaurants"}, {4000, "restaurants"}, // a positive net is floored at zero
		{250000, "salary"}, {-5000, "salary"}, // the income subtree is never spending, outflows included
		{-200, ""}, {900, ""}, // uncategorised outflows count gross: 200
	} {
		f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, l.minor), Date: "2026-11-01", CategoryID: cats[l.cat].ID})
	}
	if got := must[map[string]money.Amount](t)(f.l.Spending(ctx, "ann", ledger.Filter{})); got["EUR"].Minor() != 2700 || len(got) != 1 {
		t.Errorf("spending = %v, want 27.00 EUR", got)
	}
}

func TestSpendingReadsManyLines(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Ann checking", "EUR")
	c := must[ledger.Category](t)(f.l.CreateCategory(ctx, "ann", ledger.CategoryInput{Name: "Snacks"}))
	for range 1100 { // more lines than SQLite's historical 999 bound variables
		f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -1), Date: "2026-11-01", CategoryID: c.ID})
	}
	if got := must[map[string]money.Amount](t)(f.l.Spending(ctx, "ann", ledger.Filter{})); got["EUR"].Minor() != 1100 {
		t.Errorf("spending = %v", got)
	}
}

func TestDeletingACategorySkipsDeletedLines(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Ann checking", "EUR")
	c := must[ledger.Category](t)(f.l.CreateCategory(ctx, "ann", ledger.CategoryInput{Name: "Gifts"}))
	tx := f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -100), Date: "2026-11-01", CategoryID: c.ID})
	if err := f.l.Delete(ctx, "ann", tx.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.l.DeleteCategory(ctx, "ann", c.ID); err != nil {
		t.Fatal(err)
	}
	h := must[[]ledger.AuditEntry](t)(f.l.TransactionHistory(ctx, "ann", tx.ID))
	if len(h) != 2 || h[0].Action != "delete" {
		var acts []string
		for _, e := range h {
			acts = append(acts, e.Action)
		}
		t.Errorf("history of the deleted line = %v, want [delete create]", acts)
	}
}

// #184: whoever left a Household writes nothing into it any more, but keeps editing their own private lines.
func TestAFormerMemberPutsNothingBackIntoTheHousehold(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	card := f.account("bob", "", "Bob's card", "EUR")
	yes, no := true, false
	private := ledger.TransactionInput{AccountID: card.ID, HouseholdID: h.ID, Shared: &no, Amount: eur(t, -100), Date: "2026-11-10", Description: "mine"}
	line := f.record("bob", private)
	charge := ledger.RecurringChargeInput{Name: "Gym", HouseholdID: h.ID, Shared: &no, Amount: eur(t, -100), Rule: monthly(1)}
	gym := must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "bob", charge))
	was := f.record("bob", ledger.TransactionInput{AccountID: card.ID, HouseholdID: h.ID, Shared: &yes, Amount: eur(t, -300000), Date: "2026-11-10"})
	run := must[ledger.RunResult](t)(f.l.Run(ctx, "bob", ledger.RunInput{Mode: ledger.RunShare, TransactionIDs: []string{was.ID}}))
	if err := f.l.RemoveMember(ctx, "ann", h.ID, "bob"); err != nil {
		t.Fatal(err)
	}

	shared, sharedCharge := private, charge
	shared.Shared, sharedCharge.Shared = &yes, &yes
	if _, err := f.l.Update(ctx, "bob", line.ID, shared); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("sharing an old line: %v", err)
	}
	if _, err := f.l.UpdateRecurringCharge(ctx, "bob", gym.ID, sharedCharge); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("sharing an old charge: %v", err)
	}
	if u := must[ledger.UndoResult](t)(f.l.UndoRun(ctx, "bob", run.RunID)); u != (ledger.UndoResult{KeptChanged: 1}) {
		t.Errorf("undo = %+v", u)
	}
	if got := f.line(was.ID, "bob"); got.OwnerUserID != "bob" {
		t.Errorf("the undone line went back into the household: %+v", got)
	}

	private.Description, charge.Name = "still mine", "Gym 2"
	must[ledger.Transaction](t)(f.l.Update(ctx, "bob", line.ID, private))
	must[ledger.RecurringCharge](t)(f.l.UpdateRecurringCharge(ctx, "bob", gym.ID, charge))
}
