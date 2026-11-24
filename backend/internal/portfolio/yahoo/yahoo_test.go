package yahoo_test

import (
	"errors"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/portfolio"
	"github.com/Rombond/budgestify/backend/internal/portfolio/yahoo"
)

const sample = `{"chart":{"result":[{"meta":{"currency":"USD","gmtoffset":-18000},
 "timestamp":[1763389800,1763476200,1763562600],
 "indicators":{"quote":[{"close":[267.4599914550781,null,270.1]}]}}],"error":null}}`

func TestParseDailyCloses(t *testing.T) {
	pts, err := yahoo.Parse([]byte(sample), "USD")
	if err != nil {
		t.Fatal(err)
	}
	// 1763389800 = 2025-11-17 14:30 UTC = 09:30 New York; the null close is skipped
	want := []portfolio.PricePoint{{Date: "2025-11-17", Price: "267.4599915"}, {Date: "2025-11-19", Price: "270.1"}}
	if len(pts) != 2 || pts[0] != want[0] || pts[1] != want[1] {
		t.Errorf("points = %+v", pts)
	}
}

func TestParseRefusesAnotherCurrencyAndUnknownSymbols(t *testing.T) {
	if _, err := yahoo.Parse([]byte(sample), "CAD"); err == nil {
		t.Error("USD quote accepted for a CAD security")
	}
	nf := `{"chart":{"result":null,"error":{"code":"Not Found","description":"x"}}}`
	if _, err := yahoo.Parse([]byte(nf), "USD"); !errors.Is(err, portfolio.ErrUnknownSecurity) {
		t.Errorf("err = %v", err)
	}
	if _, err := yahoo.Parse([]byte(`<html>`), "USD"); err == nil {
		t.Error("garbage accepted")
	}
}

func TestParseSubunitsAndCase(t *testing.T) {
	pence := `{"chart":{"result":[{"meta":{"currency":"GBp","gmtoffset":0},"timestamp":[1763389800],
 "indicators":{"quote":[{"close":[1234.5]}]}}],"error":null}}`
	pts, err := yahoo.Parse([]byte(pence), "GBP")
	if err != nil || len(pts) != 1 || pts[0].Price != "12.345" {
		t.Fatalf("GBp quote for a GBP security: %+v %v", pts, err)
	}
	if _, err := yahoo.Parse([]byte(pence), "GBp"); err == nil {
		t.Errorf("a subunit is not a Security currency: GBp is read as GBP")
	}
	pounds := `{"chart":{"result":[{"meta":{"currency":"GBP","gmtoffset":0},"timestamp":[1763389800],
 "indicators":{"quote":[{"close":[12.5]}]}}],"error":null}}`
	if pts, err := yahoo.Parse([]byte(pounds), "GBP"); err != nil || pts[0].Price != "12.5" {
		t.Errorf("GBP: %+v %v", pts, err)
	}
	if _, err := yahoo.Parse([]byte(pounds), "USD"); !errors.Is(err, portfolio.ErrPermanent) {
		t.Errorf("mismatch is permanent: %v", err)
	}
}

func TestParseKeepsSignificantDigits(t *testing.T) {
	tiny := `{"chart":{"result":[{"meta":{"currency":"USD","gmtoffset":0},"timestamp":[1763389800,1763476200],
 "indicators":{"quote":[{"close":[0.00001234567891234,123456.789012345]}]}}],"error":null}}`
	pts, err := yahoo.Parse([]byte(tiny), "USD")
	if err != nil || pts[0].Price != "0.000012345679" || pts[1].Price != "123456.7890" && pts[1].Price != "123456.789" {
		t.Fatalf("%+v %v", pts, err)
	}
}

func TestParseDropsOutOfBoundPrices(t *testing.T) {
	body := `{"chart":{"result":[{"meta":{"currency":"USD","gmtoffset":0},"timestamp":[1763389800,1763476200,1763562600,1763649000],
 "indicators":{"quote":[{"close":[1e15,0.0000000000001,99999999999999.9,3.5]}]}}],"error":null}}`
	pts, err := yahoo.Parse([]byte(body), "USD")
	if err != nil || len(pts) != 2 || pts[0].Price != "100000000000000" || pts[1].Price != "3.5" {
		t.Errorf("%+v %v", pts, err)
	}
}
