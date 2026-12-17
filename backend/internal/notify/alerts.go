// Package notify sends Web Push alerts (ADR 0007): what to alert is the pure Compute; the Service reads the
// ledger as each subscribed User, keeps preferences and subscriptions, and sends through a Sender.
package notify

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Rombond/budgestify/backend/internal/connections"
	"github.com/Rombond/budgestify/backend/internal/schedule"
)

// Kind is what an alert is about. The client turns it into a localised title and body.
type Kind string

// Alert kinds.
const (
	KindDue       Kind = "due_item_due"
	KindOverdue   Kind = "due_item_overdue"
	KindCapOver   Kind = "cap_over"
	KindCoherence Kind = "coherence_alert"
	// KindCapNear: a Cap is at 80 % or more, and not over.
	KindCapNear Kind = "cap_near"
	// KindConnection: a Bank connection of the User needs them (a new login, no sync for days).
	KindConnection Kind = "connection_attention"
	// KindConnectionMap: an account at the bank waits to be told where it goes. Its text differs from the other
	// connection alerts, and its key follows the accounts that wait, not the day (#142).
	KindConnectionMap Kind = "connection_attention_map"
	KindTest          Kind = "test"
	// KindSummary replaces more than MaxAlertsPerSweep alerts of one sweep.
	KindSummary Kind = "summary"
)

// FreshDays is how old a Due item's date (due) or the end of its grace period (overdue) may be and still
// alert: a User who subscribes is not flooded with old items.
const FreshDays = 7

// personalTree names a User's personal tree in alert keys.
const personalTree = "me"

// DueItem is a Due item of a charge the User sees. Household is "" for a personal charge.
type DueItem struct {
	ChargeID, ChargeName, Household string
	Date, GraceEnd                  string // YYYY-MM-DD
	State                           string // the ledger's Due state (upcoming, due, overdue, matched, skipped)
}

// CapOver is a capped category over its Cap this month.
type CapOver struct {
	CategoryID, CategoryName string
}

// Coherence is a Coherence alert. Signature (its Cap and children's Caps) changes when the Caps change, so a
// changed alert is sent again.
type Coherence struct {
	CategoryID, CategoryName, Signature string
}

// Tree is the cap state of a Household (Household set) or of the User's personal tree for the month.
type Tree struct {
	Household string
	Month     string // YYYY-MM
	Over      []CapOver
	Near      []CapOver // at 80 % or more, not over; empty in the last days of the month, when it is too late to matter
	DaysLeft  int       // in the month, today not counted
	Coherence []Coherence
}

// Snapshot is what one User sees now.
type Snapshot struct {
	Today string // YYYY-MM-DD, the latest civil date among the User's trees
	Due   []DueItem
	Trees []Tree
	// Banks are the User's Bank connections that need them.
	Banks []Bank
}

// Bank is a Bank connection that needs its User. Since is the day of its last successful sync. Waiting are the
// external ids of the accounts that wait to be mapped: a to_map alert keys on them, not on the day, because the
// connection keeps syncing while an account waits (#142).
type Bank struct {
	ConnectionID, Institution, Cause, Since string
	Waiting                                 []string
}

// Alerts go out from FirstAlertHour until LastAlertHour on the wall clock of the tree they concern (#78).
const (
	FirstAlertHour = 8
	LastAlertHour  = 21
)

// Prefs are a User's alert preferences.
type Prefs struct {
	DueItems, CapOver, Coherence bool
	Connections, CapNear         bool
	Muted                        map[string]bool // Households
}

// Alert is one notification to send. Key identifies it for deduplication (kind|tree|entity|period).
type Alert struct {
	Key    string
	Kind   Kind
	Params map[string]string
	URL    string
}

