package yahoo_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/portfolio"
	"github.com/Rombond/budgestify/backend/internal/portfolio/yahoo"
)

func TestParseSavedSample(t *testing.T) {
	body, err := os.ReadFile("testdata/chart_xiu_to.json")
	if err != nil {
		t.Fatal(err)
	}
	pts, err := yahoo.Parse(body, "CAD")
	if err != nil {
		t.Fatal(err)
	}
	// the day with a null close is skipped; the unadjusted close is used, not adjclose
	want := []portfolio.PricePoint{{Date: "2024-11-18", Price: "31.42"}, {Date: "2024-11-19", Price: "31.55"}, {Date: "2024-11-21", Price: "31.48"}, {Date: "2024-11-22", Price: "31.71"}}
	if !slices.Equal(pts, want) {
		t.Errorf("points = %+v", pts)
	}
}

func TestCandidates(t *testing.T) {
	cases := []struct {
		sym, cur, kind string
		want           []string
	}{
		{"XIU", "CAD", "etf", []string{"XIU.TO", "XIU", "XIU.V", "XIU.NE", "XIU.CN"}},
		{"MAW104", "CAD", "fund", []string{"MAW104.TO", "MAW104.V", "MAW104.NE", "MAW104.CN"}}, // a fund is Canadian
		{"XIU.TO", "CAD", "etf", []string{"XIU.TO"}},
		{"AAPL", "CAD", "stock", []string{"AAPL.TO", "AAPL", "AAPL.V", "AAPL.NE", "AAPL.CN"}}, // the US share before its CDR
		{"AAPL", "USD", "stock", []string{"AAPL"}},
		{"BRK.B", "USD", "stock", []string{"BRK-B"}},
		{"RCI.B", "CAD", "stock", []string{"RCI-B.TO", "RCI-B", "RCI-B.V", "RCI-B.NE", "RCI-B.CN"}},
		{"REI.UN", "CAD", "etf", []string{"REI-UN.TO", "REI-UN", "REI-UN.V", "REI-UN.NE", "REI-UN.CN"}},
		{"XUS.U", "USD", "etf", []string{"XUS-U.TO"}},
		{"VOD.L", "GBP", "stock", []string{"VOD.L"}},
		{"BTC", "CAD", "crypto", []string{"BTC-CAD"}},
		{"BTC-USD", "USD", "crypto", []string{"BTC-USD"}},
		{"EURCAD=X", "CAD", "stock", []string{"EURCAD=X"}},
	}
	for _, c := range cases {
		got := yahoo.Candidates(portfolio.Security{Symbol: c.sym, Currency: c.cur, Kind: c.kind})
		if !slices.Equal(got, c.want) {
			t.Errorf("%s %s: %v, want %v", c.sym, c.cur, got, c.want)
		}
	}
}

// Once the US listing answered (the Security has a trading currency), or when the ISIN says the share is
// American, the US listing is asked first: with the Connector's Prices dropped there is no known Price left to
// refuse a TSX homonym (T.TO is Telus, T is AT&T) after a restart forgets the symbol that answered.
func TestCandidatesAskTheUSListingFirstForAUSShare(t *testing.T) {
	want := []string{"T", "T.TO", "T.V", "T.NE", "T.CN"}
	for _, sec := range []portfolio.Security{
		{Symbol: "T", Currency: "CAD", Kind: "stock", TradingCurrency: "USD"},
		{Symbol: "T", Currency: "CAD", Kind: "stock", ISIN: "US00206R1023"},
	} {
		if got := yahoo.Candidates(sec); !slices.Equal(got, want) {
			t.Errorf("%+v: %v, want %v", sec, got, want)
		}
	}
	if got := yahoo.Candidates(portfolio.Security{Symbol: "T", Currency: "CAD", Kind: "stock", ISIN: "CA87971M1032"}); got[0] != "T.TO" {
		t.Errorf("a Canadian ISIN stays on the TSX first: %v", got)
	}
}

