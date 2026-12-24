// Package ledger is the one place that decides who sees and changes Households, Members, Accounts, Categories,
// Transactions and Transfers, and that writes their audit trail (ADR 0004). Every method takes the acting
// User's id first; the HTTP layer only maps inputs and errors.
//
// Visibility, all derived from one scope (the actor and the Households they are a Member of):
//   - a Household, its Members and its Categories: its Members;
//   - a personal Account: its User; a joint Account: every Member of its Household;
//   - a Transaction: its owner, or every Member of its Household when it is Shared. Every line on a joint
//     Account is Shared (it may be marked as a Personal charge of a Member). A Member's own line on their
//     personal Account stays theirs, even inside a Household.
//
// Errors: an id the actor cannot see, in a path or in a body, is ErrNotFound (existence is not revealed); a
// visible row the actor may not change is ErrForbidden; a visible row in the wrong relation (a category of
// another Household…) is ErrInvalid. Money is money.Amount throughout (ADR 0001).
package ledger

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Errors callers map to responses.
var (
	ErrNotFound  = errors.New("not found")
	ErrForbidden = errors.New("forbidden")
	// ErrInvalid wraps an input that breaks a rule (the message names it).
	ErrInvalid = errors.New("invalid input")
	// ErrConflict wraps a change refused because of the current state (a category cycle, the last admin…).
	ErrConflict = errors.New("conflict")
	// ErrCurrencyMismatch: an amount's currency differs from its Account's.
	ErrCurrencyMismatch = errors.New("currency mismatch")
	// ErrRateLimited: too many attempts recently (Household invitations).
	ErrRateLimited = errors.New("rate limited")
	// ErrTooManyItems: a listing would exceed its cap (Due items: MaxDueItems); narrow the request.
	ErrTooManyItems = errors.New("too many items")
	// ErrCapsExist: a Household's Reference currency cannot change while it has Caps.
	ErrCapsExist = errors.New("caps exist")
)

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, a...)...)
}

// errTooLarge refuses an amount beyond money.MaxEntry.
var errTooLarge = invalid("amount: at most %d minor units, either way", int64(money.MaxEntry))

func conflict(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrConflict}, a...)...)
}

// notFound turns the store's ErrNotFound into the ledger's.
func notFound(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return ErrNotFound
	}
	return err
}

// Options are the ledger's settings.
type Options struct {
	Now func() time.Time // default time.Now
	// Zone is the time zone of a Household that has none, and of a User without Household (default UTC).
	Zone *time.Location
}

// Service is the ledger.
type Service struct {
	st       *store.Store
	now      func() time.Time
	zone     *time.Location
	invites  *window
	applies  *window
	edits    *window
	previews *window
}

// New is a ledger on st.
func New(st *store.Store, o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Zone == nil {
		o.Zone = time.UTC
	}
	return &Service{st: st, now: o.Now, zone: o.Zone, invites: newWindow(invitesPerWindow, invitesWindow), applies: newWindow(appliesPerWindow, appliesWindow),
		edits: newWindow(editsPerWindow, appliesWindow), previews: newWindow(previewsPerWindow, appliesWindow)}
}

// newID is time-ordered (UUIDv7), so audit rows sort by creation.
func newID() string { return uuid.Must(uuid.NewV7()).String() }

// scope is what one actor may see: themselves and their Households with their role. Every visibility check,
// and the SQL predicates of lists, come from here.
type scope struct {
	l     store.Ledger
	actor string
	roles map[string]Role
	clock clock // what day it is in each tree: rates of a later date are those of today
}

func (s *Service) scopeOf(ctx context.Context, l store.Ledger, actor string) (scope, error) {
	ms, err := l.Memberships(ctx, actor)
	sc := scope{l: l, actor: actor, roles: map[string]Role{}}
	for _, m := range ms {
		sc.roles[m.HouseholdID] = Role(m.Role)
	}
	if err != nil {
		return sc, err
	}
	sc.clock, err = s.clock(ctx, l, actor)
	return sc, err
}

// read runs fn with the actor's scope on the read pool.
func (s *Service) read(ctx context.Context, actor string, fn func(scope) error) error {
	sc, err := s.scopeOf(ctx, s.st.LedgerRead(), actor)
	if err != nil {
		return err
	}
	return fn(sc)
}