// Compute lists the alerts of s that p allows and that are not in sent, by key.
func Compute(s Snapshot, p Prefs, sent map[string]bool) []Alert {
	var out []Alert
	add := func(a Alert) {
		if !sent[a.Key] {
			out = append(out, a)
		}
	}
	today, ok := schedule.ParseDate(s.Today)
	if p.DueItems && ok {
		for _, d := range s.Due {
			if d.Household != "" && p.Muted[d.Household] {
				continue
			}
			from, kind := d.Date, KindDue
			switch d.State {
			case "due":
			case "overdue":
				from, kind = d.GraceEnd, KindOverdue
			default:
				continue
			}
			start, ok := schedule.ParseDate(from)
			if !ok || start.DaysUntil(today) > FreshDays {
				continue
			}
			add(Alert{Key: string(kind) + "|" + d.ChargeID + "|" + d.Date, Kind: kind, URL: link("/recurring/"+url.PathEscape(d.ChargeID), d.Household, nil),
				Params: map[string]string{"name": d.ChargeName, "date": d.Date}})
		}
	}
	for _, t := range s.Trees {
		if t.Household != "" && p.Muted[t.Household] {
			continue
		}
		tree := t.Household
		if tree == "" {
			tree = personalTree
		}
		if p.CapOver {
			for _, c := range t.Over {
				add(Alert{Key: string(KindCapOver) + "|" + tree + "|" + c.CategoryID + "|" + t.Month, Kind: KindCapOver,
					URL: link("/transactions", t.Household, monthOf(c.CategoryID, t.Month)), Params: map[string]string{"category": c.CategoryName, "month": t.Month}})
			}
		}
		if p.CapNear {
			for _, c := range t.Near {
				add(Alert{Key: string(KindCapNear) + "|" + tree + "|" + c.CategoryID + "|" + t.Month, Kind: KindCapNear,
					URL: link("/transactions", t.Household, monthOf(c.CategoryID, t.Month)), Params: map[string]string{"category": c.CategoryName, "days": strconv.Itoa(t.DaysLeft)}})
			}
		}
		if p.Coherence {
			for _, c := range t.Coherence {
				add(Alert{Key: string(KindCoherence) + "|" + tree + "|" + c.CategoryID + "|" + c.Signature,
					Kind: KindCoherence, URL: link("/budget", t.Household, nil), Params: map[string]string{"category": c.CategoryName}})
			}
		}
	}
	if p.Connections {
		for _, b := range s.Banks {
			kind, tail := KindConnection, b.Since
			if b.Cause == string(connections.AttentionMap) {
				// the same accounts waiting day after day alert once; a new account alerts again (#142)
				kind, tail = KindConnectionMap, waitingFingerprint(b.Waiting)
			}
			add(Alert{Key: string(kind) + "|" + b.ConnectionID + "|" + b.Cause + "|" + tail, Kind: kind,
				URL: "/settings/connections", Params: map[string]string{"bank": b.Institution}})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// waitingFingerprint identifies a set of accounts that wait to be mapped: the sorted external ids, hashed, so the
// alert key stays short and the same set gives the same key whatever order the bank lists them in.
func waitingFingerprint(ids []string) string {
	sorted := append([]string(nil), ids...)
	sort.Strings(sorted)
	sum := sha256.Sum256([]byte(strings.Join(sorted, ",")))
	return hex.EncodeToString(sum[:8])
}

// Collapse returns as unless there are more than MaxAlertsPerSweep, in which case one summary alert (with the
// count) replaces them all.
func Collapse(as []Alert, now time.Time) []Alert {
	if len(as) <= MaxAlertsPerSweep {
		return as
	}
	return []Alert{{Key: "summary|" + strconv.FormatInt(now.Unix(), 10), Kind: KindSummary, URL: "/",
		Params: map[string]string{"count": strconv.Itoa(len(as))}}}
}

// link is a page of the web app, opened on the tree an alert is about: it may not be the one picked in the browser.
func link(path, household string, q url.Values) string {
	if q == nil {
		q = url.Values{}
	}
	if household == "" {
		household = personalTree
	}
	q.Set("household", household)
	return path + "?" + q.Encode()
}

// monthOf filters the Transactions on a category and a month.
func monthOf(category, month string) url.Values {
	first, _ := time.Parse("2006-01", month)
	return url.Values{"category": {category}, "from": {first.Format(time.DateOnly)}, "to": {first.AddDate(0, 1, -1).Format(time.DateOnly)}}
}
