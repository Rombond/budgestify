package ledger_test

import (
	"testing"

	"github.com/Rombond/budgestify/backend/internal/categorise"
	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/store"
)

func (f *fixture) plaid(id, primary, detailed, confidence string) {
	f.t.Helper()
	err := f.st.LedgerWrite(ctx, func(l store.Ledger) error {
		return l.UpsertTransactionDetails(ctx, store.TransactionDetailsRow{TransactionID: id, CategoryPrimary: primary,
			CategoryDetailed: detailed, CategoryConfidence: confidence, UpdatedAt: 1})
	})
	if err != nil {
		f.t.Fatal(err)
	}
}

func TestReviewListsNoTransfersLinkedOrFlaggedAtAnyConfidence(t *testing.T) {
	f := newFixture(t)
	chq := f.account("ann", "", "Cheque", "EUR")
	sav := f.account("ann", "", "Savings", "EUR")
	const desc = "Transfer - EnLigne - Internet /to 012345 PCA"
	// a real-life case: Plaid TRANSFER_OUT, confidence LOW
	flagged := f.record("ann", ledger.TransactionInput{AccountID: chq.ID, Amount: eur(t, -20000), Date: "2026-11-02", Description: desc})
	f.plaid(flagged.ID, "TRANSFER_OUT", "TRANSFER_OUT_ACCOUNT_TRANSFER", "LOW")
	// the same wording without details (not flagged), and a plain purchase
	plain := f.record("ann", ledger.TransactionInput{AccountID: chq.ID, Amount: eur(t, -1000), Date: "2026-11-03", Description: desc})
	f.record("ann", ledger.TransactionInput{AccountID: chq.ID, Amount: eur(t, -2000), Date: "2026-11-03", Description: "IGA EXTRA 8421"})
	// a linked Transfer: both legs stay out of the review
	must[ledger.Transfer](t)(f.l.Transfer(ctx, "ann", ledger.TransferInput{FromAccountID: chq.ID, ToAccountID: sav.ID,
		Amount: eur(t, 500), Date: "2026-11-04", Description: "Move to savings"}))

	res := must[ledger.Suggestions](t)(f.l.Suggestions(ctx, "ann", ""))
	if res.Uncategorised != 2 {
		t.Fatalf("uncategorised = %d, want the 2 lines to categorise", res.Uncategorised)
	}
	var transfers, review []ledger.SuggestionGroup
	for _, g := range res.Groups {
		if g.PossibleTransfer {
			transfers = append(transfers, g)
		} else {
			review = append(review, g)
		}
	}
	if len(transfers) != 1 || transfers[0].Count != 1 || len(transfers[0].Samples) != 1 || transfers[0].Samples[0].ID != flagged.ID ||
		transfers[0].Suggestion != nil {
		t.Fatalf("transfers = %+v", transfers)
	}
	// the unflagged line of the same Merchant stays in the categorise list, in a group of its own
	if len(review) != 2 {
		t.Fatalf("review = %+v", review)
	}
	for _, g := range review {
		if g.MerchantKey == transfers[0].MerchantKey && (g.Count != 1 || len(g.Samples) != 1 || g.Samples[0].ID != plain.ID) {
			t.Fatalf("same-merchant review group = %+v", g)
		}
		for _, s := range g.Samples {
			if s.ID == flagged.ID {
				t.Fatalf("flagged line in a review group: %+v", s)
			}
		}
	}
	if n := must[ledger.Suggestions](t)(f.l.UncategorisedCount(ctx, "ann", "")).Uncategorised; n != 2 {
		t.Fatalf("badge count = %d", n)
	}
}

// The SQL hint (store.TransferHintSQL) and the Go rule (categorise.Suggest's PossibleTransfer) flag the same lines.
func TestTransferHintSQLMatchesTheGoRule(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Cheque", "EUR")
	cases := []struct{ primary, detailed string }{
		{"TRANSFER_OUT", "TRANSFER_OUT_ACCOUNT_TRANSFER"},
		{"TRANSFER_IN", ""},
		{"", "TRANSFER_IN_DEPOSIT"},
		{"OTHER", "TRANSFER_OUT_WIRE_TRANSFER"},
		{"LOAN_PAYMENTS", "LOAN_PAYMENTS_CREDIT_CARD_PAYMENT"},
		{"LOAN_PAYMENTS", "LOAN_PAYMENTS_CAR_PAYMENT"},
		{"transfer_out", "transfer_out_account_transfer"}, // case matters on both sides
		{"FOOD_AND_DRINK", "FOOD_AND_DRINK_GROCERIES"},
		{"TRANSFERS", "TRANSFER"},
		{"", ""},
	}
	want := map[string]bool{}
	for i, c := range cases {
		line := f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -100), Date: "2026-11-02",
			Description: "line " + string(rune('a'+i))})
		f.plaid(line.ID, c.primary, c.detailed, "HIGH")
		want[line.ID] = categorise.Suggest(categorise.Query{Primary: c.primary, Detailed: c.detailed, Confidence: "HIGH",
			Sign: "out"}, categorise.Evidence{}, nil).PossibleTransfer
	}
	rows, err := f.st.LedgerRead().Transactions(ctx, store.TransactionFilter{OwnerUserID: "ann", Transfers: "possible"})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, r := range rows {
		got[r.ID] = true
	}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("line %s: SQL flags %v, Go rule %v", id, got[id], w)
		}
	}
}

