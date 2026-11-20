package ledger

import (
	"context"
	"encoding/json"
	"time"

	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// AuditEntry is one change of an Account or a Transaction. Before and After are versioned JSON snapshots
// (`"v": 1`); either is nil when absent (Before on create) or hidden from the actor.
type AuditEntry struct {
	ID         string
	EntityType string // account | transaction
	EntityID   string
	Action     string // create | update | delete
	ActorID    string
	At         time.Time
	Before     json.RawMessage
	After      json.RawMessage
}

// lineSnapshot is the stored form of a Transaction in the audit trail. Never change a field's meaning: add
// fields, or bump V.
type lineSnapshot struct {
	V                    int          `json:"v"`
	AccountID            string       `json:"accountId"`
	Amount               money.Amount `json:"amount"`
	Date                 string       `json:"date"`
	Description          string       `json:"description"`
	HouseholdID          string       `json:"householdId,omitempty"`
	OwnerUserID          string       `json:"ownerUserId,omitempty"`
	PersonalChargeUserID string       `json:"personalChargeUserId,omitempty"`
	CategoryID           string       `json:"categoryId,omitempty"`
	CategorySource       string       `json:"categorySource,omitempty"` // absent in v1 entries written before ADR 0016
	Note                 string       `json:"note"`
	Tags                 []string     `json:"tags"`
	TransferID           string       `json:"transferId,omitempty"`
	Rate                 string       `json:"rate,omitempty"`
	DeletedAt            int64        `json:"deletedAt,omitempty"` // unix seconds
}

func lineSnap(r store.TransactionRow) lineSnapshot {
	amt, _ := money.New(r.AmountMinor, r.Currency)
	tags := r.Tags
	if tags == nil {
		tags = []string{}
	}
	return lineSnapshot{V: 1, AccountID: r.AccountID, Amount: amt, Date: r.Date, Description: r.Description,
		HouseholdID: r.HouseholdID, OwnerUserID: r.OwnerUserID, PersonalChargeUserID: r.ChargedUserID,
		CategoryID: r.CategoryID, CategorySource: r.CategorySource, Note: r.Note, Tags: tags, TransferID: r.TransferID, Rate: r.Rate, DeletedAt: r.DeletedAt}
}

// accountSnapshot is the stored form of an Account in the audit trail (same rules as lineSnapshot).
type accountSnapshot struct {
	V                 int          `json:"v"`
	OwnerUserID       string       `json:"ownerUserId,omitempty"`
	HouseholdID       string       `json:"householdId,omitempty"`
	Name              string       `json:"name"`
	Type              string       `json:"type"`
	InvestmentSubtype string       `json:"investmentSubtype,omitempty"`
	OpeningBalance    money.Amount `json:"openingBalance"`
	Hidden            bool         `json:"hidden"`
	Archived          bool         `json:"archived"`
	Color             string       `json:"color,omitempty"`
	Icon              string       `json:"icon,omitempty"`
	DeletedAt         int64        `json:"deletedAt,omitempty"`
	// Source says why the opening balance changed when it was anchored to the Bank balance (ADR 0018).
	Source string `json:"source,omitempty"`
}

func accountSnap(r store.AccountRow) accountSnapshot {
	ob, _ := money.New(r.OpeningBalanceMinor, r.Currency)
	return accountSnapshot{V: 1, OwnerUserID: r.OwnerUserID, HouseholdID: r.HouseholdID, Name: r.Name, Type: r.Type,
		InvestmentSubtype: r.InvestmentSubtype, OpeningBalance: ob, Hidden: r.Hidden, Archived: r.Archived, Color: r.Color, Icon: r.Icon, DeletedAt: r.DeletedAt}
}

// audit writes one audit row; before/after are snapshots or nil.
func (s *Service) audit(ctx context.Context, sc scope, entityType, entityID, action string, before, after any) error {
	snap := func(v any) string {
		if v == nil {
			return ""
		}
		b, err := json.Marshal(v)
		if err != nil {
			panic(err) // snapshots always marshal
		}
		return string(b)
	}
	return sc.l.InsertAudit(ctx, store.AuditRow{ID: newID(), EntityType: entityType, EntityID: entityID, Action: action,
		ActorID: sc.actor, At: s.now().Unix(), Before: snap(before), After: snap(after)})
}

func entryOf(r store.AuditRow) AuditEntry {
	e := AuditEntry{ID: r.ID, EntityType: r.EntityType, EntityID: r.EntityID, Action: r.Action, ActorID: r.ActorID,
		At: time.Unix(r.At, 0).UTC()}
	if r.Before != "" {
		e.Before = json.RawMessage(r.Before)
	}
	if r.After != "" {
		e.After = json.RawMessage(r.After)
	}
	return e
}

// AccountHistory is the audit trail of an Account the actor can see (deleted ones included), newest first.
func (s *Service) AccountHistory(ctx context.Context, actor, id string) ([]AuditEntry, error) {
	var out []AuditEntry
	err := s.read(ctx, actor, func(sc scope) error {
		if _, err := sc.account(ctx, id, true); err != nil {
			return err
		}
		rows, err := sc.l.Audit(ctx, "account", id)
		// a snapshot is shown only if the actor sees an Account with that owner today, so an Account moved
		// between owners never reveals what it was to those who could not see it then
		for _, r := range rows {
			e := entryOf(r)
			if !sc.seesAccountSnapshot(&e.Before) {
				e.Before = nil
			}
			if !sc.seesAccountSnapshot(&e.After) {
				e.After = nil
			}
			if e.Before != nil || e.After != nil {
				out = append(out, e)
			}
		}
		return err
	})
	return out, err
}

// TransactionHistory is the audit trail of a Transaction (deleted ones included), newest first. Each snapshot
// is shown only if the actor sees a line with that snapshot's owner and Household today, so a line moved
// between Households never reveals one Household's version to the other. Entries with neither side visible
// are left out; with none left, ErrNotFound.
func (s *Service) TransactionHistory(ctx context.Context, actor, id string) ([]AuditEntry, error) {
	var out []AuditEntry
	err := s.read(ctx, actor, func(sc scope) error {
		rows, err := sc.l.Audit(ctx, "transaction", id)
		if err != nil {
			return err
		}
		visible := func(raw json.RawMessage) json.RawMessage {
			var v lineSnapshot
			if raw == nil || json.Unmarshal(raw, &v) != nil || !sc.seesLine(v.OwnerUserID, v.HouseholdID) {
				return nil
			}
			return raw
		}
		for _, r := range rows {
			e := entryOf(r)
			e.Before, e.After = visible(e.Before), visible(e.After)
			if e.Before != nil || e.After != nil {
				out = append(out, e)
			}
		}
		if len(out) == 0 {
			return ErrNotFound
		}
		return nil
	})
	return out, err
}

// seesAccountSnapshot reports whether the actor sees an Account owned like snap (nil: nothing to hide).
func (sc scope) seesAccountSnapshot(snap *json.RawMessage) bool {
	if *snap == nil {
		return false
	}
	var a accountSnapshot
	if json.Unmarshal(*snap, &a) != nil {
		return false
	}
	return sc.seesAccount(a.OwnerUserID, a.HouseholdID)
}
