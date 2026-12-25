package portfolio

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/shopspring/decimal"

	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Sources of a Price.
const (
	SourceOperation = "operation" // the price of the latest buy or sale, when no provider Price exists
	SourceCash      = "cash"      // a cash Security is worth 1
)

// RefreshInterval is how often the background job refreshes Prices and takes Net worth snapshots.
const RefreshInterval = 6 * time.Hour

// RetryInterval is how soon the job retries after a failure.
const RetryInterval = 15 * time.Minute

// overlapDays are re-fetched on every refresh, so a late correction is picked up.
const overlapDays = 7

// Security kinds.
const (
	KindStock  = "stock"
	KindETF    = "etf"
	KindFund   = "fund"
	KindCrypto = "crypto"
	KindCash   = "cash"
)

var symbolPattern = regexp.MustCompile(`^[A-Z0-9.\-=^]{1,32}$`)

var securityKinds = map[string]bool{KindStock: true, KindETF: true, KindFund: true, KindCrypto: true, KindCash: true}

// Security is a thing that can be held and has a Price.
type Security struct {
	ID, Symbol, Name, Currency, Kind string
	ISIN, CUSIP                      string // "" when unknown (a Connector reported them)
	// TradingCurrency is the currency the Security trades in when it is not Currency (ADR 0019), else "".
	TradingCurrency string
	// RefPrice is a Price the Security is known to have (its latest, from a Connector), in Currency, so a provider
	// can tell a homonym or a CDR from the right listing; "" when none. Only set when asking a provider.
	RefPrice string
	// ProviderSymbol is the listing that answered before, asked first; "" while unknown.
	ProviderSymbol string
	// Answer, when not nil, receives which listing answered. A provider with no notion of listing leaves it alone.
	Answer *Answer
}

// Answer is the listing behind a provider's Prices. Tentative: found without all the provider could ask (a failed ISIN
// search), so another one may answer next time.
type Answer struct {
	Symbol    string
	Tentative bool
}

// PricePoint is the Price of a Security on a date: Price is exact decimal text in the Security's currency. A
// Security quoted in another currency also has the close in it (TradingPrice, TradingCurrency; "" otherwise).
type PricePoint struct {
	Date, Price                   string
	TradingPrice, TradingCurrency string
}

// PriceProvider is where daily Prices come from (ADR 0014). History returns the closing Price of every day
// from since ("YYYY-MM-DD") on that the provider knows; it never invents a day. Implementations that call a
// real service live in their own package; tests use FakePrices.
type PriceProvider interface {
	Name() string
	History(ctx context.Context, sec Security, since string) ([]PricePoint, error)
}

// ErrPermanent wraps a provider failure that retrying will not fix (a bad request, a currency the provider
// quotes differently): the Security is skipped for permanentBackoff instead of failing every refresh.
var ErrPermanent = errors.New("permanent provider failure")

// permanentBackoff is how long a Security that failed permanently is left alone.
const permanentBackoff = 24 * time.Hour

// Transient failures back off per Security, doubling from transientBackoff up to maxTransientBackoff.
const (
	transientBackoff    = 15 * time.Minute
	maxTransientBackoff = 6 * time.Hour
)

// Limits: Securities fetched per refresh, and Securities one User may create per hour.
const (
	MaxFetchPerRefresh   = 200
	MaxSecuritiesPerHour = 20
)

// BackfillYears is how far back the first fetch of a Security reaches, whoever holds it and since whenever: a
// fixed window never depends on anyone's Operations.
const BackfillYears = 5

// ErrUnknownSecurity is what a PriceProvider returns for a Security it does not know: skipped, not a failure.
var ErrUnknownSecurity = errors.New("unknown security")

// FakePrices is an in-memory PriceProvider for tests and development. Series are set per symbol; Generate, when
// set, answers every day from since to Now for symbols without a series.
type FakePrices struct {
	mu       sync.Mutex
	series   map[string][]PricePoint
	Generate func(sec Security, date string) (string, bool)
	Now      func() time.Time // default time.Now
	Calls    []string         // symbols asked, in order
	Fail     error            // returned by every call when set
	FailFor  map[string]error // returned for one symbol
}

