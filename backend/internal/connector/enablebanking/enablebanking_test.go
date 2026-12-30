package enablebanking_test

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/connector"
	"github.com/Rombond/budgestify/backend/internal/connector/enablebanking"
)

var (
	now = time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	ctx = context.Background()
)

// fakeBank answers "METHOD /path" with invented bodies and records the requests.
type fakeBank struct {
	answers map[string]func(r *http.Request) (int, string)
	queries map[string][]url.Values
	bodies  map[string]string
}

func say(status int, body string) func(*http.Request) (int, string) {
	return func(*http.Request) (int, string) { return status, body }
}

func newFake(t *testing.T) (*fakeBank, *enablebanking.Client) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeBank{answers: map[string]func(*http.Request) (int, string){}, queries: map[string][]url.Values{}, bodies: map[string]string{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		checkToken(t, &key.PublicKey, r.Header.Get("Authorization"))
		at := r.Method + " " + r.URL.Path
		b, _ := io.ReadAll(r.Body)
		f.bodies[at], f.queries[at] = string(b), append(f.queries[at], r.URL.Query())
		status, out := http.StatusNotFound, `{"message":"none"}`
		if a, ok := f.answers[at]; ok {
			status, out = a(r)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(out))
	}))
	t.Cleanup(srv.Close)
	c, err := enablebanking.New(enablebanking.Config{AppID: "app-1", BaseURL: srv.URL, Now: func() time.Time { return now },
		PrivateKey: pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})})
	if err != nil {
		t.Fatal(err)
	}
	return f, c
}

func checkToken(t *testing.T, key *rsa.PublicKey, header string) {
	parts := strings.Split(strings.TrimPrefix(header, "Bearer "), ".")
	if len(parts) != 3 {
		t.Errorf("authorization = %q", header)
		return
	}
	sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, sum[:], sig); err != nil {
		t.Errorf("signature: %v", err)
	}
	head, _ := base64.RawURLEncoding.DecodeString(parts[0])
	body, _ := base64.RawURLEncoding.DecodeString(parts[1])
	if string(head) != `{"alg":"RS256","kid":"app-1","typ":"JWT"}` ||
		string(body) != `{"aud":"api.enablebanking.com","exp":1795006800,"iat":1795003200,"iss":"enablebanking.com"}` {
		t.Errorf("token = %s %s", head, body)
	}
}

const session = `{"session_id":"s-1","aspsp":{"name":"Banque Test","country":"FR"},"accounts":[
	{"uid":"u-cur","identification_hash":"h-cur","account_id":{"iban":"FR7600000000000000000001234"},"name":"Camille Test","details":"Compte courant","cash_account_type":"CACC","currency":"EUR"},
	{"uid":"u-card","identification_hash":"h-card","account_id":{"other":{"identification":"9876"}},"product":"Carte","cash_account_type":"CARD","currency":"EUR","credit_limit":{"currency":"EUR","amount":"2000"}},
	{"identification_hash":"h-closed","cash_account_type":"CACC","currency":"EUR"}]}`

// linked is the access token of a finished login of user.
func linked(t *testing.T, f *fakeBank, c *enablebanking.Client, user string) connector.Item {
	t.Helper()
	f.answers["POST /sessions"] = say(200, session)
	item, err := c.FinishLogin(ctx, user, url.Values{"code": {"c-1"}, "state": {"st"}})
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func TestNewRefusesABadKeyWithoutQuotingIt(t *testing.T) {
	for _, key := range []string{"", "SECRET", "-----BEGIN PRIVATE KEY-----\nU0VDUkVU\n-----END PRIVATE KEY-----\n"} {
		_, err := enablebanking.New(enablebanking.Config{AppID: "a", PrivateKey: []byte(key)})
		if err == nil || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("key %q: %v", key, err)
		}
	}
}

