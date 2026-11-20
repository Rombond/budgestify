package main

import (
	"fmt"

	"github.com/Rombond/budgestify/backend/internal/connector"
	"github.com/Rombond/budgestify/backend/internal/money"
)

// devConnector is the in-memory connector behind BUDGESTIFY_CONNECTOR=fake: five invented banks a User links by
// typing the public token fake-1 … fake-5 (each usable once per server start). Nothing leaves the process.
func devConnector() *connector.Fake {
	f := connector.NewFake()
	cad := func(minor int64) money.Amount {
		a, _ := money.New(minor, "CAD") // CAD is a known currency
		return a
	}
	ptr := func(a money.Amount) *money.Amount { return &a }
	for i := 1; i <= 5; i++ {
		item := fmt.Sprintf("fake-item-%d", i)
		chq, card := item+"-chequing", item+"-card"
		f.AddItem(fmt.Sprintf("fake-%d", i), item, fmt.Sprintf("Fake Bank %d", i),
			connector.Account{ID: chq, Name: "Chequing", Mask: "0001", Type: "depository", Subtype: "checking", Currency: "CAD",
				Balance: &connector.Balance{Current: cad(312000)}},
			connector.Account{ID: card, Name: "Credit card", Mask: "0002", Type: "credit", Subtype: "credit card", Currency: "CAD",
				Balance: &connector.Balance{Current: cad(-45000), Limit: ptr(cad(500000))}},
			connector.Account{ID: item + "-points", Name: "Points", Type: "other"})
		f.Added(item,
			connector.Transaction{ID: item + "-t1", AccountID: chq, Amount: cad(-4250), Date: "2026-11-02", Description: "Grocery store"},
			connector.Transaction{ID: item + "-t2", AccountID: chq, Amount: cad(250000), Date: "2026-11-05", Description: "Pay"},
			connector.Transaction{ID: item + "-t3", AccountID: card, Amount: cad(-1899), Date: "2026-11-07", Description: "Streaming"})
	}
	return f
}
