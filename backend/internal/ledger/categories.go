package ledger

import (
	"context"
	"slices"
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
	NameCustom  bool // a seeded category a User renamed: clients show Name, otherwise they translate SeedKey
	Kind        CategoryKind
	Children    []Category // filled by Categories only
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// CategoryKind says whether a Category holds spending or income. A subcategory always has its parent's kind.
type CategoryKind string

// Category kinds.
const (
	KindExpense CategoryKind = "expense"
	KindIncome  CategoryKind = "income"
)

func (k CategoryKind) valid() bool { return k == KindExpense || k == KindIncome }

// CategoryInput creates or updates a Category. HouseholdID ("" = personal) is only read on create. Kind ""
// means expense on create and unchanged on update; under a parent it must be "" or the parent's kind (a
// subcategory takes its parent's kind, and moving a Category gives its whole subtree the new parent's kind).
type CategoryInput struct {
	HouseholdID string
	ParentID    string
	Name        string
	Kind        CategoryKind
}

func categoryOf(r store.CategoryRow) Category {
	return Category{ID: r.ID, HouseholdID: r.HouseholdID, ParentID: r.ParentID, SeedKey: r.SeedKey, Name: r.Name,
		NameCustom: r.NameCustom, Kind: CategoryKind(r.Kind), CreatedAt: time.Unix(r.CreatedAt, 0).UTC(), UpdatedAt: time.Unix(r.UpdatedAt, 0).UTC()}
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
	{"home", "housing", "Home and furniture", "Maison et ameublement"},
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
	{"personal_care", "", "Personal care", "Soins personnels"},
	{"pets", "", "Pets", "Animaux"},
	{"gifts", "", "Gifts and donations", "Cadeaux et dons"},
	{"taxes", "", "Taxes and government", "Impôts et administration"},
	{"bank_fees", "", "Bank fees", "Frais bancaires"},
	{"education", "", "Education", "Éducation"},
	{"cash", "", "Cash", "Espèces"},
	{"income", "", "Income", "Revenus"},
	{"salary", "income", "Salary", "Salaire"},
	{"other", "", "Other", "Autre"},
}

// subCategories are the subcategories the model tells apart (categorise.Guess.Sub): none is seeded, each is proposed once
// a set has enough lines for it (SubcategorySuggestions).
var subCategories = []seed{
	{"groceries/bakery", "groceries", "Bakery", "Boulangerie"},
	{"groceries/butcher", "groceries", "Butcher and fishmonger", "Boucherie et poissonnerie"},
	{"groceries/alcohol", "groceries", "Wine, beer and spirits", "Vins et alcools"},
	{"groceries/convenience", "groceries", "Convenience stores", "Dépanneurs et supérettes"},
	{"restaurants/fast_food", "restaurants", "Fast food", "Restauration rapide"},
	{"restaurants/cafe", "restaurants", "Cafés", "Cafés"},
	{"restaurants/bar", "restaurants", "Bars and nights out", "Bars et sorties"},
	{"transport/parking", "transport", "Parking", "Stationnement"},
	{"transport/taxi", "transport", "Taxi and rides", "Taxi et VTC"},
	{"transport/car_repair", "transport", "Car upkeep", "Entretien auto"},
	{"transport/car_rental", "transport", "Car rental", "Location de voiture"},
	{"health/pharmacy", "health", "Pharmacy", "Pharmacie"},
	{"health/dentist", "health", "Dentist", "Dentiste"},
	{"health/optician", "health", "Optician", "Opticien"},
	{"leisure/sport", "leisure", "Sport", "Sport"},
	{"leisure/cinema", "leisure", "Cinema, shows and museums", "Cinéma, spectacles et musées"},
	{"leisure/books", "leisure", "Books", "Livres"},
	{"leisure/games", "leisure", "Games and toys", "Jeux et jouets"},
	{"travel/hotel", "travel", "Hotels and stays", "Hôtels et séjours"},
	{"travel/flights", "travel", "Flights", "Avion"},
	{"shopping/clothes", "shopping", "Clothes and shoes", "Vêtements et chaussures"},
	{"shopping/electronics", "shopping", "Electronics", "Électronique"},
	{"home/furniture", "home", "Furniture and decoration", "Meubles et décoration"},
	{"home/diy", "home", "DIY and garden", "Bricolage et jardin"},
	{"home/services", "home", "Tradespeople and repairs", "Artisans et réparations"},
	{"personal_care/hair", "personal_care", "Hairdresser", "Coiffeur"},
	{"personal_care/beauty", "personal_care", "Beauty", "Beauté"},
	{"pets/vet", "pets", "Vet", "Vétérinaire"},
	{"education/childcare", "education", "Childcare", "Garde d’enfants"},
	{"gifts/charity", "gifts", "Charity", "Dons"},
}

func seedOf(key string) (seed, bool) {
	for _, list := range [][]seed{defaultCategories, subCategories} {
		if i := slices.IndexFunc(list, func(d seed) bool { return d.key == key }); i >= 0 {
			return list[i], true
		}
	}
	return seed{}, false
}

func (d seed) name(fr bool) string {
	if fr {
		return d.fr
	}
	return d.en
}

// SeedName is the default name of a seeded category in the locale (French for "fr…", English otherwise); ""
// for an unknown key.
func SeedName(key, locale string) string {
	d, _ := seedOf(key)
	return d.name(strings.HasPrefix(strings.ToLower(locale), "fr"))
}

// isSeedDefault reports whether name is the English or French default of the seed. A form that sends back the
// translated label it displayed (on a move, say) is not a rename.
func isSeedDefault(key, name string) bool {
	d, ok := seedOf(key)
	return ok && (name == d.en || name == d.fr)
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
		kind := KindExpense
		if d.key == "income" || d.parent == "income" {
			kind = KindIncome
		}
		if err := l.InsertCategory(ctx, store.CategoryRow{ID: ids[d.key], HouseholdID: householdID,
			OwnerUserID: ownerUserID, ParentID: ids[d.parent], SeedKey: d.key, Name: name, Kind: string(kind),
			CreatedAt: now, UpdatedAt: now}); err != nil {
			return err
		}
	}
	return nil
}

