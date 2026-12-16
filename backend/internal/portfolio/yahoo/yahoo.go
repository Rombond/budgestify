// Package yahoo is the portfolio's real PriceProvider: daily closing Prices from Yahoo Finance's public chart
// endpoint, which needs no API key and covers stocks, ETFs, mutual funds and crypto (ADR 0014). It is
// unofficial, so it is the only code that knows its URL and format, and a parser change never reaches the
// portfolio. The HTTP client follows the outbound policy of internal/notify; nothing here runs in tests except
// the parser, on samples.
package yahoo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/shopspring/decimal"

	"github.com/Rombond/budgestify/backend/internal/notify"
	"github.com/Rombond/budgestify/backend/internal/portfolio"
)

// BaseURL is the chart endpoint; the symbol is appended as a path segment.
const BaseURL = "https://query1.finance.yahoo.com/v8/finance/chart/"

// SearchURL is the search endpoint, asked which symbols an ISIN has.
const SearchURL = "https://query1.finance.yahoo.com/v1/finance/search"

const maxBody = 8 << 20

// Client implements portfolio.PriceProvider.
type Client struct {
	HTTP   *http.Client
	Base   string // default BaseURL
	Search string // default SearchURL; without it a Client with its own Base never searches

	mu       sync.Mutex
	resolved map[string]string // Security id -> the Yahoo symbol that answered
}

// NewClient is a Client on notify.Outbound's client.
func NewClient() *Client {
	c := notify.Outbound{}.Client()
	c.Timeout = 30 * time.Second
	return &Client{HTTP: c}
}

// Name implements portfolio.PriceProvider.
func (*Client) Name() string { return "yahoo" }

// Candidates are the Yahoo symbols to try for a Security from its ticker, best first (ADR 0019):
//   - crypto without a pair gets the Security's currency (BTC in CAD asks BTC-CAD);
//   - a symbol that already carries an exchange suffix (XIU.TO, VOD.L) is kept;
//   - a share class written with a dot (BRK.B, RCI.B, REI.UN) becomes Yahoo's dash (BRK-B), and a USD line of a
//     TSX fund (XUS.U) is XUS-U.TO;
//   - a ticker without an exchange is tried on the main exchanges of the Security's currency (exchangesOf), then
//     as the US listing (some brokers report a US share held in a CAD account in CAD), then on
//     the currency's other exchanges; a Canadian fund only on the Canadian exchanges. The US listing comes first
//     for a Security known to trade in another currency (its trading currency, set when the US listing answered
//     before) or with a US ISIN, so a local homonym never takes its place once the Connector's Prices are gone;
//   - anything else is asked as it is.
func Candidates(sec portfolio.Security) []string {
	sym := sec.Symbol
	if sec.Kind == portfolio.KindCrypto {
		if !strings.Contains(sym, "-") {
			sym += "-" + sec.Currency
		}
		return []string{sym}
	}
	if suffix(sym) != "" || strings.ContainsAny(sym, "=^") {
		return []string{sym}
	}
	if sec.Currency == "USD" && strings.HasSuffix(sym, ".U") {
		return []string{ticker(strings.TrimSuffix(sym, ".U"), "") + "-U.TO"}
	}
	base, ex := ticker(sym, sec.Currency), exchangesOf[sec.Currency]
	var out []string
	for _, x := range ex.main {
		out = append(out, base+x)
	}
	if sec.Currency != "CAD" || sec.Kind != portfolio.KindFund {
		if sec.TradingCurrency != "" || american(sec) {
			out = append([]string{base}, out...)
		} else {
			out = append(out, base)
		}
	}
	for _, x := range ex.other {
		out = append(out, base+x)
	}
	return out
}

func american(sec portfolio.Security) bool { return strings.HasPrefix(sec.ISIN, "US") }

// isinOf is the Security's ISIN: the one a Connector reported, else its symbol when that is one ("" for none).
func isinOf(sec portfolio.Security) string {
	for _, x := range []string{sec.ISIN, sec.Symbol} {
		if isinPattern.MatchString(x) {
			return x
		}
	}
	return ""
}