func TestStartLoginAsksForAsLongAsTheBankAllows(t *testing.T) {
	f, c := newFake(t)
	f.answers["GET /aspsps"] = say(200, `{"aspsps":[{"name":"Banque Test: Ouest","country":"FR","maximum_consent_validity":15552000}]}`)
	f.answers["POST /auth"] = say(200, `{"url":"https://auth.invalid/start"}`)
	banks, err := c.Banks(ctx, "FR")
	if err != nil || len(banks) != 1 || banks[0] != (connector.Bank{ID: "FR:Banque Test: Ouest", Name: "Banque Test: Ouest"}) {
		t.Fatalf("banks = %v, %v", banks, err)
	}
	if q := f.queries["GET /aspsps"][0].Encode(); q != "country=FR&psu_type=personal&service=AIS" {
		t.Fatalf("query = %s", q)
	}
	login, err := c.StartLogin(ctx, connector.LoginRequest{UserID: "u1", BankID: banks[0].ID, State: "st", ReturnURL: "https://b.test/return"})
	if err != nil || login.URL != "https://auth.invalid/start" {
		t.Fatalf("login = %v, %v", login, err)
	}
	want := `{"access":{"valid_until":"2027-05-17T11:59:00Z"},"aspsp":{"country":"FR","name":"Banque Test: Ouest"},"psu_type":"personal","redirect_url":"https://b.test/return","state":"st"}`
	if got := f.bodies["POST /auth"]; got != want {
		t.Fatalf("auth = %s", got)
	}
	if _, err := c.StartLogin(ctx, connector.LoginRequest{BankID: "FR:Other"}); err == nil {
		t.Fatal("want an error for an unknown bank")
	}
}

func TestFinishLogin(t *testing.T) {
	f, c := newFake(t)
	item := linked(t, f, c, "u1")
	if item.ID != "s-1" || strings.Contains(item.AccessToken, "FR76") || strings.Contains(item.AccessToken, "Camille") {
		t.Fatalf("item = %+v", item)
	}
	if got := f.bodies["POST /sessions"]; got != `{"code":"c-1"}` {
		t.Fatalf("body = %s", got)
	}
	if _, err := c.FinishLogin(ctx, "u1", url.Values{"error": {"access_denied"}}); !errors.Is(err, connector.ErrLoginCancelled) {
		t.Fatalf("cancelled = %v", err)
	}
	if _, err := c.FinishLogin(ctx, "u1", url.Values{}); !errors.Is(err, connector.ErrBadPublicToken) {
		t.Fatalf("no code = %v", err)
	}
	f.answers["POST /sessions"] = say(422, `{"error":"EXPIRED_AUTHORIZATION_CODE"}`)
	if _, err := c.FinishLogin(ctx, "u1", url.Values{"code": {"x"}}); !errors.Is(err, connector.ErrBadPublicToken) {
		t.Fatalf("expired code = %v", err)
	}
}

func TestALoginThatShowsNoAccountIsClosed(t *testing.T) {
	f, c := newFake(t)
	f.answers["POST /sessions"] = say(200, `{"session_id":"s-2","accounts":[]}`)
	f.answers["DELETE /sessions/s-2"] = say(200, `{"message":"OK"}`)
	_, err := c.FinishLogin(ctx, "u1", url.Values{"code": {"x"}})
	var e *connector.Error
	if !errors.As(err, &e) || e.Code != "NO_ACCOUNTS_ADDED" || len(f.queries["DELETE /sessions/s-2"]) != 1 {
		t.Fatalf("err = %v, deletes = %d", err, len(f.queries["DELETE /sessions/s-2"]))
	}
}