func (in CategoryInput) validate() error {
	if n := utf8.RuneCountInString(strings.TrimSpace(in.Name)); n < 1 || n > 100 {
		return invalid("name")
	}
	if in.Kind != "" && !in.Kind.valid() {
		return invalid("kind")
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
	if err := in.validate(); err != nil {
		return Category{}, err
	}
	now := s.now().Unix()
	row := store.CategoryRow{ID: newID(), HouseholdID: in.HouseholdID, ParentID: in.ParentID,
		Name: strings.TrimSpace(in.Name), Kind: string(KindExpense), CreatedAt: now, UpdatedAt: now}
	if in.Kind != "" {
		row.Kind = string(in.Kind)
	}
	if in.HouseholdID == "" {
		row.OwnerUserID = actor
	}
	err := s.write(ctx, actor, func(sc scope) error {
		if in.HouseholdID != "" {
			if err := sc.member(in.HouseholdID); err != nil {
				return err
			}
		}
		if err := checkParent(ctx, sc, &row, in.Kind); err != nil {
			return err
		}
		return sc.l.InsertCategory(ctx, row)
	})
	return categoryOf(row), err
}

// checkParent: a parent the actor cannot see is ErrNotFound; one of another Household (or personal set) is
// ErrInvalid; c itself or one of its descendants is ErrConflict. Under a parent, c takes the parent's kind
// (a different asked kind is ErrInvalid).
func checkParent(ctx context.Context, sc scope, c *store.CategoryRow, asked CategoryKind) error {
	if c.ParentID != "" {
		p, err := sc.category(ctx, c.ParentID)
		if err != nil {
			return err
		}
		if asked != "" && string(asked) != p.Kind {
			return invalid("kind: a subcategory has its parent's kind")
		}
		c.Kind = p.Kind
	}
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
	if err := in.validate(); err != nil {
		return Category{}, err
	}
	var row store.CategoryRow
	err := s.write(ctx, actor, func(sc scope) error {
		var err error
		if row, err = sc.category(ctx, id); err != nil {
			return err
		}
		kind := row.Kind
		name := strings.TrimSpace(in.Name)
		if row.SeedKey != "" {
			// a seed's own default (either language) follows the UI language again; any other new name is custom
			if isSeedDefault(row.SeedKey, name) {
				row.NameCustom = false
			} else if name != row.Name {
				row.NameCustom = true
			}
		}
		row.Name, row.ParentID, row.UpdatedAt = name, in.ParentID, s.now().Unix()
		if in.Kind != "" {
			row.Kind = string(in.Kind)
		}
		if err := checkParent(ctx, sc, &row, in.Kind); err != nil {
			return err
		}
		if row.Kind != kind {
			if err := capGuard(ctx, sc, row, true); err != nil {
				return err
			}
		}
		if err := notFound(sc.l.UpdateCategory(ctx, row)); err != nil {
			return err
		}
		return setSubtreeKind(ctx, sc, row)
	})
	return categoryOf(row), err
}

// setSubtreeKind gives every descendant of c the kind of c.
func setSubtreeKind(ctx context.Context, sc scope, c store.CategoryRow) error {
	all, err := sc.l.Categories(ctx, c.HouseholdID, c.OwnerUserID)
	if err != nil {
		return err
	}
	children := map[string][]store.CategoryRow{}
	for _, r := range all {
		children[r.ParentID] = append(children[r.ParentID], r)
	}
	queue := children[c.ID]
	for len(queue) > 0 {
		r := queue[0]
		queue = append(queue[1:], children[r.ID]...)
		if r.Kind == c.Kind {
			continue
		}
		r.Kind = c.Kind
		if err := sc.l.UpdateCategory(ctx, r); err != nil {
			return err
		}
	}
	return nil
}

// DeleteCategory deletes a Category with no subcategory (ErrConflict otherwise). Its non-deleted Transactions
// become uncategorised, each with an updated stamp and an audit row by the actor; soft-deleted lines are
// skipped (their category is cleared by the database, their History keeps the category they had).
func (s *Service) DeleteCategory(ctx context.Context, actor, id string) error {
	return s.write(ctx, actor, func(sc scope) error {
		c, err := sc.category(ctx, id)
		if err != nil {
			return err
		}
		if err := capGuard(ctx, sc, c, false); err != nil {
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
			after.CategoryID, after.CategorySource, after.UpdatedAt = "", "", now
			if err := sc.l.UpdateTransaction(ctx, after); err != nil {
				return err
			}
			if err := s.audit(ctx, sc, "transaction", after.ID, "update", lineSnap(before), lineSnap(after)); err != nil {
				return err
			}
		}
		if err := s.uncategoriseCharges(ctx, sc, id); err != nil {
			return err
		}
		if err := s.dropCap(ctx, sc, id, false); err != nil {
			return err
		}
		return notFound(sc.l.DeleteCategory(ctx, id))
	})
}

// CategoryUsage is what deleting a Category would change: the actor's visible Transactions and the Recurring charges that
// would lose it, the Categorisation rules and the Cap that would go with it.
type CategoryUsage struct {
	Transactions, Charges, Rules int
	Capped                       bool
}

// CategoryUsage counts what uses a Category the actor can use (its subcategories not included). Other Members' private
// lines, charges and rules are not counted: they stay private.
func (s *Service) CategoryUsage(ctx context.Context, actor, id string) (CategoryUsage, error) {
	var out CategoryUsage
	err := s.readTx(ctx, actor, func(sc scope) error {
		c, err := sc.category(ctx, id)
		if err != nil {
			return err
		}
		lines, err := sc.l.TransactionsInCategory(ctx, id)
		if err != nil {
			return err
		}
		for _, t := range lines {
			if sc.seesLine(t.OwnerUserID, t.HouseholdID) {
				out.Transactions++
			}
		}
		charges, err := sc.l.RecurringChargesInCategory(ctx, id)
		if err != nil {
			return err
		}
		for _, r := range charges {
			if sc.seesLine(r.OwnerUserID, r.HouseholdID) {
				out.Charges++
			}
		}
		rules, err := sc.l.RulesInCategory(ctx, id)
		if err != nil {
			return err
		}
		for _, r := range rules {
			if sc.seesLine(r.OwnerUserID, r.HouseholdID) {
				out.Rules++
			}
		}
		caps, err := sc.l.Caps(ctx, c.HouseholdID, c.OwnerUserID)
		for _, x := range caps {
			out.Capped = out.Capped || x.CategoryID == id
		}
		return err
	})
	return out, err
}

// capGuard: changing a Household category whose Cap (or, with subtree, a Cap in its subtree) exists needs the
// Household admin role, as setting the Cap does.
func capGuard(ctx context.Context, sc scope, c store.CategoryRow, subtree bool) error {
	if c.HouseholdID == "" || sc.admin(c.HouseholdID) == nil {
		return nil
	}
	cs, err := sc.l.Caps(ctx, c.HouseholdID, "")
	if err != nil || len(cs) == 0 {
		return err
	}
	capped := map[string]bool{}
	for _, x := range cs {
		capped[x.CategoryID] = true
	}
	if capped[c.ID] {
		return ErrForbidden
	}
	if !subtree {
		return nil
	}
	all, err := sc.l.Categories(ctx, c.HouseholdID, "")
	if err != nil {
		return err
	}
	children := map[string][]string{}
	for _, r := range all {
		children[r.ParentID] = append(children[r.ParentID], r.ID)
	}
	for queue := children[c.ID]; len(queue) > 0; queue = queue[1:] {
		if capped[queue[0]] {
			return ErrForbidden
		}
		queue = append(queue, children[queue[0]]...)
	}
	return nil
}
