package ledger

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Rombond/budgestify/backend/internal/store"
)

// Category classifies Transactions. It belongs to a Household, or to a User for their lines outside any
// Household, and nests to any depth.
type Category struct {
	ID          string
	HouseholdID string // "" for a personal category
	ParentID    string // "" at the top level
	SeedKey     string // stable key of a seeded default ("groceries"), "" for one a User made
	Name        string
	Children    []Category // filled by Categories only
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// CategoryInput creates or updates a Category. HouseholdID ("" = personal) is only read on create.
type CategoryInput struct {
	HouseholdID string
	ParentID    string
	Name        string
}

func categoryOf(r store.CategoryRow) Category {
	return Category{ID: r.ID, HouseholdID: r.HouseholdID, ParentID: r.ParentID, SeedKey: r.SeedKey, Name: r.Name,
		CreatedAt: time.Unix(r.CreatedAt, 0).UTC(), UpdatedAt: time.Unix(r.UpdatedAt, 0).UTC()}
}

type seed struct {
	key, parent string
	en, fr      string
}

// defaultCategories are seeded in every new Household and once for every User (personal), named in the
// creator's locale (French for "fr…", English otherwise). Parents come before children.
var defaultCategories = []seed{
	{"housing", "", "Housing", "Logement"},
	{"rent", "housing", "Rent", "Loyer"},
	{"utilities", "housing", "Utilities", "Énergie et eau"},
	{"internet_phone", "housing", "Internet and phone", "Internet et téléphone"},
	{"food", "", "Food", "Alimentation"},
	{"groceries", "food", "Groceries", "Courses"},
	{"restaurants", "food", "Restaurants", "Restaurants"},
	{"transport", "", "Transport", "Transport"},
	{"fuel", "transport", "Fuel", "Carburant"},
	{"public_transport", "transport", "Public transport", "Transports en commun"},
	{"health", "", "Health", "Santé"},
	{"insurance", "", "Insurance", "Assurances"},
	{"leisure", "", "Leisure", "Loisirs"},
	{"subscriptions", "leisure", "Subscriptions", "Abonnements"},
	{"travel", "leisure", "Travel", "Voyages"},
	{"shopping", "", "Shopping", "Achats"},
	{"income", "", "Income", "Revenus"},
	{"salary", "income", "Salary", "Salaire"},
	{"other", "", "Other", "Autre"},
}

// SeedPersonalCategories seeds a new User's personal categories. It is the store.NewUser OnCreate hook, run in
// the transaction that creates the User (registration, OIDC auto-create).
func SeedPersonalCategories(ctx context.Context, l store.Ledger, u store.User) error {
	return seedCategories(ctx, l, u.Locale, "", u.ID, u.CreatedAt)
}

// seedCategories inserts the defaults for a Household (householdID) or for a User (ownerUserID), named in
// this locale.
func seedCategories(ctx context.Context, l store.Ledger, locale, householdID, ownerUserID string, now int64) error {
	fr := strings.HasPrefix(strings.ToLower(locale), "fr")
	ids := map[string]string{}
	for _, d := range defaultCategories {
		name := d.en
		if fr {
			name = d.fr
		}
		ids[d.key] = newID()
		if err := l.InsertCategory(ctx, store.CategoryRow{ID: ids[d.key], HouseholdID: householdID,
			OwnerUserID: ownerUserID, ParentID: ids[d.parent], SeedKey: d.key, Name: name, CreatedAt: now, UpdatedAt: now}); err != nil {
			return err
		}
	}
	return nil
}

func (in CategoryInput) validName() error {
	if n := utf8.RuneCountInString(strings.TrimSpace(in.Name)); n < 1 || n > 100 {
		return invalid("name")
	}
	return nil
}

// Categories is the category tree of a Household (Members only), or actor's personal one (householdID ""),
// each level sorted by name.
func (s *Service) Categories(ctx context.Context, actor, householdID string) ([]Category, error) {
	var rows []store.CategoryRow
	err := s.read(ctx, actor, func(sc scope) error {
		if householdID != "" {
			if err := sc.member(householdID); err != nil {
				return err
			}
		}
		var err error
		rows, err = sc.l.Categories(ctx, householdID, actor)
		return err
	})
	if err != nil {
		return nil, err
	}
	children := map[string][]store.CategoryRow{}
	for _, r := range rows { // rows are sorted by name, so each level is too
		children[r.ParentID] = append(children[r.ParentID], r)
	}
	var build func(parent string) []Category
	build = func(parent string) []Category {
		var out []Category
		for _, r := range children[parent] {
			c := categoryOf(r)
			c.Children = build(r.ID)
			out = append(out, c)
		}
		return out
	}
	return build(""), nil
}

// CreateCategory adds a Category to a Household (any Member) or to actor's personal ones.
func (s *Service) CreateCategory(ctx context.Context, actor string, in CategoryInput) (Category, error) {
	if err := in.validName(); err != nil {
		return Category{}, err
	}
	now := s.now().Unix()
	row := store.CategoryRow{ID: newID(), HouseholdID: in.HouseholdID, ParentID: in.ParentID,
		Name: strings.TrimSpace(in.Name), CreatedAt: now, UpdatedAt: now}
	if in.HouseholdID == "" {
		row.OwnerUserID = actor
	}
	err := s.write(ctx, actor, func(sc scope) error {
		if in.HouseholdID != "" {
			if err := sc.member(in.HouseholdID); err != nil {
				return err
			}
		}
		if err := checkParent(ctx, sc, row); err != nil {
			return err
		}
		return sc.l.InsertCategory(ctx, row)
	})
	return categoryOf(row), err
}

// checkParent: a parent the actor cannot see is ErrNotFound; one of another Household (or personal set) is
// ErrInvalid; c itself or one of its descendants is ErrConflict.
func checkParent(ctx context.Context, sc scope, c store.CategoryRow) error {
	for id := c.ParentID; id != ""; {
		p, err := sc.category(ctx, id)
		if err != nil {
			return err
		}
		if p.ID == c.ID {
			return conflict("a category cannot be moved under itself or one of its subcategories")
		}
		if p.HouseholdID != c.HouseholdID || p.OwnerUserID != c.OwnerUserID {
			return invalid("parentId belongs to another household or set")
		}
		id = p.ParentID
	}
	return nil
}

// UpdateCategory renames a Category or moves it under another parent ("" = top level). A move under itself or
// one of its descendants is ErrConflict.
func (s *Service) UpdateCategory(ctx context.Context, actor, id string, in CategoryInput) (Category, error) {
	if err := in.validName(); err != nil {
		return Category{}, err
	}
	var row store.CategoryRow
	err := s.write(ctx, actor, func(sc scope) error {
		var err error
		if row, err = sc.category(ctx, id); err != nil {
			return err
		}
		row.Name, row.ParentID, row.UpdatedAt = strings.TrimSpace(in.Name), in.ParentID, s.now().Unix()
		if err := checkParent(ctx, sc, row); err != nil {
			return err
		}
		return notFound(sc.l.UpdateCategory(ctx, row))
	})
	return categoryOf(row), err
}

// DeleteCategory deletes a Category with no subcategory (ErrConflict otherwise). Its Transactions become
// uncategorised, each with an updated stamp and an audit row by the actor.
func (s *Service) DeleteCategory(ctx context.Context, actor, id string) error {
	return s.write(ctx, actor, func(sc scope) error {
		if _, err := sc.category(ctx, id); err != nil {
			return err
		}
		if has, err := sc.l.CategoryHasChildren(ctx, id); err != nil || has {
			if err == nil {
				err = conflict("the category has subcategories")
			}
			return err
		}
		lines, err := sc.l.TransactionsInCategory(ctx, id)
		if err != nil {
			return err
		}
		now := s.now().Unix()
		for _, before := range lines {
			after := before
			after.CategoryID, after.UpdatedAt = "", now
			if err := sc.l.UpdateTransaction(ctx, after); err != nil {
				return err
			}
			if err := s.audit(ctx, sc, "transaction", after.ID, "update", lineSnap(before), lineSnap(after)); err != nil {
				return err
			}
		}
		return notFound(sc.l.DeleteCategory(ctx, id))
	})
}