func TestAccountsAndBalances(t *testing.T) {
	f, c := newFake(t)
	item := linked(t, f, c, "u1")
	f.answers["GET /accounts/u-cur/balances"] = say(200, `{"balances":[
		{"balance_type":"ITAV","reference_date":"2026-11-18","balance_amount":{"currency":"EUR","amount":"1500.00"}},
		{"balance_type":"CLBD","reference_date":"2026-11-16","balance_amount":{"currency":"EUR","amount":"900.00"}},
		{"balance_type":"CLBD","reference_date":"2026-11-17","balance_amount":{"currency":"EUR","amount":"1000.10"}}]}`)
	// a deferred debit card (BPCE): its negative available balance is purchases that come as lines at the statement
	f.answers["GET /accounts/u-card/balances"] = say(200, `{"balances":[
		{"balance_type":"ITAV","reference_date":"2026-11-30","balance_amount":{"currency":"EUR","amount":"-120.50"}},
		{"balance_type":"PRCD","reference_date":"2026-10-31","balance_amount":{"currency":"EUR","amount":"-1500.00"}}]}`)
	accs, err := c.Accounts(ctx, item.AccessToken)
	if err != nil || accs.InstitutionName != "Banque Test" || len(accs.List) != 2 {
		t.Fatalf("accounts = %+v, %v", accs, err)
	}
	cur, card := accs.List[0], accs.List[1]
	if cur.ID != "d746f459f8a1d4ea921b8404983e77f4" || cur.Name != "Compte courant" || cur.Mask != "1234" || cur.Type != "depository" || cur.Subtype != "checking" || cur.Currency != "EUR" {
		t.Errorf("current = %+v", cur)
	}
	if b := cur.Balance; b == nil || b.Current.Minor() != 100010 || b.Available.Minor() != 150000 || b.AsOf.Format(time.DateOnly) != "2026-11-17" || b.ClosedOn != "2026-11-17" {
		t.Errorf("current balance = %+v", b)
	}
	if card.Name != "Carte" || card.Mask != "9876" || card.Type != "credit" {
		t.Errorf("card = %+v", card)
	}
	if card.Balance != nil {
		t.Errorf("card balance = %+v", card.Balance)
	}

	f.answers["GET /accounts/u-card/balances"] = say(200, `{"balances":[{"balance_type":"ITBD","balance_amount":{"currency":"EUR","amount":"-80"}}]}`)
	if accs, err = c.Accounts(ctx, item.AccessToken); err != nil {
		t.Fatal(err)
	}
	if b := accs.List[1].Balance; b == nil || b.Current.Minor() != -8000 || b.Limit.Minor() != 200000 || !b.AsOf.IsZero() || b.ClosedOn != "" {
		t.Errorf("booked card balance = %+v", b)
	}

	// credit left on a card says nothing of what is owed; an account whose balance fails is still there
	f.answers["GET /accounts/u-card/balances"] = say(200, `{"balances":[{"balance_type":"ITAV","balance_amount":{"currency":"EUR","amount":"1800"}}]}`)
	f.answers["GET /accounts/u-cur/balances"] = say(400, `{"error":"ASPSP_ERROR"}`)
	accs, err = c.Accounts(ctx, item.AccessToken)
	if err != nil || len(accs.List) != 2 || accs.List[0].Balance != nil || accs.List[1].Balance != nil {
		t.Fatalf("accounts = %+v, %v", accs, err)
	}
}

const nothing = `{"transactions":[]}`

