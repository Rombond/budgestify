package ledger

import (
	"context"
	"errors"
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
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// HouseholdInput creates or updates a Household.
type HouseholdInput struct {
	Name              string
	ReferenceCurrency string
}

// Member is a User within a Household.
type Member struct {
	HouseholdID string
	UserID      string
	Login       string
	DisplayName string
	Role        Role
	JoinedAt    time.Time
}

// HouseholdInvitation is a pending offer to join a Household, as its invitee sees it.
type HouseholdInvitation struct {
	ID            string
	HouseholdID   string
	HouseholdName string
	InvitedByName string
	Role          Role
	CreatedAt     time.Time
}

func householdOf(r store.HouseholdRow) Household {
	return Household{ID: r.ID, Name: r.Name, ReferenceCurrency: r.ReferenceCurrency,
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
		CreatedBy: actor, CreatedAt: now, UpdatedAt: now}
	err := s.write(ctx, actor, func(sc scope) error {
		if err := sc.l.InsertHousehold(ctx, row); err != nil {
			return err
		}
		if err := sc.l.InsertMember(ctx, store.MemberRow{HouseholdID: row.ID, UserID: actor, Role: string(RoleAdmin), CreatedAt: now}); err != nil {
			return err
		}
		locale, err := sc.l.UserLocale(ctx, actor)
		if err != nil {
			return err
		}
		return seedCategories(ctx, sc.l, locale, row.ID, "", now)
	})
	return householdOf(row), err
}

// Households lists the Households actor is a Member of, by name.
func (s *Service) Households(ctx context.Context, actor string) ([]Household, error) {
	rows, err := s.st.LedgerRead().HouseholdsOf(ctx, actor)
	out := make([]Household, 0, len(rows))
	for _, r := range rows {
		out = append(out, householdOf(r))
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
	return householdOf(r), err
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
		row.Name, row.ReferenceCurrency, row.UpdatedAt = strings.TrimSpace(in.Name), in.ReferenceCurrency, s.now().Unix()
		return sc.l.UpdateHousehold(ctx, row)
	})
	return householdOf(row), err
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

// InviteMember invites the User with this login (case ignored) to a Household (Household admins). The answer
// is the same whether the login exists, is already a Member or already invited: nothing about Users leaks.
// The User joins only by accepting.
func (s *Service) InviteMember(ctx context.Context, actor, householdID, login string, role Role) error {
	if !role.valid() {
		return invalid("role")
	}
	return s.write(ctx, actor, func(sc scope) error {
		if err := sc.admin(householdID); err != nil {
			return err
		}
		uid, err := sc.l.UserIDByLogin(ctx, login)
		if errors.Is(err, store.ErrNotFound) {
			return nil
		} else if err != nil {
			return err
		}
		if _, err := sc.l.Member(ctx, householdID, uid); err == nil {
			return nil
		} else if !errors.Is(err, store.ErrNotFound) {
			return err
		}
		pending, err := sc.l.HouseholdInvitations(ctx, uid, "", "pending")
		if err != nil {
			return err
		}
		for _, p := range pending {
			if p.HouseholdID == householdID {
				return nil
			}
		}
		return sc.l.InsertHouseholdInvitation(ctx, store.HouseholdInvitationRow{ID: newID(), HouseholdID: householdID,
			InviteeUserID: uid, Role: string(role), InvitedBy: actor, Status: "pending", CreatedAt: s.now().Unix()})
	})
}

// HouseholdInvitations lists actor's pending Household invitations, oldest first.
func (s *Service) HouseholdInvitations(ctx context.Context, actor string) ([]HouseholdInvitation, error) {
	rows, err := s.st.LedgerRead().HouseholdInvitations(ctx, actor, "", "pending")
	out := make([]HouseholdInvitation, 0, len(rows))
	for _, r := range rows {
		out = append(out, HouseholdInvitation{ID: r.ID, HouseholdID: r.HouseholdID, HouseholdName: r.HouseholdName,
			InvitedByName: r.InviterName, Role: Role(r.Role), CreatedAt: time.Unix(r.CreatedAt, 0).UTC()})
	}
	return out, err
}

// pendingFor reads a pending invitation addressed to actor (ErrNotFound otherwise).
func pendingFor(ctx context.Context, sc scope, id string) (store.HouseholdInvitationRow, error) {
	inv, err := sc.l.HouseholdInvitation(ctx, id)
	if err != nil {
		return inv, notFound(err)
	}
	if inv.InviteeUserID != sc.actor || inv.Status != "pending" {
		return inv, ErrNotFound
	}
	return inv, nil
}

// AcceptHouseholdInvitation makes actor a Member with the invited role.
func (s *Service) AcceptHouseholdInvitation(ctx context.Context, actor, id string) (Household, error) {
	var h store.HouseholdRow
	err := s.write(ctx, actor, func(sc scope) error {
		inv, err := pendingFor(ctx, sc, id)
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
		}
		h, err = sc.l.Household(ctx, inv.HouseholdID)
		return err
	})
	return householdOf(h), err
}

// DeclineHouseholdInvitation refuses an invitation.
func (s *Service) DeclineHouseholdInvitation(ctx context.Context, actor, id string) error {
	return s.write(ctx, actor, func(sc scope) error {
		if _, err := pendingFor(ctx, sc, id); err != nil {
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
		var err error
		m, err = sc.l.Member(ctx, householdID, userID)
		return err
	})
	return memberOf(m), err
}

// RemoveMember removes a Member (Household admins), or the actor leaves (any Member). The last admin cannot
// leave (ErrConflict). The leaver keeps their own lines and loses every line of the Household; the Shared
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
		return notFound(sc.l.DeleteMember(ctx, householdID, userID))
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
