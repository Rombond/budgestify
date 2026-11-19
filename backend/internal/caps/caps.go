// Package caps checks a month's spending against the Caps of a category tree
// and reports Coherence alerts. Pure: no DB, no HTTP, no currency conversion.
package caps

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/Rombond/budgestify/backend/internal/money"
)

// ErrInvalidTree is returned for a duplicate id, an unknown parent or a cycle.
var ErrInvalidTree = errors.New("caps: invalid category tree")

// Category is one node of the tree; an empty Parent marks a root.
type Category struct {
	ID, Parent string
}

// Status is one capped category for the month. Spent covers the whole
// subtree; Remaining is Cap − Spent and goes negative when Over.
type Status struct {
	Category              string
	Cap, Spent, Remaining money.Amount
	Over                  bool
}

// Alert is a Coherence alert: the Caps of a category's nearest capped
// subcategories (Children, sorted; uncapped categories in between are looked
// through) add up to more than its own Cap.
type Alert struct {
	Category     string
	Cap          money.Amount
	ChildrenCaps money.Amount
	Children     []string
}

// Report lists Statuses and Alerts, each sorted by category id.
type Report struct {
	Statuses []Status
	Alerts   []Alert
}

// Check rolls spent (category → the month's spending in it directly, net,
// never negative) up the tree and compares it with caps (category → monthly
// Cap). No conversion happens here: spending that rolls into a Cap must
// already be in that Cap's currency (the caller converts to the Reference
// currency), and a Cap must share the currency of its nearest capped
// subcategories. Errors name the category id; inputs are walked in id order
// so the same input always yields the same error.
func Check(tree []Category, caps, spent map[string]money.Amount) (Report, error) {
	parent := make(map[string]string, len(tree))
	for _, c := range tree {
		if _, dup := parent[c.ID]; dup || c.ID == "" {
			return Report{}, fmt.Errorf("%w: duplicate or empty id %q", ErrInvalidTree, c.ID)
		}
		parent[c.ID] = c.Parent
	}
	for _, id := range sortedKeys(parent) {
		p := parent[id]
		if p != "" {
			if _, ok := parent[p]; !ok {
				return Report{}, fmt.Errorf("%w: %q has unknown parent %q", ErrInvalidTree, id, p)
			}
		}
		for steps, cur := 0, p; cur != ""; cur = parent[cur] {
			if steps++; steps > len(parent) {
				return Report{}, fmt.Errorf("%w: cycle through %q", ErrInvalidTree, id)
			}
		}
	}

	ids := sortedKeys(caps)
	used := map[string]money.Amount{}
	for _, id := range ids {
		c := caps[id]
		if _, ok := parent[id]; !ok {
			return Report{}, fmt.Errorf("caps: cap on unknown category %q", id)
		}
		if c == (money.Amount{}) {
			return Report{}, fmt.Errorf("caps: cap on %q has no currency", id)
		}
		if c.Minor() < 0 {
			return Report{}, fmt.Errorf("caps: negative cap on %q", id)
		}
		zero, err := money.New(0, c.Currency().Code())
		if err != nil {
			return Report{}, fmt.Errorf("caps: cap on %q: %w", id, err)
		}
		used[id] = zero
	}

	for _, id := range sortedKeys(spent) {
		s := spent[id]
		switch _, ok := parent[id]; {
		case !ok:
			return Report{}, fmt.Errorf("caps: spending on unknown category %q", id)
		case s == (money.Amount{}):
			return Report{}, fmt.Errorf("caps: spending on %q has no currency", id)
		case s.Minor() < 0:
			return Report{}, fmt.Errorf("caps: negative spending on %q", id)
		}
		for cur := id; cur != ""; cur = parent[cur] {
			if _, capped := caps[cur]; !capped {
				continue
			}
			sum, err := used[cur].Add(s)
			if err != nil {
				return Report{}, fmt.Errorf("caps: spending on %q into cap %q: %w", id, cur, err)
			}
			used[cur] = sum
		}
	}

	var r Report
	for _, id := range ids {
		rem, err := caps[id].Sub(used[id])
		if err != nil {
			return Report{}, fmt.Errorf("caps: %q: %w", id, err)
		}
		r.Statuses = append(r.Statuses, Status{Category: id, Cap: caps[id], Spent: used[id], Remaining: rem, Over: rem.Minor() < 0})
	}

	// children maps a capped category to its nearest capped subcategories.
	children := map[string][]string{}
	for _, id := range ids {
		for cur := parent[id]; cur != ""; cur = parent[cur] {
			if _, capped := caps[cur]; capped {
				children[cur] = append(children[cur], id) // ids is sorted, so children are too
				break
			}
		}
	}
	for _, id := range ids {
		kids := children[id]
		if len(kids) == 0 {
			continue
		}
		sum, err := money.New(0, caps[id].Currency().Code())
		if err != nil {
			return Report{}, fmt.Errorf("caps: %q: %w", id, err)
		}
		for _, k := range kids {
			if sum, err = sum.Add(caps[k]); err != nil {
				return Report{}, fmt.Errorf("caps: cap of %q under %q: %w", k, id, err)
			}
		}
		if sum.Minor() > caps[id].Minor() {
			r.Alerts = append(r.Alerts, Alert{Category: id, Cap: caps[id], ChildrenCaps: sum, Children: kids})
		}
	}
	return r, nil
}

func sortedKeys[V any](m map[string]V) []string {
	return slices.Sorted(maps.Keys(m))
}