// A local server stands in for Yahoo: the test never reaches the real service.
func TestHistoryTriesEachExchangeAndRemembersTheOneThatAnswers(t *testing.T) {
	sample, err := os.ReadFile("testdata/chart_xiu_to.json")
	if err != nil {
		t.Fatal(err)
	}
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sym := strings.TrimPrefix(r.URL.Path, "/")
		asked = append(asked, sym)
		if sym != "XEQT.NE" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(sample)
	}))
	defer srv.Close()
	c := &yahoo.Client{HTTP: srv.Client()}
	c.Base = srv.URL + "/"
	sec := portfolio.Security{ID: "s1", Symbol: "XEQT", Currency: "CAD", Kind: "etf"}
	pts, err := c.History(context.Background(), sec, "2024-11-01")
	if err != nil || len(pts) != 4 {
		t.Fatalf("%+v %v", pts, err)
	}
	if want := []string{"XEQT.TO", "XEQT", "XEQT.V", "XEQT.NE"}; !slices.Equal(asked, want) {
		t.Errorf("asked %v", asked)
	}
	asked = nil
	if _, err := c.History(context.Background(), sec, "2024-11-01"); err != nil || !slices.Equal(asked, []string{"XEQT.NE"}) {
		t.Errorf("second call asked %v (%v)", asked, err)
	}
	unknown := portfolio.Security{ID: "s2", Symbol: "NOPE", Currency: "CAD", Kind: "fund"}
	if _, err := c.History(context.Background(), unknown, "2024-11-01"); err == nil {
		t.Error("unknown security answered")
	}
}

func chart(currency string, closes ...string) string {
	ts := []string{}
	for i := range closes {
		ts = append(ts, fmt.Sprint(1763389800+86400*i)) // 2025-11-17 on, UTC
	}
	return `{"chart":{"result":[{"meta":{"currency":"` + currency + `","gmtoffset":0},"timestamp":[` + strings.Join(ts, ",") +
		`],"indicators":{"quote":[{"close":[` + strings.Join(closes, ",") + `]}]}}],"error":null}}`
}

// Plaid can report Amazon held in a CAD account as a CAD security. It is not
// on the TSX; the US listing answers in USD and is converted with Yahoo's USD/CAD rate, the close kept as the
// quote. AMZN.NE (the CDR, about a fifth of the share) is never reached.
func TestHistoryTakesTheUSListingOfAShareHeldInCAD(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sym := strings.TrimPrefix(r.URL.Path, "/")
		asked = append(asked, sym)
		switch sym {
		case "AMZN":
			_, _ = w.Write([]byte(chart("USD", "150", "null", "152")))
		case "USDCAD=X": // no rate on the second day: the first day's carries over
			_, _ = w.Write([]byte(chart("CAD", "1.4", "1.41", "null")))
		case "AMZN.NE":
			_, _ = w.Write([]byte(chart("CAD", "34")))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &yahoo.Client{HTTP: srv.Client(), Base: srv.URL + "/"}
	sec := portfolio.Security{ID: "nv", Symbol: "AMZN", Currency: "CAD", Kind: "stock", RefPrice: "130.03"}
	pts, err := c.History(context.Background(), sec, "2025-11-01")
	if err != nil {
		t.Fatal(err)
	}
	want := []portfolio.PricePoint{
		{Date: "2025-11-17", Price: "210", TradingPrice: "150", TradingCurrency: "USD"},
		{Date: "2025-11-19", Price: "214.32", TradingPrice: "152", TradingCurrency: "USD"},
	}
	if !slices.Equal(pts, want) {
		t.Errorf("points = %+v", pts)
	}
	if !slices.Equal(asked, []string{"AMZN.TO", "AMZN", "USDCAD=X"}) {
		t.Errorf("asked %v", asked)
	}
}

// A candidate far from the Security's known Price is another security: here only the CDR exists, and it is
// refused, so nothing wrong is stored.
func TestHistoryRefusesACandidateFarFromTheKnownPrice(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.TrimPrefix(r.URL.Path, "/") == "AMZN.NE" {
			_, _ = w.Write([]byte(chart("CAD", "34")))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	c := &yahoo.Client{HTTP: srv.Client(), Base: srv.URL + "/"}
	sec := portfolio.Security{ID: "nv", Symbol: "AMZN", Currency: "CAD", Kind: "stock", RefPrice: "210"}
	if pts, err := c.History(context.Background(), sec, "2025-11-01"); err == nil {
		t.Fatalf("a CDR at 34 was taken for a share at 210: %+v", pts)
	}
	sec.RefPrice = ""
	if _, err := c.History(context.Background(), sec, "2025-11-01"); err != nil {
		t.Errorf("without a known Price the first listing answers: %v", err)
	}
}