func TestSyncReadsThePagesThenOverlaps(t *testing.T) {
	f, c := newFake(t)
	item := linked(t, f, c, "u1")
	f.answers["GET /accounts/u-card/transactions"] = say(200, nothing)
	const cur = "GET /accounts/u-cur/transactions"
	f.answers[cur] = func(r *http.Request) (int, string) {
		switch r.URL.Query().Get("continuation_key") {
		case "":
			return 200, `{"transactions":[],"continuation_key":"k2"}`
		case "k2":
			return 200, `{"transactions":[
				{"entry_reference":"1","transaction_amount":{"currency":"EUR","amount":"12.34"},"credit_debit_indicator":"DBIT","status":"BOOK","booking_date":"2026-11-10","transaction_date":"2026-11-08","creditor":{"name":"Boulangerie"},"remittance_information":["CB  Boulangerie","08/11"]},
				{"entry_reference":"2","transaction_amount":{"currency":"EUR","amount":"2000"},"credit_debit_indicator":"CRDT","status":"BOOK","booking_date":"2026-11-02","debtor":{"name":"Employeur"}},
				{"entry_reference":"3","transaction_amount":{"currency":"EUR","amount":"5"},"credit_debit_indicator":"DBIT","status":"RJCT","booking_date":"2026-11-02"},
				{"entry_reference":"4","transaction_amount":{"currency":"EUR","amount":"0.001"},"credit_debit_indicator":"DBIT","status":"BOOK","booking_date":"2026-11-02"}]}`
		}
		return 422, `{"error":"WRONG_CONTINUATION_KEY"}`
	}
	p, err := c.Sync(ctx, item.AccessToken, "", nil)
	if err != nil || len(p.Listed) != 3 || p.HasMore || !p.HistoryComplete || p.NextCursor != "2026-11-18" {
		t.Fatalf("page = %+v, %v", p, err)
	}
	if q := f.queries[cur][1].Encode(); q != "continuation_key=k2&date_from=2024-11-18&strategy=longest" {
		t.Errorf("first query = %s", q)
	}
	a, b := p.Listed[0], p.Listed[1]
	if a.AccountID != "d746f459f8a1d4ea921b8404983e77f4" || a.Amount.Minor() != -1234 || a.Date != "2026-11-10" || a.Description != "CB Boulangerie 08/11" || a.MerchantName != "Boulangerie" || a.Pending {
		t.Errorf("debit = %+v", a)
	}
	if b.Amount.Minor() != 200000 || b.Description != "Employeur" {
		t.Errorf("credit = %+v", b)
	}
	if p.Listed[2].Unsupported != connector.SkipInexact {
		t.Errorf("inexact = %+v", p.Listed[2])
	}

	f.answers[cur] = say(200, nothing)
	if _, err := c.Sync(ctx, item.AccessToken, "2026-11-17", nil); err != nil {
		t.Fatal(err)
	}
	if q := f.queries[cur][2].Encode(); q != "date_from=2026-11-07&date_to=2026-11-18" {
		t.Errorf("next query = %s", q)
	}
}

func TestSyncTakesWhatThereIsWhenThePeriodIsRefused(t *testing.T) {
	f, c := newFake(t)
	item := linked(t, f, c, "u1")
	f.answers["GET /accounts/u-card/transactions"] = say(400, `{"error":"ASPSP_ACCOUNT_NOT_ACCESSIBLE"}`)
	f.answers["GET /accounts/u-cur/transactions"] = func(r *http.Request) (int, string) {
		if r.URL.Query().Get("strategy") != "longest" {
			return 422, `{"error":"WRONG_TRANSACTIONS_PERIOD"}`
		}
		return 200, `{"transactions":[{"entry_reference":"1","transaction_amount":{"currency":"EUR","amount":"1"},"credit_debit_indicator":"DBIT","status":"BOOK","booking_date":"2026-11-10"}]}`
	}
	if p, err := c.Sync(ctx, item.AccessToken, "2026-11-17", nil); err != nil || len(p.Listed) != 1 {
		t.Fatalf("page = %+v, %v", p, err)
	}
}

func TestAnAccountThatCouldNotBeReadIsReadFromWhereItStopped(t *testing.T) {
	f, c := newFake(t)
	item := linked(t, f, c, "u1")
	f.answers["GET /accounts/u-cur/transactions"] = say(200, nothing)
	const card = "GET /accounts/u-card/transactions"
	refused := say(400, `{"error":"ASPSP_ACCOUNT_NOT_ACCESSIBLE"}`)
	for _, x := range []struct{ cursor, from string }{{"2026-10-20", "2026-10-10"}, {"", "2024-11-18"}} {
		f.answers[card] = refused
		cursor := x.cursor
		for range 2 { // the day it was last read is kept as long as it takes
			p, err := c.Sync(ctx, item.AccessToken, cursor, nil)
			if err != nil || len(p.Removed) != 0 || !strings.HasPrefix(p.NextCursor, "2026-11-18 ") {
				t.Fatalf("page = %+v, %v", p, err)
			}
			cursor = p.NextCursor
		}
		f.answers[card] = say(200, nothing)
		p, err := c.Sync(ctx, item.AccessToken, cursor, nil)
		if err != nil || p.NextCursor != "2026-11-18" || len(p.Removed) != 0 {
			t.Fatalf("page = %+v, %v", p, err)
		}
		q, others := f.queries[card], f.queries["GET /accounts/u-cur/transactions"]
		if got := q[len(q)-1].Get("date_from"); got != x.from {
			t.Errorf("after %q: read from %s, want %s", x.cursor, got, x.from)
		}
		if got := others[len(others)-1].Get("date_from"); got != "2026-11-08" {
			t.Errorf("the other account is read from %s", got)
		}
	}
}

