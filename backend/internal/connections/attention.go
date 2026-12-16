package connections

import (
	"time"

	"github.com/Rombond/budgestify/backend/internal/store"
)

// StaleAfter is how long a connection may go without a successful sync before its User is told.
const StaleAfter = 48 * time.Hour

// Attention is why a connection needs its User.
type Attention string

// Attention values; "" when the connection is fine.
const (
	AttentionLogin Attention = "login_required" // the bank wants a new login
	AttentionMap   Attention = "to_map"         // an account waits to be told where it goes
	AttentionStale Attention = "stale"          // nothing synced for StaleAfter
)

// AttentionOf is why a connection needs its User at a time.
func AttentionOf(r store.BankConnectionRow, now time.Time) Attention {
	since := r.LastSyncAt
	if since == 0 {
		since = r.CreatedAt
	}
	switch {
	case r.Status == StatusLoginRequired:
		return AttentionLogin
	case undecided(r.Accounts):
		return AttentionMap
	case now.Sub(time.Unix(since, 0)) > StaleAfter && !allIgnored(r.Accounts):
		return AttentionStale
	}
	return ""
}

func allIgnored(accs []store.BankAccountRow) bool {
	for _, a := range accs {
		if !a.Ignored {
			return false
		}
	}
	return true
}

// blocked: nothing can be synced before its User decides. Once a connection has synced, an account that waits does not
// stop the others: its past is imported when it is mapped (ADR 0008 addendum).
func blocked(r store.BankConnectionRow) bool {
	if !undecided(r.Accounts) {
		return false
	}
	for _, a := range r.Accounts {
		if a.AccountID != "" {
			return r.LastSyncAt == 0
		}
	}
	return true
}
