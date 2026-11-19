// Package fxhttp fetches the automatic exchange rates from the Bank of Canada Valet API and the ECB reference
// rates. The HTTP client follows the outbound policy of internal/notify (no proxy, no redirects, public
// addresses only after DNS resolution); the endpoints are fixed, never user-supplied.
package fxhttp

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Rombond/budgestify/backend/internal/fx"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/notify"
)

// maxBody caps a response (the ECB full history is a few MB).
const maxBody = 32 << 20

// Endpoints of the providers.
const (
	BoCURL        = "https://www.bankofcanada.ca/valet/observations/group/FX_RATES_DAILY/json"
	ECBRecentURL  = "https://www.ecb.europa.eu/stats/eurofxref/eurofxref-hist-90d.xml"
	ECBHistoryURL = "https://www.ecb.europa.eu/stats/eurofxref/eurofxref-hist.xml"
)

// NewClient is the HTTP client of the sources: notify.Outbound's client with a longer total timeout.
func NewClient() *http.Client {
	c := notify.Outbound{}.Client()
	c.Timeout = 60 * time.Second
	if tr, ok := c.Transport.(*http.Transport); ok {
		tr.ResponseHeaderTimeout = 60 * time.Second // the ECB history file is slow to start
	}
	return c
}

// get reads a URL's body (at most maxBody), 200 only.
func get(ctx context.Context, c *http.Client, u string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "budgestify")
	resp, err := c.Do(req)
	if err != nil {
		return nil, errors.New("request failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxBody {
		return nil, errors.New("response too large")
	}
	return body, nil
}

// BoC is the Bank of Canada source: every daily FX series quoted in CAD (CAD per one unit of the currency).
type BoC struct{ Client *http.Client }

// Name implements fx.Source.
func (BoC) Name() string { return fx.SourceBoC }

// Fetch implements fx.Source.
func (b BoC) Fetch(ctx context.Context, since string) ([]fx.Observation, error) {
	body, err := get(ctx, b.Client, BoCURL+"?start_date="+url.QueryEscape(since))
	if err != nil {
		return nil, err
	}
	return ParseValet(body)
}

var seriesName = regexp.MustCompile(`^FX([A-Z]{3})CAD$`)

// ParseValet reads a Valet observations response: one observation per date, each with a series per currency
// (FXUSDCAD → USD to CAD). Series with another quote currency and empty values are skipped.
func ParseValet(body []byte) ([]fx.Observation, error) {
	var doc struct {
		Observations []map[string]json.RawMessage `json:"observations"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, errors.New("bad Bank of Canada response")
	}
	var out []fx.Observation
	for _, ob := range doc.Observations {
		var date string
		if err := json.Unmarshal(ob["d"], &date); err != nil {
			return nil, errors.New("bad Bank of Canada response: date")
		}
		for key, raw := range ob {
			m := seriesName.FindStringSubmatch(key)
			if m == nil {
				continue
			}
			var v struct {
				V string `json:"v"`
			}
			if json.Unmarshal(raw, &v) != nil || v.V == "" {
				continue
			}
			if _, err := money.ParseRate(v.V); err != nil {
				continue
			}
			out = append(out, fx.Observation{Date: date, From: m[1], To: "CAD", Rate: v.V, Source: fx.SourceBoC})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Date != out[j].Date {
			return out[i].Date < out[j].Date
		}
		return out[i].From < out[j].From
	})
	return out, nil
}

// ECB is the European Central Bank source: the euro reference rates (units of the currency per one EUR).
type ECB struct{ Client *http.Client }

// Name implements fx.Source.
func (ECB) Name() string { return fx.SourceECB }

// Fetch implements fx.Source: the 90-day file when since is recent, the whole history otherwise.
func (e ECB) Fetch(ctx context.Context, since string) ([]fx.Observation, error) {
	u := ECBHistoryURL
	if d, err := time.Parse("2006-01-02", since); err == nil && time.Since(d) < 80*24*time.Hour {
		u = ECBRecentURL
	}
	body, err := get(ctx, e.Client, u)
	if err != nil {
		return nil, err
	}
	obs, err := ParseECB(body)
	if err != nil {
		return nil, err
	}
	kept := obs[:0]
	for _, o := range obs {
		if o.Date >= since {
			kept = append(kept, o)
		}
	}
	return kept, nil
}

// ParseECB reads the eurofxref XML (daily or history): each dated Cube lists currency/rate pairs against EUR.
func ParseECB(body []byte) ([]fx.Observation, error) {
	var doc struct {
		Days []struct {
			Time  string `xml:"time,attr"`
			Rates []struct {
				Currency string `xml:"currency,attr"`
				Rate     string `xml:"rate,attr"`
			} `xml:"Cube"`
		} `xml:"Cube>Cube"`
	}
	dec := xml.NewDecoder(strings.NewReader(string(body)))
	dec.Strict = true
	if err := dec.Decode(&doc); err != nil {
		return nil, errors.New("bad ECB response")
	}
	var out []fx.Observation
	for _, d := range doc.Days {
		for _, r := range d.Rates {
			if _, err := money.ParseRate(r.Rate); err != nil || len(r.Currency) != 3 {
				continue
			}
			out = append(out, fx.Observation{Date: d.Time, From: "EUR", To: r.Currency, Rate: r.Rate, Source: fx.SourceECB})
		}
	}
	return out, nil
}
