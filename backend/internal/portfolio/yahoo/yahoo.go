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
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/Rombond/budgestify/backend/internal/notify"
	"github.com/Rombond/budgestify/backend/internal/portfolio"
)

// BaseURL is the chart endpoint; the symbol is appended as a path segment.
const BaseURL = "https://query1.finance.yahoo.com/v8/finance/chart/"

const maxBody = 8 << 20

// Client implements portfolio.PriceProvider.
type Client struct {
	HTTP *http.Client
	Base string // default BaseURL
}

// NewClient is a Client on notify.Outbound's client.
func NewClient() *Client {
	c := notify.Outbound{}.Client()
	c.Timeout = 30 * time.Second
	return &Client{HTTP: c}
}

// Name implements portfolio.PriceProvider.
func (*Client) Name() string { return "yahoo" }

// symbolOf is Yahoo's symbol: a crypto symbol with no pair gets the Security's currency (BTC -> BTC-CAD).
func symbolOf(sec portfolio.Security) string {
	if sec.Kind == portfolio.KindCrypto && !strings.Contains(sec.Symbol, "-") {
		return sec.Symbol + "-" + sec.Currency
	}
	return sec.Symbol
}

// History implements portfolio.PriceProvider.
func (c *Client) History(ctx context.Context, sec portfolio.Security, since string) ([]portfolio.PricePoint, error) {
	start, err := time.Parse(time.DateOnly, since)
	if err != nil {
		return nil, fmt.Errorf("yahoo: bad date %q", since)
	}
	base := c.Base
	if base == "" {
		base = BaseURL
	}
	q := url.Values{"period1": {fmt.Sprint(start.Unix())}, "period2": {fmt.Sprint(time.Now().Add(24 * time.Hour).Unix())},
		"interval": {"1d"}, "events": {"history"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+url.PathEscape(symbolOf(sec))+"?"+q.Encode(), nil)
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
	return Parse(body, sec.Currency)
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

// Parse reads a chart response into daily closing Prices (a day with no close is skipped, prices keep 10
// significant digits). A response in another currency than the Security's is refused (currency "" skips the check),
// "Not Found" is portfolio.ErrUnknownSecurity.
func Parse(body []byte, currency string) ([]portfolio.PricePoint, error) {
	var c chart
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(&c); err != nil {
		return nil, errors.New("yahoo: unreadable response")
	}
	if c.Chart.Error != nil {
		if c.Chart.Error.Code == "Not Found" {
			return nil, portfolio.ErrUnknownSecurity
		}
		return nil, fmt.Errorf("yahoo: %s", c.Chart.Error.Code)
	}
	if len(c.Chart.Result) != 1 || len(c.Chart.Result[0].Indicators.Quote) != 1 {
		return nil, errors.New("yahoo: unexpected response")
	}
	r := c.Chart.Result[0]
	// the comparison is case-sensitive: GBp (pence) is not GBP (pounds). A subunit is converted to its major unit.
	divisor := decimal.NewFromInt(1)
	if q := r.Meta.Currency; currency != "" && q != "" && q != currency {
		major, ok := subunits[q]
		if !ok || major != currency {
			return nil, fmt.Errorf("%w: yahoo quotes in %s, not %s", portfolio.ErrPermanent, q, currency)
		}
		divisor = decimal.NewFromInt(100)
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
	return out, nil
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