// FromISIN orders the symbols Yahoo's search knows for an ISIN, best first: the listings in the Security's
// currency, then the others in Yahoo's order. A share of the currency's own country that Yahoo files under its US
// listing (Shopify: SHOP for a Canadian ISIN) is first tried on the country's main exchanges.
func FromISIN(sec portfolio.Security, isin string, found []string) []string {
	ex := exchangesOf[sec.Currency]
	local := slices.Concat(ex.main, ex.other)
	var here, elsewhere []string
	for _, sym := range found {
		if x := suffix(sym); x != "" && slices.Contains(local, x) {
			here = append(here, sym)
		} else {
			elsewhere = append(elsewhere, sym)
		}
	}
	if len(here) == 0 && len(elsewhere) > 0 && strings.HasPrefix(sec.Currency, isin[:2]) && suffix(elsewhere[0]) == "" {
		for _, x := range ex.main {
			here = append(here, elsewhere[0]+x)
		}
	}
	return append(here, elsewhere...)
}

// plausible is how far (as a factor, either way) a candidate's latest Price may sit from the Security's known
// Price (a Connector's) before the candidate is taken for another security: a CDR (AMZN.NE, about a fifth of the
// share) or a homonym on another exchange.
var plausible = decimal.NewFromFloat(2.5)

// History implements portfolio.PriceProvider. The candidates are the symbols of the Security's ISIN when it has one
// (it is unambiguous worldwide), then those made from its ticker. The first one Yahoo knows, quoted in the Security's
// currency or converted into it with Yahoo's own daily exchange rate, and close to the Security's known Price
// when there is one, answers; it is asked first next time. A point quoted in another currency keeps that close
// as TradingPrice (ADR 0019).
func (c *Client) History(ctx context.Context, sec portfolio.Security, since string) ([]portfolio.PricePoint, error) {
	cands, settled := Candidates(sec), true
	c.mu.Lock()
	known, ok := c.resolved[sec.ID]
	c.mu.Unlock()
	if !ok && sec.ProviderSymbol != "" {
		known, ok = sec.ProviderSymbol, true
	}
	switch isin := isinOf(sec); {
	case ok:
		cands = first([]string{known}, cands)
	case isin != "" && sec.Kind != portfolio.KindCrypto && suffix(sec.Symbol) == "":
		found, err := c.search(ctx, isin)
		if err != nil {
			// the ticker alone may still do; the symbol it finds is not kept, so the ISIN is asked again next time
			slog.WarnContext(ctx, "yahoo: ISIN search failed", "symbol", sec.Symbol, "err", err)
			settled = false
		} else {
			cands = first(FromISIN(sec, isin, found), cands)
		}
	}
	last := portfolio.ErrUnknownSecurity
	for _, sym := range cands {
		pts, err := c.candidate(ctx, sym, sec, since)
		if err == nil {
			if sec.Answer != nil {
				*sec.Answer = portfolio.Answer{Symbol: sym, Tentative: !settled}
			}
			if settled {
				c.mu.Lock()
				if c.resolved == nil {
					c.resolved = map[string]string{}
				}
				c.resolved[sec.ID] = sym
				c.mu.Unlock()
			}
			return pts, nil
		}
		last = err
		// another exchange may know it; a network failure or throttling is not worth more requests
		if !errors.Is(err, portfolio.ErrUnknownSecurity) && !errors.Is(err, portfolio.ErrPermanent) {
			return nil, err
		}
	}
	return nil, last
}

// first is head followed by the symbols of rest it does not hold.
func first(head, rest []string) []string {
	return append(slices.Clone(head), slices.DeleteFunc(slices.Clone(rest), func(x string) bool { return slices.Contains(head, x) })...)
}

// candidate fetches one symbol and brings it into the Security's currency.
func (c *Client) candidate(ctx context.Context, sym string, sec portfolio.Security, since string) ([]portfolio.PricePoint, error) {
	quote, pts, err := c.fetch(ctx, sym, since)
	if err != nil {
		return nil, err
	}
	if quote != "" && quote != sec.Currency {
		if !majorCurrency(quote) || sec.Kind == portfolio.KindCrypto {
			return nil, fmt.Errorf("%w: yahoo quotes %s in %s, not %s", portfolio.ErrPermanent, sym, quote, sec.Currency)
		}
		_, rates, err := c.fetch(ctx, quote+sec.Currency+"=X", since)
		if err != nil {
			if errors.Is(err, portfolio.ErrUnknownSecurity) {
				err = fmt.Errorf("%w: no %s/%s rate", portfolio.ErrPermanent, quote, sec.Currency)
			}
			return nil, err
		}
		pts = Convert(pts, rates, quote)
	}
	if len(pts) == 0 {
		return nil, portfolio.ErrUnknownSecurity
	}
	if !near(pts[len(pts)-1].Price, sec.RefPrice) {
		return nil, fmt.Errorf("%w: %s is not this security (%s against %s)", portfolio.ErrUnknownSecurity, sym,
			pts[len(pts)-1].Price, sec.RefPrice)
	}
	return pts, nil
}

