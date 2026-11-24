package yahoo_test

import (
	"context"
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
		{"XIU", "CAD", "etf", []string{"XIU.TO", "XIU.V", "XIU.NE", "XIU.CN"}},
		{"XIU.TO", "CAD", "etf", []string{"XIU.TO"}},
		{"AAPL", "CAD", "stock", []string{"AAPL.TO", "AAPL.V", "AAPL.NE", "AAPL.CN"}}, // a CDR is found on .NE
		{"AAPL", "USD", "stock", []string{"AAPL"}},
		{"BRK.B", "USD", "stock", []string{"BRK-B"}},
		{"RCI.B", "CAD", "stock", []string{"RCI-B.TO", "RCI-B.V", "RCI-B.NE", "RCI-B.CN"}},
		{"REI.UN", "CAD", "etf", []string{"REI-UN.TO", "REI-UN.V", "REI-UN.NE", "REI-UN.CN"}},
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
	if want := []string{"XEQT.TO", "XEQT.V", "XEQT.NE"}; !slices.Equal(asked, want) {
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