// A groups run on a review group categorises the lines it counted, never the possible Transfers listed apart.
func TestGroupsRunLeavesPossibleTransfersOfTheSameMerchant(t *testing.T) {
	f := newFixture(t)
	chq := f.account("ann", "", "Cheque", "EUR")
	const desc = "Transfer - EnLigne - Internet /to 012345 PCA"
	flagged := f.record("ann", ledger.TransactionInput{AccountID: chq.ID, Amount: eur(t, -20000), Date: "2026-11-02", Description: desc})
	f.plaid(flagged.ID, "TRANSFER_OUT", "TRANSFER_OUT_ACCOUNT_TRANSFER", "LOW")
	plain := f.record("ann", ledger.TransactionInput{AccountID: chq.ID, Amount: eur(t, -1000), Date: "2026-11-03", Description: desc})

	var group ledger.SuggestionGroup
	for _, g := range must[ledger.Suggestions](t)(f.l.Suggestions(ctx, "ann", "")).Groups {
		if !g.PossibleTransfer {
			group = g
		}
	}
	if group.Count != 1 {
		t.Fatalf("review group = %+v", group)
	}
	cat := f.seedID("ann", "", "groceries")
	res := must[ledger.RunResult](t)(f.l.Run(ctx, "ann", ledger.RunInput{Mode: ledger.RunGroups,
		Groups: []ledger.RunGroupInput{{MerchantKey: group.MerchantKey, Sign: group.Sign, CategoryID: cat}}}))
	if res.Categorised != 1 {
		t.Fatalf("run = %+v, want the group's 1 line", res)
	}
	if got := f.line(plain.ID, "ann"); got.CategoryID != cat {
		t.Fatalf("review line = %+v", got)
	}
	if got := f.line(flagged.ID, "ann"); got.CategoryID != "" {
		t.Fatalf("possible Transfer categorised: %+v", got)
	}
}

func TestReviewListsOnlyRecurringMerchants(t *testing.T) {
	ledger.MinReviewLines = 2
	t.Cleanup(func() { ledger.MinReviewLines = 1 })
	f := newFixture(t)
	chq := f.account("ann", "", "Cheque", "EUR")
	f.record("ann", ledger.TransactionInput{AccountID: chq.ID, Amount: eur(t, -2000), Date: "2026-11-03", Description: "IGA EXTRA 8421"})
	f.record("ann", ledger.TransactionInput{AccountID: chq.ID, Amount: eur(t, -3000), Date: "2026-11-10", Description: "IGA EXTRA 8421"})
	f.record("ann", ledger.TransactionInput{AccountID: chq.ID, Amount: eur(t, -9900), Date: "2026-11-05", Description: "BOUTIQUE UNIQUE"})
	flagged := f.record("ann", ledger.TransactionInput{AccountID: chq.ID, Amount: eur(t, -20000), Date: "2026-11-02",
		Description: "Transfer - EnLigne - Internet /to 012345 PCA"})
	f.plaid(flagged.ID, "TRANSFER_OUT", "TRANSFER_OUT_ACCOUNT_TRANSFER", "LOW")

	res := must[ledger.Suggestions](t)(f.l.Suggestions(ctx, "ann", ""))
	if res.Uncategorised != 2 {
		t.Fatalf("uncategorised = %d, want the 2 IGA lines (the one-off shop is categorised from its line)", res.Uncategorised)
	}
	var merchants []string
	for _, g := range res.Groups {
		merchants = append(merchants, g.MerchantKey)
		if g.MerchantKey == "BOUTIQUE UNIQUE" {
			t.Fatalf("a one-off Merchant is listed: %+v", g)
		}
	}
	if len(res.Groups) != 2 {
		t.Fatalf("groups = %v, want IGA and the possible Transfer (always listed)", merchants)
	}
	badge := must[ledger.Suggestions](t)(f.l.UncategorisedCount(ctx, "ann", ""))
	if badge.Uncategorised != 2 {
		t.Fatalf("badge = %d, want 2 like the list", badge.Uncategorised)
	}
}