// write runs fn with the actor's scope in one write transaction.
func (s *Service) write(ctx context.Context, actor string, fn func(scope) error) error {
	return s.st.LedgerWrite(ctx, func(l store.Ledger) error {
		sc, err := s.scopeOf(ctx, l, actor)
		if err != nil {
			return err
		}
		return fn(sc)
	})
}

func (sc scope) householdIDs() []string {
	ids := make([]string, 0, len(sc.roles))
	for h := range sc.roles {
		ids = append(ids, h)
	}
	sort.Strings(ids)
	return ids
}

// member is nil when the actor is a Member of householdID, ErrNotFound otherwise.
func (sc scope) member(householdID string) error {
	if _, ok := sc.roles[householdID]; !ok {
		return ErrNotFound
	}
	return nil
}

// admin is like member, plus ErrForbidden for a Member who is not a Household admin.
func (sc scope) admin(householdID string) error {
	r, ok := sc.roles[householdID]
	switch {
	case !ok:
		return ErrNotFound
	case r != RoleAdmin:
		return ErrForbidden
	}
	return nil
}

func (sc scope) seesAccount(owner, household string) bool {
	return owner == sc.actor || (household != "" && sc.member(household) == nil)
}

func (sc scope) seesLine(owner, household string) bool {
	return owner == sc.actor || (owner == "" && household != "" && sc.member(household) == nil)
}

// account reads an Account the actor can see (deleted ones only withDeleted).
func (sc scope) account(ctx context.Context, id string, withDeleted bool) (store.AccountRow, error) {
	a, err := sc.l.Account(ctx, id)
	switch {
	case err != nil:
		return a, notFound(err)
	case a.DeletedAt != 0 && !withDeleted, !sc.seesAccount(a.OwnerUserID, a.HouseholdID):
		return a, ErrNotFound
	}
	return a, nil
}

// line reads a Transaction the actor can see (deleted ones only withDeleted).
func (sc scope) line(ctx context.Context, id string, withDeleted bool) (store.TransactionRow, error) {
	t, err := sc.l.Transaction(ctx, id)
	switch {
	case err != nil:
		return t, notFound(err)
	case t.DeletedAt != 0 && !withDeleted, !sc.seesLine(t.OwnerUserID, t.HouseholdID):
		return t, ErrNotFound
	}
	return t, nil
}

// category reads a Category the actor can use: one of their Households', or their own personal one.
func (sc scope) category(ctx context.Context, id string) (store.CategoryRow, error) {
	c, err := sc.l.Category(ctx, id)
	switch {
	case err != nil:
		return c, notFound(err)
	case c.HouseholdID == "" && c.OwnerUserID != sc.actor, c.HouseholdID != "" && sc.member(c.HouseholdID) != nil:
		return c, ErrNotFound
	}
	return c, nil
}

// filter is the list predicate: the actor's own lines and the Shared lines of their Households.
func (sc scope) filter() store.TransactionFilter {
	return store.TransactionFilter{OwnerUserID: sc.actor, SharedHouseholdIDs: sc.householdIDs()}
}

// window allows max events per key in a sliding window, in memory (a restart forgets everything).
type window struct {
	mu     sync.Mutex
	max    int
	period time.Duration
	events map[string][]time.Time
}

func newWindow(max int, period time.Duration) *window {
	return &window{max: max, period: period, events: map[string][]time.Time{}}
}

// reserve records an event for key at now unless key already has max events in the window. release takes the
// event back (for an attempt that failed).
func (w *window) reserve(key string, now time.Time) (release func(), ok bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	kept := w.events[key][:0]
	for _, t := range w.events[key] {
		if now.Sub(t) < w.period {
			kept = append(kept, t)
		}
	}
	if len(kept) >= w.max {
		w.events[key] = kept
		return nil, false
	}
	w.events[key] = append(kept, now)
	return func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		ev := w.events[key]
		for i := len(ev) - 1; i >= 0; i-- {
			if ev[i].Equal(now) {
				w.events[key] = append(ev[:i], ev[i+1:]...)
				return
			}
		}
	}, true
}
