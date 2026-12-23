package ledger

import (
	"context"
	"log/slog"
	"strings"

	"github.com/Rombond/budgestify/backend/internal/categorise"
	"github.com/Rombond/budgestify/backend/internal/matching"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Automatic sorting (ADR 0021): what an import does to its new lines, done again on the lines already there. More is
// known about them later: the bank on the other side of a Transfer is connected, an Account became joint, the User
// corrected a Merchant. It never changes what a User or a rule decided, nor a line a User took back (hands_off).

// Bounds of one pass: the next one goes on.
const (
	maxSortTransfers = 5000
	maxSortLines     = 2000
)

// SortResult counts what a pass changed.
type SortResult struct {
	Transfers   int // lines recognised as Transfer legs
	Categorised int // lines given a category, or a better one
	Settled     int // Due items whose payment was found
}

// Sort is one automatic pass over the lines actor sees: Transfers first, then categories (one undoable run), then the
// payments of the Recurring charges.
func (s *Service) Sort(ctx context.Context, actor string) (SortResult, error) {
	var res SortResult
	err := s.write(ctx, actor, func(sc scope) (err error) {
		res = SortResult{}
		if res.Transfers, err = s.sortTransfers(ctx, sc); err != nil {
			return err
		}
		if res.Categorised, err = s.sortCategories(ctx, sc); err != nil {
			return err
		}
		res.Settled, err = s.sortDue(ctx, sc, nil)
		return err
	})
	return res, err
}

// sortQuietly is Sort after a change that made it worthwhile and has already succeeded: a failure is only logged, the
// next pass catches up.
func (s *Service) sortQuietly(ctx context.Context, actor string) {
	if _, err := s.Sort(context.WithoutCancel(ctx), actor); err != nil {
		slog.Warn("automatic sorting", "err", err)
	}
}

// SortAll sorts for every User, once at start: what this version knows and the previous one did not.
func (s *Service) SortAll(ctx context.Context) error {
	us, err := s.st.Users(ctx)
	if err != nil {
		return err
	}
	for _, u := range us {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		res, err := s.Sort(ctx, u.ID)
		if err != nil {
			return err
		}
		if res != (SortResult{}) {
			slog.Info("lines sorted", "transfers", res.Transfers, "categorised", res.Categorised, "settled", res.Settled)
		}
	}
	return nil
}

// sortTransfers links the lines the Connector tags as moves between Accounts to their other leg (see linkTransfer). One
// with no other leg here becomes a Transfer on its own when it surely is one: on a joint Account, when the bank names the
// account on the other side (a Member pays in or takes back: neither income nor spending of the Household); on a personal
// one, when the User already said so of a line with the same description and sign.
func (s *Service) sortTransfers(ctx context.Context, sc scope) (int, error) {
	im := &importer{owner: sc, past: true}
	pool, err := im.transferPool(ctx)
	if err != nil {
		return 0, err
	}
	rows, err := sc.l.OpenTransferLines(ctx, sc.actor, pool, maxSortTransfers)
	if err != nil || len(rows) == 0 {
		return 0, err
	}
	accs, err := sc.l.Accounts(ctx, sc.actor, sc.householdIDs())
	if err != nil {
		return 0, err
	}
	joint := map[string]bool{}
	for _, a := range accs {
		joint[a.ID] = a.HouseholdID != ""
	}
	said, err := sc.l.LoneLegDescriptions(ctx, sc.actor)
	if err != nil {
		return 0, err
	}
	bot := sc
	bot.actor = ConnectorActor
	now, n, ignored := s.now().Unix(), 0, ImportResult{}
	for _, row := range rows {
		cur, err := sc.l.Transaction(ctx, row.ID)
		if err != nil {
			return n, err
		}
		if cur.TransferID != "" { // the other leg of a line before it
			n++
			continue
		}
		if late, err := im.isClosed(ctx, cur); err != nil {
			return n, err
		} else if late {
			continue
		}
		linked, err := s.linkTransfer(ctx, bot, im, cur, now, &ignored)
		if err != nil {
			return n, err
		}
		if !linked {
			alone := joint[cur.AccountID] && matching.NamedAccount(cur.Description) != "" ||
				cur.OwnerUserID == sc.actor && said[[2]string{cur.Description, signOf(cur.AmountMinor)}]
			if !alone {
				continue
			}
			if err := s.makeLeg(ctx, bot, cur, newID(), now); err != nil {
				return n, err
			}
		}
		n++
	}
	return n, nil
}

// sortCategories gives the lines without a category the one Auto-apply finds, in one run the User can undo. A category an
// automatic path gave before gives way to what the User has since chosen for that very Merchant. A line a rule would
// take is left to the rule.
func (s *Service) sortCategories(ctx context.Context, sc scope) (int, error) {
	lines, hints, err := sc.l.SortableLines(ctx, sc.filter())
	if err != nil || len(lines) == 0 {
		return 0, err
	}
	auto, book, im := newAutoApplier(sc), newRuleBook(sc.l), &importer{owner: sc}
	bot := sc
	bot.actor = ConnectorActor
	st := &runState{actor: sc.actor, mode: RunSuggestions, kind: RunKindAuto, now: s.now().Unix()}
	for _, t := range lines {
		if st.res.Categorised == maxSortLines {
			break
		}
		if t.HouseholdID != "" && sc.member(t.HouseholdID) != nil {
			continue // their own line in a Household they left
		}
		if late, err := im.isClosed(ctx, t); err != nil {
			return 0, err
		} else if late {
			continue
		}
		h := hints[t.ID]
		sug, err := auto.suggest(ctx, t.HouseholdID, categorise.Query{MerchantKey: t.MerchantKey, Sign: signOf(t.AmountMinor),
			Primary: h.Primary, Detailed: h.Detailed, Confidence: h.Confidence, Guess: categorise.Read(t.Description)})
		if err != nil {
			return 0, err
		}
		if sug == nil || sug.CategoryID == t.CategoryID || (t.CategoryID != "" && sug.Reason != categorise.ReasonMerchantHistory) {
			continue
		}
		rule, err := book.pick(ctx, t)
		if err != nil {
			return 0, err
		}
		if rule != nil {
			continue
		}
		if err := s.change(ctx, bot, st, t, sug.CategoryID, sug.Source, ""); err != nil {
			return 0, err
		}
	}
	if st.id == "" {
		return 0, nil
	}
	return st.res.Categorised, sc.l.SetRunCounts(ctx, st.id, st.res.Categorised, 0, 0)
}

func signOf(minor int64) string {
	if minor > 0 {
		return "in"
	}
	return "out"
}

// derivedSeeds names the seeded categories in derived_versions; seedsVersion counts the times defaults were added.
const (
	derivedSeeds = "category_seeds"
	seedsVersion = 2
)

// addedSeeds are the defaults added to the sets that existed before them, with the seedsVersion that added each: one a
// User deleted since does not come back.
var addedSeeds = map[string]int{"home": 1, "personal_care": 1, "pets": 1, "gifts": 1, "taxes": 1, "bank_fees": 1, "cash": 2, "education": 2}

// AddSeeds gives the category sets of before ADR 0021 the defaults added since, once. A category the User had made under
// that name becomes the default instead of having a twin.
func (s *Service) AddSeeds(ctx context.Context) error {
	return s.st.LedgerWrite(ctx, func(l store.Ledger) error {
		v, err := l.DerivedVersion(ctx, derivedSeeds)
		if err != nil || v >= seedsVersion {
			return err
		}
		sets, err := l.CategorySets(ctx)
		if err != nil {
			return err
		}
		now := s.now().Unix()
		for _, set := range sets {
			owner, household := set[0], set[1]
			cats, err := l.Categories(ctx, household, owner)
			if err != nil {
				return err
			}
			byKey, fr := map[string]string{}, false
			for _, c := range cats {
				if c.SeedKey != "" {
					byKey[c.SeedKey] = c.ID
				}
				fr = fr || c.SeedKey == "housing" && c.Name == SeedName("housing", "fr")
			}
			if len(byKey) == 0 {
				continue // a set of the User's own making
			}
			for _, d := range defaultCategories {
				if byKey[d.key] != "" || addedSeeds[d.key] <= v {
					continue
				}
				if same := namedLike(cats, d); same != nil {
					if err := l.SetCategorySeedKey(ctx, same.ID, d.key, now); err != nil {
						return err
					}
					continue
				}
				name := d.en
				if fr {
					name = d.fr
				}
				if err := l.InsertCategory(ctx, store.CategoryRow{ID: newID(), HouseholdID: household, OwnerUserID: owner,
					ParentID: byKey[d.parent], SeedKey: d.key, Name: name, Kind: string(KindExpense), CreatedAt: now, UpdatedAt: now}); err != nil {
					return err
				}
			}
		}
		return l.SetDerivedVersion(ctx, derivedSeeds, seedsVersion, now)
	})
}

// namedLike is a User's own expense category that has the name of default d in either language.
func namedLike(cats []store.CategoryRow, d seed) *store.CategoryRow {
	for i, c := range cats {
		name := strings.TrimSpace(c.Name)
		if c.SeedKey == "" && c.Kind == string(KindExpense) && (strings.EqualFold(name, d.en) || strings.EqualFold(name, d.fr)) {
			return &cats[i]
		}
	}
	return nil
}