func TestDeferredCardPurchasesArePendingThenBookedUnderOneID(t *testing.T) {
	f, c := newFake(t)
	item := linked(t, f, c, "u1")
	f.answers["GET /accounts/u-cur/transactions"] = say(200, nothing)
	const card = "GET /accounts/u-card/transactions"
	f.answers[card] = say(200, `{"transactions":[{"entry_reference":"20261112-1","transaction_amount":{"currency":"EUR","amount":"30"},"credit_debit_indicator":"DBIT","status":"OTHR","value_date":"2026-11-30","transaction_date":"2026-11-12","remittance_information":["Train"]}]}`)
	p, err := c.Sync(ctx, item.AccessToken, "", nil)
	if err != nil || len(p.Listed) != 1 || !p.Listed[0].Pending || p.Listed[0].Date != "2026-11-12" {
		t.Fatalf("page = %+v, %v", p, err)
	}
	f.answers[card] = say(200, `{"transactions":[{"entry_reference":"20261112-1","transaction_amount":{"currency":"EUR","amount":"30"},"credit_debit_indicator":"DBIT","status":"BOOK","booking_date":"2026-11-30","value_date":"2026-11-30","transaction_date":"2026-11-12","remittance_information":["Train"]}]}`)
	q, err := c.Sync(ctx, item.AccessToken, p.NextCursor, nil)
	if err != nil || len(q.Listed) != 1 || q.Listed[0].Pending || q.Listed[0].Date != "2026-11-12" || q.Listed[0].ID != p.Listed[0].ID || len(q.Removed) != 0 {
		t.Fatalf("page = %+v, %v", q, err)
	}
}

func TestAPendingLineBookedUnderAnotherIDIsRemoved(t *testing.T) {
	f, c := newFake(t)
	item := linked(t, f, c, "u1")
	f.answers["GET /accounts/u-card/transactions"] = say(200, nothing)
	const cur = "GET /accounts/u-cur/transactions"
	const line = `{"transaction_amount":{"currency":"EUR","amount":"3"},"credit_debit_indicator":"DBIT","transaction_date":"2026-11-17","remittance_information":["Coffee"],`
	f.answers[cur] = say(200, `{"transactions":[`+line+`"status":"PDNG"},`+line+`"status":"PDNG"}]}`)
	p, err := c.Sync(ctx, item.AccessToken, "", nil)
	if err != nil || len(p.Listed) != 2 || p.Listed[0].ID == p.Listed[1].ID {
		t.Fatalf("page = %+v, %v", p, err)
	}
	f.answers[cur] = say(200, `{"transactions":[`+line+`"status":"PDNG"},`+line+`"status":"BOOK","booking_date":"2026-11-17"}]}`)
	q, err := c.Sync(ctx, item.AccessToken, p.NextCursor, nil)
	if err != nil || len(q.Listed) != 2 || len(q.Removed) != 1 || q.Removed[0] != p.Listed[1].ID {
		t.Fatalf("page = %+v, %v; before %+v", q, err, p.Listed)
	}
	for _, l := range q.Listed {
		if l.Pending != (l.ID == p.Listed[0].ID) {
			t.Errorf("line = %+v", l)
		}
	}
}