// majorCurrency reports a plain ISO code (not a subunit such as GBp).
func majorCurrency(code string) bool {
	return len(code) == 3 && strings.ToUpper(code) == code
}

// near reports whether price is within the plausible factor of ref (always true without ref).
func near(price, ref string) bool {
	r, err := decimal.NewFromString(ref)
	if ref == "" || err != nil || !r.IsPositive() {
		return true
	}
	p, err := decimal.NewFromString(price)
	if err != nil || !p.IsPositive() {
		return false
	}
	return p.LessThanOrEqual(r.Mul(plausible)) && p.Mul(plausible).GreaterThanOrEqual(r)
}

// Convert turns closes quoted in currency into the Security's currency with the day's rate (the latest earlier
// rate when the market of the rate was closed that day); a close before the first rate is dropped. The close is
// kept as TradingPrice, with TradingCurrency.
func Convert(closes, rates []portfolio.PricePoint, currency string) []portfolio.PricePoint {
	out := make([]portfolio.PricePoint, 0, len(closes))
	j := -1
	for _, p := range closes {
		for j+1 < len(rates) && rates[j+1].Date <= p.Date {
			j++
		}
		if j < 0 {
			continue
		}
		q, err1 := decimal.NewFromString(p.Price)
		r, err2 := decimal.NewFromString(rates[j].Price)
		if err1 != nil || err2 != nil {
			continue
		}
		v := significant(q.Mul(r), 10).Round(12)
		if !v.IsPositive() || v.GreaterThanOrEqual(maxPrice) {
			continue
		}
		out = append(out, portfolio.PricePoint{Date: p.Date, Price: v.String(), TradingPrice: p.Price, TradingCurrency: currency})
	}
	return out
}

func (c *Client) fetch(ctx context.Context, symbol, since string) (string, []portfolio.PricePoint, error) {
	start, err := time.Parse(time.DateOnly, since)
	if err != nil {
		return "", nil, fmt.Errorf("yahoo: bad date %q", since)
	}
	base := c.Base
	if base == "" {
		base = BaseURL
	}
	q := url.Values{"period1": {fmt.Sprint(start.Unix())}, "period2": {fmt.Sprint(time.Now().Add(24 * time.Hour).Unix())},
		"interval": {"1d"}, "events": {"history"}}
	body, err := c.get(ctx, base+url.PathEscape(symbol)+"?"+q.Encode())
	if err != nil {
		return "", nil, err
	}
	return ParseQuoted(body)
}

