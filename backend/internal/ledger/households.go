package ledger

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Role is a Member's role in a Household.
type Role string

// Member roles. Household admins manage the Household (Members, joint Accounts, name); every Member records
// lines.
const (
	RoleAdmin  Role = "admin"
	RoleMember Role = "member"
)

func (r Role) valid() bool { return r == RoleAdmin || r == RoleMember }

// Household is a group of Members sharing a budget.
type Household struct {
	ID                string
	Name              string
	ReferenceCurrency string
	Kind              HouseholdKind
	Timezone          string // IANA name; the server's default when none was chosen
	Archived          bool
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// HouseholdInput creates or updates a Household.
type HouseholdInput struct {
	Name              string
	ReferenceCurrency string
	// Kind: "" is home on create and "unchanged" on update; a Household's kind never changes.
	Kind HouseholdKind
	// Timezone is an IANA name; "" is the server's default on create and "unchanged" on update.
	Timezone string
	// Archived nil is unchanged on update, and not archived on create.
	Archived *bool
}

// HouseholdKind tells a home Household from a trip (which may have Guests and a payer without an Account).
type HouseholdKind string

// Household kinds.
const (
	KindHome HouseholdKind = "home"
	KindTrip HouseholdKind = "trip"
)

// Member is a User within a Household.
type Member struct {
	HouseholdID string
	UserID      string
	Login       string
	DisplayName string
	Role        Role
	JoinedAt    time.Time
}

// HouseholdInvitation is a live offer to join a Household (pending, unexpired, its inviter still an admin).
type HouseholdInvitation struct {
	ID            string
	HouseholdID   string
	HouseholdName string
	InvitedByName string
	InviteeLogin  string // as the admin typed it, for the Household's admins
	Role          Role
	CreatedAt     time.Time
	ExpiresAt     time.Time
	// Undelivered: the invitee declined maxDeclines times, so it was stored for the admins and never shown to them.
	Undelivered bool
	From        Date // in a trip, the first day they share; "" for its beginning
}

func (s *Service) householdOf(r store.HouseholdRow) Household {
	return Household{ID: r.ID, Name: r.Name, ReferenceCurrency: r.ReferenceCurrency, Kind: HouseholdKind(r.Kind),
		Timezone: s.zoneOf(r).String(), Archived: r.ArchivedAt != 0,
		CreatedAt: time.Unix(r.CreatedAt, 0).UTC(), UpdatedAt: time.Unix(r.UpdatedAt, 0).UTC()}
}

func memberOf(r store.MemberRow) Member {
	return Member{HouseholdID: r.HouseholdID, UserID: r.UserID, Login: r.Login, DisplayName: r.DisplayName,
		Role: Role(r.Role), JoinedAt: time.Unix(r.CreatedAt, 0).UTC()}
}

func (in HouseholdInput) validate() error {
	if n := utf8.RuneCountInString(strings.TrimSpace(in.Name)); n < 1 || n > 100 {
		return invalid("name")
	}
	if _, err := money.ParseCurrency(in.ReferenceCurrency); err != nil {
		return invalid("referenceCurrency")
	}
	if in.Kind != "" && in.Kind != KindHome && in.Kind != KindTrip {
		return invalid("kind")
	}
	if in.Timezone != "" && !validZone(in.Timezone) {
		return invalid("timezone")
	}
	return nil
}

// CreateHousehold creates a Household with actor as its admin, and seeds its default Categories (names in the
// actor's locale).
func (s *Service) CreateHousehold(ctx context.Context, actor string, in HouseholdInput) (Household, error) {
	if err := in.validate(); err != nil {
		return Household{}, err
	}
	now := s.now().Unix()
	row := store.HouseholdRow{ID: newID(), Name: strings.TrimSpace(in.Name), ReferenceCurrency: in.ReferenceCurrency,
		CreatedBy: actor, CreatedAt: now, UpdatedAt: now, Kind: string(KindHome), Timezone: in.Timezone}
	if in.Kind != "" {
		row.Kind = string(in.Kind)
	}
	err := s.write(ctx, actor, func(sc scope) error {
		if err := sc.l.InsertHousehold(ctx, row); err != nil {
			return err
		}
		if err := sc.l.InsertMember(ctx, store.MemberRow{HouseholdID: row.ID, UserID: actor, Role: string(RoleAdmin), CreatedAt: now}); err != nil {
			return err
		}
		if err := sc.l.StartPeriod(ctx, row.ID, actor, 0); err != nil { // the creator counts from the beginning
			return err
		}
		locale, err := sc.l.UserLocale(ctx, actor)
		if err != nil {
			return err
		}
		return seedCategories(ctx, sc.l, locale, row.ID, "", now)
	})
	return s.householdOf(row), err
}

// Households lists the Households actor is a Member of, by name.
func (s *Service) Households(ctx context.Context, actor string) ([]Household, error) {
	rows, err := s.st.LedgerRead().HouseholdsOf(ctx, actor)
	out := make([]Household, 0, len(rows))
	for _, r := range rows {
		out = append(out, s.householdOf(r))
	}
	return out, err
}

// Household is one Household of actor.
func (s *Service) Household(ctx context.Context, actor, id string) (Household, error) {
	var r store.HouseholdRow
	err := s.read(ctx, actor, func(sc scope) error {
		if err := sc.member(id); err != nil {
			return err
		}
		var err error
		r, err = sc.l.Household(ctx, id)
		return notFound(err)
	})
	return s.householdOf(r), err
}

// UpdateHousehold renames a Household or changes its Reference currency (Household admins).
func (s *Service) UpdateHousehold(ctx context.Context, actor, id string, in HouseholdInput) (Household, error) {
	if err := in.validate(); err != nil {
		return Household{}, err
	}
	var row store.HouseholdRow
	err := s.write(ctx, actor, func(sc scope) error {
		if err := sc.admin(id); err != nil {
			return err
		}
		var err error
		if row, err = sc.l.Household(ctx, id); err != nil {
			return notFound(err)
		}
		if in.Kind != "" && string(in.Kind) != row.Kind {
			return invalid("kind: a Household's kind cannot change")
		}
		if row.ReferenceCurrency != in.ReferenceCurrency {
			cs, err := sc.l.Caps(ctx, id, "")
			if err != nil {
				return err
			}
			if len(cs) > 0 {
				return ErrCapsExist
			}
			// forced rates convert into the old Reference currency: they mean nothing for the new one
			if err := sc.l.DeleteHouseholdFXRates(ctx, id); err != nil {
				return err
			}
		}
		row.Name, row.ReferenceCurrency, row.UpdatedAt = strings.TrimSpace(in.Name), in.ReferenceCurrency, s.now().Unix()
		if in.Timezone != "" {
			row.Timezone = in.Timezone
		}
		if in.Archived != nil && *in.Archived != (row.ArchivedAt != 0) {
			row.ArchivedAt = 0
			if *in.Archived {
				// an archived Household must not hide money owed
				b, err := sc.balances(ctx, id)
				if err != nil {
					return err
				}
				// an incomplete balance is not settled either: archiving would hide what is left out (issue #153)
				if !b.Complete {
					return fmt.Errorf("%w: the balances are incomplete", ErrBalanceNotSettled)
				}
				for _, m := range b.Members {
					if m.Net.Minor() != 0 {
						return fmt.Errorf("%w: balance of %s is %v", ErrBalanceNotSettled, m.Name, m.Net)
					}
				}
				row.ArchivedAt = s.now().Unix()
			}
		}
		return sc.l.UpdateHousehold(ctx, row)
	})
	return s.householdOf(row), err
}

// DeleteHousehold deletes a Household nothing was ever recorded in, by its only Member (ErrConflict otherwise: archive it).
func (s *Service) DeleteHousehold(ctx context.Context, actor, id string) error {
	return s.write(ctx, actor, func(sc scope) error {
		if err := sc.admin(id); err != nil {
			return err
		}
		ms, err := sc.l.Members(ctx, id)
		if err != nil {
			return err
		}
		if len(ms) > 1 {
			return conflict("the household has other members")
		}
		used, err := sc.l.HouseholdInUse(ctx, id)
		if err != nil {
			return err
		}
		if used {
			return conflict("something was recorded in the household: archive it")
		}
		return notFound(sc.l.DeleteHousehold(ctx, id))
	})
}

// Members lists a Household's Members (Members only).
func (s *Service) Members(ctx context.Context, actor, householdID string) ([]Member, error) {
	var out []Member
	err := s.read(ctx, actor, func(sc scope) error {
		if err := sc.member(householdID); err != nil {
			return err
		}
		rows, err := sc.l.Members(ctx, householdID)
		for _, r := range rows {
			out = append(out, memberOf(r))
		}
		return err
	})
	return out, err
}

// Household invitation limits.
const (
	invitationTTL = 7 * 24 * time.Hour
	// invitesPerWindow invitations per admin per invitesWindow, whatever the login (unknown ones included).
	invitesPerWindow = 20
	invitesWindow    = time.Hour
	// maxDeclines: once a User declined this many invitations of a Household, further ones are answered as
	// usual but stored as undelivered: the admins see them, the invitee never does.
	maxDeclines = 5
)

// InviteMember invites the User with this login (case ignored) to a Household (Household admins). The answer
// is the same whether the login exists, is already invited or declined too often, and so is the admins' list:
// a row with the typed login is stored in every case, but only a known User who has not declined this
// Household maxDeclines times can accept it (past that the row is undelivered). A login that is already a Member stores nothing (admins see the
// Members anyway). An admin may invite invitesPerWindow times per hour (ErrRateLimited); a failed attempt gives
// its slot back. The invitation expires after 7 days; the User joins only by accepting. In a trip they share the lines
// dated from on ("" for all, see tripStart).
func (s *Service) InviteMember(ctx context.Context, actor, householdID, login string, role Role, from Date) error {
	if !role.valid() {
		return invalid("role")
	}
	if from != "" && !from.valid() {
		return invalid("from")
	}
	var release func()
	err := s.write(ctx, actor, func(sc scope) error {
		if err := sc.admin(householdID); err != nil {
			return err
		}
		if from != "" {
			h, err := sc.l.Household(ctx, householdID)
			if err != nil {
				return notFound(err)
			}
			if HouseholdKind(h.Kind) != KindTrip {
				return invalid("from: only in a trip")
			}
			if _, err := sc.tripStart(ctx, householdID, from); err != nil {
				return err
			}
		}
		now := s.now()
		var ok bool
		if release, ok = s.invites.reserve(actor, now); !ok {
			return ErrRateLimited
		}
		live, err := sc.l.LiveInvitationsOfLogin(ctx, householdID, login, now.Unix())
		if err != nil {
			return err
		}
		uid, err := sc.l.UserIDByLogin(ctx, login)
		known := err == nil
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
		_, err = sc.l.Member(ctx, householdID, uid)
		member := known && err == nil
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
		declined, err := sc.l.DeclinedHouseholdInvitations(ctx, householdID, uid)
		if err != nil {
			return err
		}
		if member || len(live) > 0 {
			return nil
		}
		row := store.HouseholdInvitationRow{ID: newID(), HouseholdID: householdID, InviteeLogin: login,
			Role: string(role), InvitedBy: actor, Status: "pending", CreatedAt: now.Unix(),
			ExpiresAt: now.Add(invitationTTL).Unix(), JoinsFrom: string(from)}
		if known && declined < maxDeclines {
			row.InviteeUserID = uid
		} else if known {
			row.Status = "undelivered"
		}
		return sc.l.InsertHouseholdInvitation(ctx, row)
	})
	if err != nil && release != nil {
		release()
	}
	return err
}

func invitationOf(r store.HouseholdInvitationRow) HouseholdInvitation {
	return HouseholdInvitation{ID: r.ID, HouseholdID: r.HouseholdID, HouseholdName: r.HouseholdName,
		InvitedByName: r.InviterName, InviteeLogin: r.InviteeLogin, Role: Role(r.Role),
		CreatedAt: time.Unix(r.CreatedAt, 0).UTC(), ExpiresAt: time.Unix(r.ExpiresAt, 0).UTC(),
		Undelivered: r.Status == "undelivered", From: Date(r.JoinsFrom)}
}

// HouseholdInvitations lists actor's live Household invitations (pending, unexpired, inviter still an admin),
// oldest first.
func (s *Service) HouseholdInvitations(ctx context.Context, actor string) ([]HouseholdInvitation, error) {
	rows, err := s.st.LedgerRead().LiveInvitationsOfUser(ctx, actor, s.now().Unix())
	out := make([]HouseholdInvitation, 0, len(rows))
	for _, r := range rows {
		out = append(out, invitationOf(r))
	}
	return out, err
}

// SentInvitations lists a Household's live invitations (pending or undelivered), oldest first (Household admins).
func (s *Service) SentInvitations(ctx context.Context, actor, householdID string) ([]HouseholdInvitation, error) {
	out := []HouseholdInvitation{}
	err := s.read(ctx, actor, func(sc scope) error {
		if err := sc.admin(householdID); err != nil {
			return err
		}
		rows, err := sc.l.LiveInvitationsOfHousehold(ctx, householdID, s.now().Unix())
		for _, r := range rows {
			out = append(out, invitationOf(r))
		}
		return err
	})
	return out, err
}

// RevokeHouseholdInvitation withdraws a live invitation of a Household (Household admins). An invitation of
// another Household, or no longer live, is ErrNotFound.
func (s *Service) RevokeHouseholdInvitation(ctx context.Context, actor, householdID, id string) error {
	return s.write(ctx, actor, func(sc scope) error {
		if err := sc.admin(householdID); err != nil {
			return err
		}
		now := s.now().Unix()
		inv, err := sc.l.LiveSentInvitation(ctx, id, now)
		if err != nil {
			return notFound(err)
		}
		if inv.HouseholdID != householdID {
			return ErrNotFound
		}
		return sc.l.RespondHouseholdInvitation(ctx, id, "revoked", now)
	})
}

// liveFor reads a live invitation addressed to actor (ErrNotFound otherwise): pending, unexpired, and its
// inviter is still an admin of the Household.
func (s *Service) liveFor(ctx context.Context, sc scope, id string) (store.HouseholdInvitationRow, error) {
	inv, err := sc.l.LiveHouseholdInvitation(ctx, id, s.now().Unix())
	if err != nil {
		return inv, notFound(err)
	}
	if inv.InviteeUserID != sc.actor {
		return inv, ErrNotFound
	}
	return inv, nil
}

// AcceptHouseholdInvitation makes actor a Member with the invited role.
func (s *Service) AcceptHouseholdInvitation(ctx context.Context, actor, id string) (Household, error) {
	var h store.HouseholdRow
	err := s.write(ctx, actor, func(sc scope) error {
		inv, err := s.liveFor(ctx, sc, id)
		if err != nil {
			return err
		}
		now := s.now().Unix()
		if err := sc.l.RespondHouseholdInvitation(ctx, id, "accepted", now); err != nil {
			return err
		}
		if sc.member(inv.HouseholdID) != nil {
			if err := sc.l.InsertMember(ctx, store.MemberRow{HouseholdID: inv.HouseholdID, UserID: actor, Role: inv.Role, CreatedAt: now}); err != nil {
				return err
			}
			start, err := sc.joinsAt(ctx, inv.HouseholdID, Date(inv.JoinsFrom), now)
			if err != nil {
				return err
			}
			if err := sc.l.StartPeriod(ctx, inv.HouseholdID, actor, start); err != nil {
				return err
			}
		}
		h, err = sc.l.Household(ctx, inv.HouseholdID)
		return err
	})
	return s.householdOf(h), err
}

// joinsAt is when a new Member starts to count: now in a home; in a trip, on the date the admin gave, else now for
// someone who comes back and from the beginning for anyone else (see tripStart).
func (sc scope) joinsAt(ctx context.Context, householdID string, from Date, now int64) (int64, error) {
	h, err := sc.l.Household(ctx, householdID)
	if err != nil || HouseholdKind(h.Kind) != KindTrip {
		return now, err
	}
	if from != "" {
		start, err := sc.tripStart(ctx, householdID, from)
		if errors.Is(err, ErrRuleBeforeDeparture) { // someone left since the invitation
			return sc.tripStart(ctx, householdID, "")
		}
		return start, err
	}
	periods, err := sc.l.Periods(ctx, householdID)
	if err != nil {
		return 0, err
	}
	for _, pr := range periods {
		if pr.MemberID == sc.actor {
			return now, nil
		}
	}
	return sc.tripStart(ctx, householdID, "")
}

// DeclineHouseholdInvitation refuses an invitation.
func (s *Service) DeclineHouseholdInvitation(ctx context.Context, actor, id string) error {
	return s.write(ctx, actor, func(sc scope) error {
		if _, err := s.liveFor(ctx, sc, id); err != nil {
			return err
		}
		return sc.l.RespondHouseholdInvitation(ctx, id, "declined", s.now().Unix())
	})
}

// SetMemberRole changes a Member's role (Household admins). A Household always keeps an admin (ErrConflict).
func (s *Service) SetMemberRole(ctx context.Context, actor, householdID, userID string, role Role) (Member, error) {
	if !role.valid() {
		return Member{}, invalid("role")
	}
	var m store.MemberRow
	err := s.write(ctx, actor, func(sc scope) error {
		if err := sc.admin(householdID); err != nil {
			return err
		}
		if err := keepsAnAdmin(ctx, sc.l, householdID, userID, role); err != nil {
			return err
		}
		if err := sc.l.UpdateMemberRole(ctx, householdID, userID, string(role)); err != nil {
			return notFound(err)
		}
		if role != RoleAdmin { // a demoted admin's invitations die with the role, for good
			if err := sc.l.RevokeInvitationsBy(ctx, householdID, userID, s.now().Unix()); err != nil {
				return err
			}
		}
		var err error
		m, err = sc.l.Member(ctx, householdID, userID)
		return err
	})
	return memberOf(m), err
}

// RemoveMember removes a Member (Household admins), or the actor leaves (any Member). The last admin cannot
// leave (ErrConflict), nor anyone with a balance (ErrBalanceNotSettled, ErrNamedInRule). The leaver keeps their own lines and loses every line of the Household; the Shared
// lines they recorded stay with the Household.
func (s *Service) RemoveMember(ctx context.Context, actor, householdID, userID string) error {
	return s.write(ctx, actor, func(sc scope) error {
		check := sc.admin
		if userID == actor {
			check = sc.member
		}
		if err := check(householdID); err != nil {
			return err
		}
		if err := keepsAnAdmin(ctx, sc.l, householdID, userID, ""); err != nil {
			return err
		}
		if _, err := sc.l.Member(ctx, householdID, userID); err != nil {
			return notFound(err)
		}
		if err := sc.mayLeave(ctx, householdID, userID); err != nil {
			return err
		}
		if err := notFound(sc.l.DeleteMember(ctx, householdID, userID)); err != nil {
			return err
		}
		if err := sc.l.EndPeriod(ctx, householdID, userID, s.now().Unix()); err != nil {
			return err
		}
		return sc.l.RevokeInvitationsBy(ctx, householdID, userID, s.now().Unix())
	})
}

// keepsAnAdmin refuses a change that would leave the Household without an admin: userID gets role newRole
// ("" = removed).
func keepsAnAdmin(ctx context.Context, l store.Ledger, householdID, userID string, newRole Role) error {
	if newRole == RoleAdmin {
		return nil
	}
	ms, err := l.Members(ctx, householdID)
	if err != nil {
		return err
	}
	for _, m := range ms {
		if Role(m.Role) == RoleAdmin && m.UserID != userID {
			return nil
		}
	}
	return conflict("a household needs an admin")
}
