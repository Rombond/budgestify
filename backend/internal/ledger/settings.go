package ledger

import (
	"context"

	"github.com/Rombond/budgestify/backend/internal/categorise"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Auto-apply (ADR 0016, owner decision a): a setting per owner, a User for their personal lines or a Household
// (any Member) for its lines. Off by default. With "high", a connector import gives a new line the best Category
// suggestion when its confidence is at least AutoApplyMinConfidence, after the rules had their say.

// AutoApply modes.
type AutoApply string

const (
	AutoApplyOff  AutoApply = store.AutoApplyOff
	AutoApplyHigh AutoApply = store.AutoApplyHigh
)

// AutoApplyMinConfidence is the confidence "high" requires.
const AutoApplyMinConfidence = 90

// CategorisationSettings is what a User or Household chose. HouseholdID "" is the User's personal set.
type CategorisationSettings struct {
	HouseholdID string
	AutoApply   AutoApply
}

// CategorisationSettings reads the settings of the actor's personal set, or with householdID of that Household
// (ErrNotFound for a non-Member).
func (s *Service) CategorisationSettings(ctx context.Context, actor, householdID string) (CategorisationSettings, error) {
	out := CategorisationSettings{HouseholdID: householdID, AutoApply: AutoApplyOff}
	err := s.read(ctx, actor, func(sc scope) error {
		if householdID != "" {
			if err := sc.member(householdID); err != nil {
				return err
			}
		}
		m, err := sc.l.AutoApply(ctx, actor, householdID)
		out.AutoApply = AutoApply(m)
		return err
	})
	return out, err
}

// SetCategorisationSettings changes them (ErrInvalid for an unknown mode, ErrNotFound for a non-Member).
func (s *Service) SetCategorisationSettings(ctx context.Context, actor string, in CategorisationSettings) (CategorisationSettings, error) {
	if in.AutoApply != AutoApplyOff && in.AutoApply != AutoApplyHigh {
		return in, invalid("autoApply: off or high")
	}
	err := s.write(ctx, actor, func(sc scope) error {
		if in.HouseholdID != "" {
			if err := sc.member(in.HouseholdID); err != nil {
				return err
			}
		}
		return sc.l.SetAutoApply(ctx, newID(), actor, in.HouseholdID, string(in.AutoApply), actor, s.now().Unix())
	})
	return in, err
}

// autoApplier decides, during one import, which new lines take a suggestion on their own. It caches the settings
// and, once one set is on, the evidence of the importing User's sets.
type autoApplier struct {
	owner scope
	mode  map[string]string
	ev    map[string]*evidenceSet
}

func newAutoApplier(owner scope) *autoApplier {
	return &autoApplier{owner: owner, mode: map[string]string{}}
}

// suggest is the suggestion to write on a new line of the given category set, or nil: auto-apply off, nothing
// confident enough, or a possible Transfer.
func (a *autoApplier) suggest(ctx context.Context, household string, q categorise.Query) (*CategorySuggestion, error) {
	m, ok := a.mode[household]
	if !ok {
		var err error
		if m, err = a.owner.l.AutoApply(ctx, a.owner.actor, household); err != nil {
			return nil, err
		}
		a.mode[household] = m
	}
	if m != store.AutoApplyHigh {
		return nil, nil
	}
	if a.ev == nil {
		var err error
		if a.ev, err = a.owner.evidence(ctx, append([]string{""}, a.owner.householdIDs()...)); err != nil {
			return nil, err
		}
	}
	es := a.ev[household]
	if es == nil {
		return nil, nil
	}
	r := categorise.Suggest(q, es.ev, es.seeds)
	if r.PossibleTransfer || r.Best == nil || r.Best.Confidence < AutoApplyMinConfidence {
		return nil, nil
	}
	return r.Best, nil
}