// search lists the symbols Yahoo knows for an ISIN, in its order; none is not an error.
func (c *Client) search(ctx context.Context, isin string) ([]string, error) {
	base := c.Search
	if base == "" {
		if c.Base != "" {
			return nil, nil
		}
		base = SearchURL
	}
	q := url.Values{"q": {isin}, "quotesCount": {"10"}, "newsCount": {"0"}, "listsCount": {"0"}}
	body, err := c.get(ctx, base+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	return ParseSearch(body)
}

// ParseSearch reads the symbols of a search response; what is not a plain symbol is dropped.
func ParseSearch(body []byte) ([]string, error) {
	var r struct {
		Quotes []struct {
			Symbol string `json:"symbol"`
		} `json:"quotes"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, errors.New("yahoo: unreadable response")
	}
	var out []string
	for _, x := range r.Quotes {
		if symbolPattern.MatchString(x.Symbol) && !slices.Contains(out, x.Symbol) {
			out = append(out, x.Symbol)
		}
	}
	return out, nil
}

var symbolPattern = regexp.MustCompile(`^[A-Z0-9.\-]{1,32}$`)

// get is the body of a 200 answer; a 404 is ErrUnknownSecurity.
func (c *Client) get(ctx context.Context, addr string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; budgestify)")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, errors.New("request failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return nil, portfolio.ErrUnknownSecurity
	}
	if resp.StatusCode != http.StatusOK {
		// a 4xx other than "too many requests" will fail the same way tomorrow; 429 and 5xx are worth retrying
		if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
			return nil, fmt.Errorf("%w: HTTP %d", portfolio.ErrPermanent, resp.StatusCode)
		}
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil || len(body) > maxBody {
		return nil, errors.New("bad response")
	}
	return body, nil
}

type chart struct {
	Chart struct {
		Result []struct {
			Meta struct {
				Currency  string `json:"currency"`
				GMTOffset int    `json:"gmtoffset"`
			} `json:"meta"`
			Timestamp  []int64 `json:"timestamp"`
			Indicators struct {
				Quote []struct {
					Close []*json.Number `json:"close"`
				} `json:"quote"`
			} `json:"indicators"`
		} `json:"result"`
		Error *struct {
			Code string `json:"code"`
		} `json:"error"`
	} `json:"chart"`
}

// Parse reads a chart response into daily closing Prices in currency: a response quoted in another currency is
// refused (currency "" skips the check), a subunit (GBp) is converted to its major unit.
func Parse(body []byte, currency string) ([]portfolio.PricePoint, error) {
	quote, pts, err := ParseQuoted(body)
	if err != nil {
		return nil, err
	}
	if currency != "" && quote != "" && quote != currency {
		return nil, fmt.Errorf("%w: yahoo quotes in %s, not %s", portfolio.ErrPermanent, quote, currency)
	}
	return pts, nil
}

// ParseQuoted reads a chart response into daily closing Prices and the currency they are in (a day with no
// close is skipped, prices keep 10 significant digits); a subunit quote (GBp) is converted to its major unit
// and that unit is returned.
func ParseQuoted(body []byte) (string, []portfolio.PricePoint, error) {
	var c chart
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(&c); err != nil {
		return "", nil, errors.New("yahoo: unreadable response")
	}
	if c.Chart.Error != nil {
		if c.Chart.Error.Code == "Not Found" {
			return "", nil, portfolio.ErrUnknownSecurity
		}
		return "", nil, fmt.Errorf("yahoo: %s", c.Chart.Error.Code)
	}
	if len(c.Chart.Result) != 1 || len(c.Chart.Result[0].Indicators.Quote) != 1 {
		return "", nil, errors.New("yahoo: unexpected response")
	}
	r := c.Chart.Result[0]
	// the comparison is case-sensitive: GBp (pence) is not GBP (pounds). A subunit is converted to its major unit.
	quote, divisor := r.Meta.Currency, decimal.NewFromInt(1)
	if major, ok := subunits[quote]; ok {
		quote, divisor = major, decimal.NewFromInt(100)
	}
	closes := r.Indicators.Quote[0].Close
	var out []portfolio.PricePoint
	for i, ts := range r.Timestamp {
		if i >= len(closes) || closes[i] == nil {
			continue
		}
		d, err := decimal.NewFromString(closes[i].String())
		if err != nil || !d.IsPositive() {
			continue
		}
		p := significant(d.Div(divisor), 10)
		// bounded like an entered price: at most 12 decimals, below 1e15; anything else is dropped
		if p = p.Round(12); !p.IsPositive() || p.GreaterThanOrEqual(maxPrice) {
			continue
		}
		day := time.Unix(ts+int64(r.Meta.GMTOffset), 0).UTC().Format(time.DateOnly)
		out = append(out, portfolio.PricePoint{Date: day, Price: p.String()})
	}
	return quote, out, nil
}

var maxPrice = decimal.New(1, 15)

// subunits are the minor currency units Yahoo quotes in (a hundredth of the major unit), by their code.
var subunits = map[string]string{"GBp": "GBP", "GBX": "GBP", "ZAc": "ZAR", "ZAC": "ZAR", "ILA": "ILS"}

// significant rounds d to n significant digits (a penny stock keeps its precision, a large price drops noise).
func significant(d decimal.Decimal, n int32) decimal.Decimal {
	if d.IsZero() {
		return d
	}
	// the exponent of the leading digit: 12345.6 -> 4, 0.0123 -> -2
	lead := int32(len(d.Abs().Truncate(0).String())) - 1
	if d.Abs().LessThan(decimal.NewFromInt(1)) {
		lead = 0
		for x := d.Abs(); x.LessThan(decimal.NewFromInt(1)); x = x.Mul(decimal.NewFromInt(10)) {
			lead++
		}
		lead = -lead
	}
	return d.Round(n - 1 - lead)
}
