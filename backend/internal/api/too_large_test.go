package api_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/store"
)

// Issue #209: no single amount may make the sums of a Household fail, and lines recorded before the limit break no list.
func TestAnAbsurdAmountFailsNobodysAccounts(t *testing.T) {
	h := newSharingHome(t)
	e := h.e
	const huge = "9000000000000000000"
	line := func(acc, minor string) map[string]any {
		return map[string]any{"accountId": acc, "amount": eurJSON(minor), "date": "2026-11-18", "description": "x"}
	}
	for _, minor := range []string{huge, "-" + huge, "1000000000000001"} {
		e.expect(e.do(h.bob, "POST", v1+"/transactions", line(h.joint, minor)), 400, "bad_request")
	}
	e.expect(e.do(h.bob, "POST", v1+"/transfers", map[string]any{"fromAccountId": h.bobAcc, "toAccountId": h.joint,
		"amount": eurJSON(huge), "date": "2026-11-18"}), 400, "bad_request")
	e.expect(e.do(h.bob, "POST", v1+"/accounts", map[string]any{"name": "x", "type": "checking", "currency": "EUR",
		"openingBalance": eurJSON(huge)}), 400, "bad_request")
	e.expect(e.do(h.bob, "POST", v1+"/households/"+h.hh+"/settlements", map[string]any{"fromMemberId": h.bobID,
		"toMemberId": h.annID, "amount": eurJSON(huge)}), 400, "bad_request")
	e.expect(e.do(h.bob, "POST", v1+"/transactions", line(h.joint, "1000000000000000")), 201, "")

	// recorded before the limit: three on the joint Account, three Shared on bob's own
	h.shared(t, h.bob, h.bobAcc, "-1000", "2026-11-18")
	if err := e.st.LedgerWrite(context.Background(), func(l store.Ledger) error {
		for i := range 3 {
			for _, r := range []store.TransactionRow{
				{ID: fmt.Sprintf("joint%d", i), AccountID: h.joint, AmountMinor: 9_000_000_000_000_000_000},
				{ID: fmt.Sprintf("own%d", i), AccountID: h.bobAcc, AmountMinor: -9_000_000_000_000_000_000},
			} {
				r.HouseholdID, r.Currency, r.Date, r.Description, r.Tags = h.hh, "EUR", "2026-11-18", "x", []string{}
				r.CreatedBy, r.CreatedAt, r.UpdatedAt = h.bobID, 1, 1
				if err := l.InsertTransaction(context.Background(), r); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	r := e.do(h.ann, "GET", v1+"/accounts", nil)
	e.expect(r, 200, "")
	for _, x := range r.list {
		a := x.(map[string]any)
		if want := a["id"] == h.joint; a["balanceIncomplete"] != want {
			t.Errorf("account %v: balanceIncomplete = %v", a["name"], a["balanceIncomplete"])
		}
	}
	r = e.do(h.ann, "GET", v1+"/net-worth?householdId="+h.hh, nil)
	e.expect(r, 200, "")
	if ids := r.body["incompleteAccountIds"].([]any); len(ids) != 1 || ids[0] != h.joint {
		t.Errorf("net worth incomplete = %v", ids)
	}
	e.expect(e.do(h.ann, "GET", v1+"/net-worth/history?householdId="+h.hh, nil), 200, "")
	r = e.do(h.ann, "GET", v1+"/households/"+h.hh+"/balances", nil)
	e.expect(r, 200, "")
	if r.body["complete"] != false || len(r.body["unresolved"].([]any)) != 3 {
		t.Errorf("balances = %v", r.body)
	}
	h.wantNets(t, "-500", "500")
	e.expect(e.do(h.ann, "GET", v1+"/transactions", nil), 200, "")
	// these screens cannot say "incomplete": they refuse, and not as a server error
	e.expect(e.do(h.ann, "GET", v1+"/budget/left-to-live?month=2026-11&householdId="+h.hh, nil), 400, "bad_request")
	e.expect(e.do(h.ann, "GET", v1+"/budget/caps?month=2026-11&householdId="+h.hh, nil), 400, "bad_request")

	for i := range 3 {
		e.expect(e.do(h.bob, "DELETE", fmt.Sprintf("%s/transactions/joint%d", v1, i), nil), 204, "")
	}
	for _, x := range e.do(h.ann, "GET", v1+"/accounts", nil).list {
		if a := x.(map[string]any); a["balanceIncomplete"] != false {
			t.Errorf("once deleted: %v", a)
		}
	}
}