func TestLineIDsSurviveANewLoginAndDifferBetweenUsers(t *testing.T) {
	f, c := newFake(t)
	f.answers["GET /accounts/u-card/transactions"] = say(200, nothing)
	f.answers["GET /accounts/u-cur/transactions"] = say(200, `{"transactions":[
		{"entry_reference":"1","transaction_amount":{"currency":"EUR","amount":"1"},"credit_debit_indicator":"DBIT","status":"BOOK","booking_date":"2026-11-10"},
		{"entry_reference":"1","transaction_amount":{"currency":"EUR","amount":"2"},"credit_debit_indicator":"DBIT","status":"BOOK","booking_date":"2026-11-10"}]}`)
	ids := func(user string) [2]string {
		p, err := c.Sync(ctx, linked(t, f, c, user).AccessToken, "", nil)
		if err != nil || len(p.Listed) != 2 {
			t.Fatalf("page = %+v, %v", p, err)
		}
		return [2]string{p.Listed[0].ID, p.Listed[1].ID}
	}
	check := func(what string) {
		t.Helper()
		a, again, b := ids("u1"), ids("u1"), ids("u2")
		if a != again || a[0] == a[1] || a[0] == b[0] || a[1] == b[1] {
			t.Fatalf("%s: ids = %v %v %v", what, a, again, b)
		}
	}
	check("a reference repeated with another amount")
	const line = `"transaction_amount":{"currency":"EUR","amount":"1"},"credit_debit_indicator":"DBIT","remittance_information":["Coffee"],"status":`
	for what, rows := range map[string]string{
		"a reference repeated another day": `{"entry_reference":"1",` + line + `"BOOK","booking_date":"2026-11-10"},{"entry_reference":"1",` + line + `"BOOK","booking_date":"2026-11-11"}`,
		"booked without a reference":       `{` + line + `"BOOK","booking_date":"2026-11-10"},{` + line + `"BOOK","booking_date":"2026-11-10"}`,
		"pending without a reference":      `{` + line + `"PDNG","transaction_date":"2026-11-17"},{` + line + `"PDNG","transaction_date":"2026-11-17"}`,
	} {
		f.answers["GET /accounts/u-cur/transactions"] = say(200, `{"transactions":[`+rows+`]}`)
		check(what)
	}
}