// NewFakePrices is an empty FakePrices.
func NewFakePrices() *FakePrices { return &FakePrices{series: map[string][]PricePoint{}} }

// DevPrices is the provider behind BUDGESTIFY_PRICES=fake: any symbol gets a deterministic, gently moving Price
// (nothing leaves the process).
func DevPrices() *FakePrices {
	f := NewFakePrices()
	f.Generate = func(sec Security, date string) (string, bool) {
		h := fnv.New32a()
		_, _ = h.Write([]byte(sec.Symbol))
		base := 20 + float64(h.Sum32()%18000)/100
		t, err := time.Parse(time.DateOnly, date)
		if err != nil {
			return "", false
		}
		day := float64(t.Unix() / 86400)
		return decimal.NewFromFloat(base * (1 + 0.1*math.Sin(day/17))).Round(2).String(), true
	}
	return f
}

// Set adds (or replaces) the Price of a symbol on a date.
func (f *FakePrices) Set(symbol, date, price string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	pts := f.series[symbol]
	for i := range pts {
		if pts[i].Date == date {
			pts[i].Price = price
			return
		}
	}
	f.series[symbol] = append(pts, PricePoint{Date: date, Price: price})
}

// Name implements PriceProvider.
func (f *FakePrices) Name() string { return "fake" }

// History implements PriceProvider.
func (f *FakePrices) History(_ context.Context, sec Security, since string) ([]PricePoint, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, sec.Symbol)
	if f.Fail != nil {
		return nil, f.Fail
	}
	if err := f.FailFor[sec.Symbol]; err != nil {
		return nil, err
	}
	var out []PricePoint
	for _, p := range f.series[sec.Symbol] {
		if p.Date >= since {
			out = append(out, p)
		}
	}
	if f.Generate != nil && f.series[sec.Symbol] == nil {
		now := time.Now
		if f.Now != nil {
			now = f.Now
		}
		start, err := time.Parse(time.DateOnly, since)
		if err != nil {
			return nil, err
		}
		for d := start; !d.After(now().UTC()); d = d.AddDate(0, 0, 1) {
			if p, ok := f.Generate(sec, d.Format(time.DateOnly)); ok {
				out = append(out, PricePoint{Date: d.Format(time.DateOnly), Price: p})
			}
		}
	}
	if len(out) == 0 && f.series[sec.Symbol] == nil && f.Generate == nil {
		return nil, ErrUnknownSecurity
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out, nil
}

func securityOf(r store.SecurityRow) Security {
	return Security{ID: r.ID, Symbol: r.Symbol, Name: r.Name, Currency: r.Currency, Kind: r.Kind, ISIN: r.ISIN, CUSIP: r.CUSIP,
		TradingCurrency: r.TradingCurrency, ProviderSymbol: r.ProviderSymbol}
}

// RefreshPrices asks the provider for the Prices of every held Security, from its newest stored Price (less a
// few days) or from its first Operation. A failing or unknown Security does not stop the others; the errors
// are joined. Without a provider it does nothing.
func (s *Service) RefreshPrices(ctx context.Context) error {
	if s.prices == nil {
		return nil
	}
	l := s.st.LedgerRead()
	held, err := l.HeldSecurities(ctx)
	if err != nil {
		return err
	}
	// the Securities not asked for longest go first; at most MaxFetchPerRefresh per run
	var todo []store.SecurityRow
	for _, row := range held {
		if row.Kind != KindCash && !s.backedOff(row.ID) {
			todo = append(todo, row)
		}
	}
	s.backoffMu.Lock()
	sort.SliceStable(todo, func(i, j int) bool { return s.backoff[todo[i].ID].last.Before(s.backoff[todo[j].ID].last) })
	s.backoffMu.Unlock()
	if len(todo) > MaxFetchPerRefresh {
		todo = todo[:MaxFetchPerRefresh]
	}
	var failed []error
	for _, row := range todo {
		if !s.claimFetch(row.ID, false) {
			continue // a page visit is fetching it right now
		}
		err := s.noteFetch(ctx, row, s.refreshOne(ctx, l, row))
		s.releaseFetch(row.ID, false)
		if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", row.Symbol, err))
		}
	}
	// one Security failing is its own backoff's business; the whole job is only reported (and retried soon) when
	// the provider failed for every Security it was asked about
	if len(failed) > 0 && len(failed) == len(todo) {
		return errors.Join(failed...)
	}
	return nil
}

