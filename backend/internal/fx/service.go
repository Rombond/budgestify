package fx

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/Rombond/budgestify/backend/internal/store"
)

// RefreshInterval is how often the background loop asks the sources for new rates.
const RefreshInterval = 12 * time.Hour

// RetryInterval is how soon the loop retries after a failed fetch.
const RetryInterval = 15 * time.Minute

// BackfillFrom is the first date fetched when a source has nothing stored yet.
const BackfillFrom = "2017-01-01"

// overlapDays are re-fetched on every refresh, so a late correction of the last days is picked up.
const overlapDays = 7

// Source is a provider of automatic rates. Fetch returns every observation from since ("YYYY-MM-DD") on.
// Implementations in fxhttp call the real services; tests use Fake.
type Source interface {
	Name() string
	Fetch(ctx context.Context, since string) ([]Observation, error)
}

// Service stores the automatic rates fetched from its Sources.
type Service struct {
	st      *store.Store
	sources []Source
	now     func() time.Time
}

// Options configure a Service. Sources may be empty (fetching off: Refresh does nothing).
type Options struct {
	Sources []Source
	Now     func() time.Time // default time.Now
}

// New is an fx service on st.
func New(st *store.Store, o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Service{st: st, sources: o.Sources, now: o.Now}
}

// Enabled reports whether any source is configured.
func (s *Service) Enabled() bool { return len(s.sources) > 0 }

// Rate is Resolve over the stored rates: the rate converting from into to on date, for a Household
// (householdID "": automatic rates only).
func (s *Service) Rate(ctx context.Context, householdID, from, to, date string) (Quote, error) {
	return Resolve(ctx, StoreReader{L: s.st.LedgerRead()}, householdID, from, to, date)
}

// Refresh fetches each source from its latest stored date (less a few days), or from BackfillFrom, and stores
// what it got. A failing source does not stop the others; the errors are joined.
func (s *Service) Refresh(ctx context.Context) error {
	var failed []error
	for _, src := range s.sources {
		if err := s.refresh(ctx, src); err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", src.Name(), err))
		}
	}
	return errors.Join(failed...)
}

func (s *Service) refresh(ctx context.Context, src Source) error {
	since := BackfillFrom
	last, err := s.st.LatestFXDate(ctx, src.Name())
	if err != nil {
		return err
	}
	if last != "" {
		d, err := time.Parse("2006-01-02", last)
		if err != nil {
			return err
		}
		since = d.AddDate(0, 0, -overlapDays).Format("2006-01-02")
	}
	obs, err := src.Fetch(ctx, since)
	if err != nil {
		return err
	}
	rows := make([]store.FXRateRow, 0, len(obs))
	today := s.now().UTC().Format("2006-01-02")
	for _, o := range obs {
		// both providers publish EUR/CAD: the Bank of Canada owns every CAD pair, so the two never overwrite
		if src.Name() != SourceBoC && (o.From == "CAD" || o.To == "CAD") {
			continue
		}
		if o.Date > today || o.From == o.To || o.From == "" || o.To == "" {
			continue
		}
		rows = append(rows, store.FXRateRow{Date: o.Date, From: o.From, To: o.To, Rate: o.Rate, Source: src.Name()})
	}
	slog.InfoContext(ctx, "fx rates fetched", "source", src.Name(), "rates", len(rows))
	return s.st.PutFXRates(ctx, rows)
}
