package fxhttp_test

import (
	"testing"

	"github.com/Rombond/budgestify/backend/internal/fx"
	"github.com/Rombond/budgestify/backend/internal/fx/fxhttp"
)

func TestParseValetReadsCADSeriesAndSkipsGaps(t *testing.T) {
	body := `{"terms":{"url":"x"},"seriesDetail":{},"observations":[
	  {"d":"2026-11-10","FXEURCAD":{"v":"1.5839"},"FXUSDCAD":{"v":"1.4181"},"FXOTHER":{"v":"3"}},
	  {"d":"2026-11-11","FXEURCAD":{"v":"1.5800"},"FXUSDCAD":{}}]}`
	got, err := fxhttp.ParseValet([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	want := []fx.Observation{
		{Date: "2026-11-10", From: "EUR", To: "CAD", Rate: "1.5839", Source: "boc"},
		{Date: "2026-11-10", From: "USD", To: "CAD", Rate: "1.4181", Source: "boc"},
		{Date: "2026-11-11", From: "EUR", To: "CAD", Rate: "1.5800", Source: "boc"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got[%d] = %v, want %v", i, got[i], want[i])
		}
	}
	if _, err := fxhttp.ParseValet([]byte("<html>")); err == nil {
		t.Error("garbage accepted")
	}
}

func TestParseECBReadsDatedCubes(t *testing.T) {
	body := `<?xml version="1.0" encoding="UTF-8"?><gesmes:Envelope xmlns:gesmes="http://www.gesmes.org/xml/2002-08-01" xmlns="http://www.ecb.int/vocabulary/2002-08-01/eurofxref"><gesmes:subject>Reference rates</gesmes:subject><Cube><Cube time="2026-11-19"><Cube currency="USD" rate="1.0992"/><Cube currency="CAD" rate="1.5719"/></Cube><Cube time="2026-11-18"><Cube currency="USD" rate="oops"/></Cube></Cube></gesmes:Envelope>`
	got, err := fxhttp.ParseECB([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != (fx.Observation{Date: "2026-11-19", From: "EUR", To: "USD", Rate: "1.0992", Source: "ecb"}) ||
		got[1].To != "CAD" {
		t.Fatalf("got %v", got)
	}
}