func TestAccountsOfOneIBANAndWithoutACurrency(t *testing.T) {
	f, c := newFake(t)
	f.answers["POST /sessions"] = say(200, `{"session_id":"s-1","aspsp":{"name":"Banque Test"},"accounts":[
		{"uid":"u-eur","identification_hash":"h-1","cash_account_type":"CACC","currency":"EUR"},
		{"uid":"u-usd","identification_hash":"h-1","cash_account_type":"CACC","currency":"USD"},
		{"uid":"u-unsaid","identification_hash":"h-2","cash_account_type":"CACC","currency":"XXX"},
		{"uid":"u-several","identification_hash":"h-3","cash_account_type":"CACC","currency":"XXX"}]}`)
	f.answers["GET /accounts/u-unsaid/balances"] = say(200, `{"balances":[{"balance_type":"CLBD","balance_amount":{"currency":"EUR","amount":"10"}}]}`)
	f.answers["GET /accounts/u-several/balances"] = say(200, `{"balances":[{"balance_type":"CLBD","balance_amount":{"currency":"EUR","amount":"10"}},
		{"balance_type":"CLBD","balance_amount":{"currency":"USD","amount":"20"}}]}`)
	item, err := c.FinishLogin(ctx, "u1", url.Values{"code": {"c-1"}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Accounts(ctx, item.AccessToken)
	if err != nil || len(got.List) != 4 {
		t.Fatalf("accounts = %+v, %v", got, err)
	}
	eur, usd, unsaid, several := got.List[0], got.List[1], got.List[2], got.List[3]
	if eur.ID == usd.ID {
		t.Errorf("two currencies of one IBAN share the id %s", eur.ID)
	}
	if unsaid.Currency != "EUR" || unsaid.Balance == nil || unsaid.Balance.Current.Minor() != 1000 {
		t.Errorf("currency not said = %+v", unsaid)
	}
	if several.Currency != "" || several.Balance != nil {
		t.Errorf("several currencies = %+v", several)
	}
}

func TestErrorsNeverTellMoreThanACode(t *testing.T) {
	f, c := newFake(t)
	item := linked(t, f, c, "u1")
	const cur = "GET /accounts/u-cur/transactions"
	for _, x := range []struct {
		status int
		code   string
		want   error
	}{
		{401, "EXPIRED_SESSION", connector.ErrLoginRequired}, {401, "REVOKED_SESSION", connector.ErrLoginRequired},
		{429, "ASPSP_RATE_LIMIT_EXCEEDED", connector.ErrRateLimited}, {429, "", connector.ErrRateLimited},
		{404, "SESSION_DOES_NOT_EXIST", connector.ErrItemGone}, {400, "ASPSP_ERROR", nil},
	} {
		body, _ := json.Marshal(map[string]string{"error": x.code, "message": "about FR76"})
		f.answers[cur] = say(x.status, string(body))
		_, err := c.Sync(ctx, item.AccessToken, "", nil)
		if err == nil || strings.Contains(err.Error(), "FR76") || (x.want != nil && !errors.Is(err, x.want)) {
			t.Errorf("%d %s = %v, want %v", x.status, x.code, err, x.want)
		}
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := c.Sync(stopped, item.AccessToken, "", nil); !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "u-cur") {
		t.Errorf("transport error = %v", err)
	}
}

func TestRemove(t *testing.T) {
	f, c := newFake(t)
	item := linked(t, f, c, "u1")
	f.answers["DELETE /sessions/s-1"] = say(200, `{"message":"OK"}`)
	if err := c.Remove(ctx, item.AccessToken); err != nil {
		t.Fatal(err)
	}
	f.answers["DELETE /sessions/s-1"] = say(401, `{"error":"EXPIRED_SESSION"}`)
	if err := c.Remove(ctx, item.AccessToken); !errors.Is(err, connector.ErrItemGone) {
		t.Fatalf("expired = %v", err)
	}
}

func TestAccountsHideWhatIsNotANameOrANumber(t *testing.T) {
	f, c := newFake(t)
	f.answers["POST /sessions"] = say(200, `{"session_id":"s-1","aspsp":{"name":"Banque Test"},"accounts":[
		{"uid":"u-1","identification_hash":"h-1","account_id":{"iban":"FR7600000000000000000001234"},"details":"features:IP,SCT","cash_account_type":"CACC","currency":"XXX"},
		{"uid":"u-2","identification_hash":"h-2","account_id":{"iban":"FR7600000000000000000005678"},"details":"features:IP","product":"Joint","cash_account_type":"CACC","currency":"XXX"},
		{"uid":"u-3","identification_hash":"h-3","account_id":{"other":{"identification":"c29tZSBjYXJkKA=="}},"details":"Visa","cash_account_type":"CARD","currency":"XXX"}]}`)
	item, err := c.FinishLogin(ctx, "u1", url.Values{"code": {"c-1"}, "state": {"st"}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Accounts(ctx, item.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	want := [][2]string{{"Banque Test", "1234"}, {"Joint", "5678"}, {"Visa", ""}}
	if len(got.List) != len(want) {
		t.Fatalf("accounts = %+v", got.List)
	}
	for i, a := range got.List {
		if [2]string{a.Name, a.Mask} != want[i] {
			t.Errorf("account %d = %q %q, want %q", i, a.Name, a.Mask, want[i])
		}
	}
}

func TestAnAccountNotWantedIsNotRead(t *testing.T) {
	f, c := newFake(t)
	item := linked(t, f, c, "u1")
	accs, err := c.Accounts(ctx, item.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	f.answers["GET /accounts/u-cur/transactions"] = say(200, nothing)
	f.answers["GET /accounts/u-card/transactions"] = say(400, `{"error":"ASPSP_ERROR"}`)
	if _, err := c.Sync(ctx, item.AccessToken, "", nil); err == nil {
		t.Fatal("want the error of an account that is wanted")
	}
	if _, err := c.Sync(ctx, item.AccessToken, "", []string{accs.List[1].ID}); err != nil {
		t.Fatal(err)
	}
}
