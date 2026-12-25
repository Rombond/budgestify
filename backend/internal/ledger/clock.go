package ledger

import (
	"context"
	"errors"
	"time"

	"github.com/Rombond/budgestify/backend/internal/store"
)

// clock says what day it is for each tree a User sees (ADR 0020): a Household's day follows its time zone; the
// personal tree follows the one its User chose, else that of their oldest home (PersonalDefault), else the server's.
type clock struct {
	now      time.Time
	zones    map[string]*time.Location // by Household
	personal *time.Location
}

// in is the civil date "YYYY-MM-DD" in a Household ("" for the personal tree).
func (c clock) in(householdID string) string { return c.local(householdID).Format(time.DateOnly) }

// local is now on the wall clock of a Household ("" for the personal tree).
func (c clock) local(householdID string) time.Time { return c.now.In(c.zone(householdID)) }

// zone is the time zone of a Household ("" for the personal tree).
func (c clock) zone(householdID string) *time.Location {
	if z := c.zones[householdID]; z != nil {
		return z
	}
	return c.personal
}

func (s *Service) clock(ctx context.Context, l store.Ledger, user string) (clock, error) {
	c := clock{now: s.now(), zones: map[string]*time.Location{}, personal: s.zone}
	hs, err := l.HouseholdsOf(ctx, user)
	if err != nil {
		return c, err
	}
	for _, h := range hs {
		c.zones[h.ID] = s.zoneOf(h)
	}
	_, zone, err := l.UserPersonal(ctx, user)
	if err != nil && !errors.Is(err, store.ErrNotFound) { // (the connector is no User)
		return c, err
	}
	if h, ok := PersonalDefault(hs); zone != "" {
		c.personal = s.zoneOf(store.HouseholdRow{Timezone: zone})
	} else if ok {
		c.personal = c.zones[h.ID]
	}
	return c, nil
}

// PersonalDefault is the Household whose currency and time zone the personal tree takes while its User chose none:
// the oldest home. A trip never decides, nor a name.
func PersonalDefault(hs []store.HouseholdRow) (store.HouseholdRow, bool) {
	var out store.HouseholdRow
	found := false
	for _, h := range hs {
		if HouseholdKind(h.Kind) == KindHome && h.ArchivedAt == 0 && (!found || h.CreatedAt < out.CreatedAt || (h.CreatedAt == out.CreatedAt && h.ID < out.ID)) {
			out, found = h, true
		}
	}
	return out, found
}

// DefaultCurrency is the Reference currency of a User who chose none and has neither home nor Account.
const DefaultCurrency = "CAD"

// PersonalCurrency is a User's personal Reference currency: the one they chose, else their oldest home's, else
// the one most of their Accounts are in, else DefaultCurrency.
func PersonalCurrency(ctx context.Context, l store.Ledger, user string) (string, error) {
	cur, _, err := l.UserPersonal(ctx, user)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return "", err
	}
	if cur != "" {
		return cur, nil
	}
	hs, err := l.HouseholdsOf(ctx, user)
	if err != nil {
		return "", err
	}
	if h, ok := PersonalDefault(hs); ok {
		return h.ReferenceCurrency, nil
	}
	accs, err := l.Accounts(ctx, user, nil)
	if err != nil {
		return "", err
	}
	best, n := DefaultCurrency, map[string]int{}
	for _, a := range accs {
		if n[a.Currency]++; n[a.Currency] > n[best] || (n[a.Currency] == n[best] && a.Currency < best) {
			best = a.Currency
		}
	}
	return best, nil
}

// zoneOf is a Household's time zone; the server's when it has none, or one this build does not know.
func (s *Service) zoneOf(h store.HouseholdRow) *time.Location {
	if h.Timezone != "" {
		if z, err := time.LoadLocation(h.Timezone); err == nil {
			return z
		}
	}
	return s.zone
}

// validZone reports a usable IANA name ("Local" depends on the machine, "" means none).
func validZone(name string) bool {
	if name == "" || name == "Local" || len(name) > 64 {
		return false
	}
	_, err := time.LoadLocation(name)
	return err == nil
}

// Today is the civil date "YYYY-MM-DD" in one of actor's Households, or in their personal tree (householdID "").
func (s *Service) Today(ctx context.Context, actor, householdID string) (string, error) {
	c, err := s.clock(ctx, s.st.LedgerRead(), actor)
	return c.in(householdID), err
}

// LocalTime is now on the wall clock of one of actor's Households, or of their personal tree (householdID "").
func (s *Service) LocalTime(ctx context.Context, actor, householdID string) (time.Time, error) {
	c, err := s.clock(ctx, s.st.LedgerRead(), actor)
	return c.local(householdID), err
}

// TodayInHousehold is the civil date in a Household, for background jobs (no visibility check).
func (s *Service) TodayInHousehold(h store.HouseholdRow) string {
	return s.now().In(s.zoneOf(h)).Format(time.DateOnly)
}