// noteFetch records the outcome of fetching one Security's Prices in its backoff; it returns err only when the
// failure is transient (worth reporting and retrying).
func (s *Service) noteFetch(ctx context.Context, row store.SecurityRow, err error) error {
	now := s.now()
	s.backoffMu.Lock()
	defer s.backoffMu.Unlock()
	st := s.backoff[row.ID]
	st.last = now
	var out error
	switch {
	case err == nil:
		st.fails, st.until = 0, time.Time{}
	case errors.Is(err, ErrUnknownSecurity) || errors.Is(err, ErrPermanent):
		// not worth a quick retry (and not worth failing the others): leave it alone for a day
		slog.WarnContext(ctx, "security prices skipped", "symbol", row.Symbol, "for", permanentBackoff.String(), "err", err)
		st.until = now.Add(permanentBackoff)
	default:
		st.fails++
		wait := transientBackoff << min(st.fails-1, 5)
		wait = min(wait, maxTransientBackoff)
		st.until = now.Add(wait)
		slog.WarnContext(ctx, "security prices failed", "symbol", row.Symbol, "retry_in", wait.String(), "err", err)
		out = err
	}
	s.backoff[row.ID] = st
	return out
}

func (s *Service) backedOff(id string) bool {
	s.backoffMu.Lock()
	defer s.backoffMu.Unlock()
	return s.now().Before(s.backoff[id].until)
}

func (s *Service) refreshOne(ctx context.Context, l store.Ledger, row store.SecurityRow) error {
	since, err := l.LatestPriceDate(ctx, row.ID)
	if err != nil {
		return err
	}
	// a Security the running provider never backfilled (only a Connector's snapshot Prices, say) gets the whole window
	done, err := l.PriceBackfilled(ctx, row.ID, s.prices.Name())
	if err != nil {
		return err
	}
	full := !done
	if since != "" && done {
		d, err := time.Parse(time.DateOnly, since)
		if err != nil {
			return err
		}
		since = d.AddDate(0, 0, -overlapDays).Format(time.DateOnly)
	} else {
		since = s.now().UTC().AddDate(-BackfillYears, 0, 0).Format(time.DateOnly)
	}
	sec := securityOf(row)
	if sec.RefPrice, err = l.LatestConnectorPrice(ctx, row.ID); err != nil {
		return err
	}
	var answer Answer
	sec.Answer = &answer
	pts, err := s.prices.History(ctx, sec, since)
	if err != nil {
		return err
	}
	// another listing answered than the one the stored history came from, or nobody knows which one that was: its
	// whole window replaces that history, so the chart and the day change never join two listings
	relisted := answer.Symbol != "" && answer.Symbol != row.ProviderSymbol
	if relisted && !full {
		full, since = true, s.now().UTC().AddDate(-BackfillYears, 0, 0).Format(time.DateOnly)
		if pts, err = s.prices.History(ctx, sec, since); err != nil {
			return err
		}
	}
	trading := ""
	if len(pts) > 0 {
		trading = pts[len(pts)-1].TradingCurrency
	}
	today := s.utcToday()
	rows := make([]store.PriceRow, 0, len(pts))
	for _, p := range pts {
		if _, err := parsePositive("price", p.Price); !validDate(p.Date) || p.Date > today || err != nil {
			continue // not a date of the past, or a price outside what the column and the arithmetic take
		}
		rows = append(rows, store.PriceRow{SecurityID: row.ID, Date: p.Date, Price: p.Price, Source: s.prices.Name(),
			TradingPrice: p.TradingPrice})
	}
	slog.InfoContext(ctx, "security prices fetched", "source", s.prices.Name(), "symbol", row.Symbol, "prices", len(rows))
	return s.st.LedgerWrite(ctx, func(w store.Ledger) error {
		if len(pts) > 0 && trading != row.TradingCurrency {
			if err := w.SetTradingCurrency(ctx, row.ID, trading); err != nil {
				return err
			}
			// another listing answered than the one the stored history came from (a CDR, a TSX homonym): drop that
			// history, so the chart and the day change never join two listings; a short fetch is completed by the
			// next refresh, which fetches the whole window again
			if err := w.ForgetProviderPrices(ctx, row.ID, s.prices.Name()); err != nil {
				return err
			}
		}
		if relisted && len(pts) > 0 {
			if err := w.ForgetProviderPrices(ctx, row.ID, s.prices.Name()); err != nil {
				return err
			}
			symbol := answer.Symbol
			if answer.Tentative {
				symbol = "" // asked again next time
			}
			if err := w.SetProviderSymbol(ctx, row.ID, symbol); err != nil {
				return err
			}
		}
		// the snapshot that came before the trading currency was known: its costs carry the same wrong label as its price
		if n := len(pts); n > 0 && trading != "" && mislabelled(sec.RefPrice, pts[n-1].Price, pts[n-1].TradingPrice) && sameDigits(row.Currency, trading) {
			if err := w.RelabelFedCosts(ctx, row.ID, row.Currency, trading); err != nil {
				return err
			}
		}
		if err := w.PutPrices(ctx, rows); err != nil {
			return err
		}
		if full && !answer.Tentative {
			return w.MarkPriceBackfilled(ctx, row.ID, s.prices.Name(), since, s.now().Unix())
		}
		return nil
	})
}

// Price is what one unit of a Security was worth on or before a date.
type Price struct {
	Date, Price, Source string
	TradingPrice        string // the close in the Security's quote currency (ADR 0019), "" when it has none
}

// PriceHistory lists the stored Prices of a Security from..to ("" for open), oldest first. Prices are shared
// data but reveal what is held, so only a Security with an Operation in an Account the actor can see is
// answered (404 otherwise, as for an unknown one).
func (s *Service) PriceHistory(ctx context.Context, actor, security, from, to string) ([]Price, error) {
	if (from != "" && !validDate(from)) || (to != "" && !validDate(to)) {
		return nil, invalid("from and to are dates YYYY-MM-DD")
	}
	accounts, err := s.led.Accounts(ctx, actor)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(accounts))
	for i, a := range accounts {
		ids[i] = a.ID
	}
	l := s.st.LedgerRead()
	if used, err := l.SecurityInAccounts(ctx, ids, security); err != nil || !used {
		if err == nil {
			err = ledger.ErrNotFound
		}
		return nil, err
	}
	// the oldest date must not reveal when anyone first held the Security: the fetch window is the floor
	if floor := s.now().UTC().AddDate(-BackfillYears, 0, 0).Format(time.DateOnly); from < floor {
		from = floor
	}
	rows, err := l.Prices(ctx, security, from, to)
	out := make([]Price, 0, len(rows))
	for _, r := range rows {
		out = append(out, Price{Date: r.Date, Price: r.Price, Source: r.Source, TradingPrice: r.TradingPrice})
	}
	return out, err
}

// priceOn is the Price of a Security on date for valuing Positions of the given Accounts: the latest stored
// Price on or before date, else the price of the latest buy or sale in those Accounts, else 1 for cash.
func priceOn(ctx context.Context, l store.Ledger, sec store.SecurityRow, accountIDs []string, date string) (Price, bool, error) {
	p, err := l.PriceOnOrBefore(ctx, sec.ID, date)
	if err == nil {
		return Price{Date: p.Date, Price: p.Price, Source: p.Source, TradingPrice: p.TradingPrice}, true, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return Price{}, false, err
	}
	op, err := l.LastTradeOnOrBefore(ctx, accountIDs, sec.ID, date)
	switch {
	case err == nil:
		return Price{Date: op.Date, Price: op.Price, Source: SourceOperation}, true, nil
	case !errors.Is(err, store.ErrNotFound):
		return Price{}, false, err
	case sec.Kind == KindCash:
		return Price{Date: date, Price: "1", Source: SourceCash}, true, nil
	}
	return Price{}, false, nil
}

// --- Securities

// SecurityInput creates a Security.
type SecurityInput struct {
	Symbol, Name, Currency, Kind string
}

// CreateSecurity adds a Security of actor's own (ErrConflict when they have one with that symbol, currency and kind). Used
// on a joint Account it becomes the Household's (see accountSecurity). The symbol is stored upper-case.
func (s *Service) CreateSecurity(ctx context.Context, actor string, in SecurityInput) (Security, error) {
	sym := upper(in.Symbol)
	name := strings.TrimSpace(in.Name)
	switch {
	case !symbolPattern.MatchString(sym):
		return Security{}, invalid("symbol")
	case name == "" || len([]rune(name)) > 200:
		return Security{}, invalid("name")
	case !securityKinds[in.Kind]:
		return Security{}, invalid("kind")
	}
	if _, err := money.ParseCurrency(in.Currency); err != nil {
		return Security{}, invalid("currency")
	}
	row := store.SecurityRow{ID: newID(), OwnerUserID: actor, Symbol: sym, Name: name, Currency: in.Currency, Kind: in.Kind,
		CreatedBy: actor, CreatedAt: s.now().Unix()}
	err := s.st.LedgerWrite(ctx, func(l store.Ledger) error {
		if n, err := l.CountSecuritiesBy(ctx, actor, s.now().Add(-time.Hour).Unix()); err != nil || n >= MaxSecuritiesPerHour {
			if err == nil {
				err = ledger.ErrRateLimited
			}
			return err
		}
		have, err := l.SecuritiesBySymbol(ctx, actor, "", sym, in.Currency)
		if err != nil {
			return err
		}
		for _, h := range have {
			if h.Kind == in.Kind {
				return conflict("%s in %s already exists", sym, in.Currency)
			}
		}
		return l.InsertSecurity(ctx, row)
	})
	return securityOf(row), err
}

// maxSearchResults bounds SearchSecurities.
const maxSearchResults = 50

// SearchSecurities lists the Securities of actor and of their Households whose symbol starts with, or whose name contains, q
// (at most 50). One that both have is listed once: an Operation uses its Account's either way.
func (s *Service) SearchSecurities(ctx context.Context, actor, q string) ([]Security, error) {
	if len(q) > 100 {
		return nil, invalid("q")
	}
	l := s.st.LedgerRead()
	hs, err := householdsOf(ctx, l, actor)
	if err != nil {
		return nil, err
	}
	rows, err := l.SearchSecurities(ctx, actor, hs, strings.TrimSpace(q))
	out := []Security{}
	for i, r := range rows {
		if i > 0 && r.Symbol == rows[i-1].Symbol && r.Currency == rows[i-1].Currency && r.Kind == rows[i-1].Kind {
			continue
		}
		if len(out) == maxSearchResults {
			break
		}
		out = append(out, securityOf(r))
	}
	return out, err
}

func householdsOf(ctx context.Context, l store.Ledger, user string) ([]string, error) {
	ms, err := l.Memberships(ctx, user)
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = m.HouseholdID
	}
	return out, err
}

// accountSecurity is the Security id as a's owner has it: a joint Account uses its Household's, a personal one its User's, so
// what one User types never shows on another's holdings and Members see the same one. actor picks among those they see.
func accountSecurity(ctx context.Context, l store.Ledger, a acct, actor, id string) (store.SecurityRow, error) {
	unknown := invalid("securityId: unknown Security")
	sec, err := l.Security(ctx, id)
	if err != nil {
		return sec, unknown
	}
	if sec.OwnerUserID == a.OwnerUserID && sec.HouseholdID == a.HouseholdID {
		return sec, nil
	}
	hs, err := householdsOf(ctx, l, actor)
	if err != nil {
		return sec, err
	}
	if sec.OwnerUserID != actor && !slices.Contains(hs, sec.HouseholdID) {
		return sec, unknown
	}
	sec.CreatedBy, sec.Source = actor, "user"
	return l.SecurityIn(ctx, sec, a.OwnerUserID, a.HouseholdID, newID)
}
