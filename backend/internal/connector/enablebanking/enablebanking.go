// Package enablebanking is the Enable Banking adapter (European open banking, ADR 0029) of connector.RedirectLinker, over
// net/http. Requests are signed with the application's private key; the key, the sessions and the accounts' numbers are
// never logged, and Enable Banking's error messages are dropped (only error codes surface).
//
// What shapes it: a login (a "session") lasts as long as the bank allows, 180 days for most, then another one is needed; an
// account's uid is only good within its session, its identification hash for ever; many banks answer 4 reads a day without
// their customer, and give more than 90 days of history only in the first hour after a login.
package enablebanking

import (
	"bytes"
	"cmp"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/Rombond/budgestify/backend/internal/connector"
	"github.com/Rombond/budgestify/backend/internal/money"
)

const (
	defaultBaseURL = "https://api.enablebanking.com"
	// SyncInterval leaves one of the 4 daily reads many banks allow to a sync asked by the User.
	SyncInterval = 8 * time.Hour
	// historyDays is how far back the first sync asks; the bank gives what it has.
	historyDays = 730
	// recentDays is what every bank gives at any time.
	recentDays = 89
	// overlapDays are read again at each sync, for lines posted late.
	overlapDays = 10
	// unreadMark starts what the cursor says of an account that could not be read (see Sync); no line's id starts with it.
	unreadMark = "!"
	// maxPages bounds one account's transactions in one sync.
	maxPages = 200
	// defaultConsent is for a bank that does not say how long a login may last.
	defaultConsent = 90 * 24 * time.Hour
)

// Countries are those Enable Banking documents banks for (https://enablebanking.com/docs/markets/).
var Countries = []string{"AT", "BE", "BG", "CY", "CZ", "DE", "DK", "EE", "ES", "FI", "FR", "GR", "HR", "HU", "IE", "IS", "IT",
	"LI", "LT", "LU", "LV", "MT", "NL", "NO", "PL", "PT", "RO", "SE", "SI", "SK"}

// Config is the client's settings.
type Config struct {
	// AppID is the application's id, PrivateKey its RSA key (PEM). The application says whether it is a sandbox.
	AppID      string
	PrivateKey []byte
	// BaseURL overrides the API's URL (tests).
	BaseURL string
	// HTTPClient defaults to one with a 30 s timeout.
	HTTPClient *http.Client
	Now        func() time.Time
}

// Client is the adapter.
type Client struct {
	appID, base string
	key         *rsa.PrivateKey
	http        *http.Client
	now         func() time.Time
}

var (
	_ connector.Connector      = (*Client)(nil)
	_ connector.RedirectLinker = (*Client)(nil)
)

// New is an Enable Banking client (error without an id or a readable RSA key; it never quotes the key).
func New(cfg Config) (*Client, error) {
	if cfg.AppID == "" {
		return nil, errors.New("enable banking: no application id")
	}
	key, err := parseKey(cfg.PrivateKey)
	if err != nil {
		return nil, err
	}
	h := cfg.HTTPClient
	if h == nil {
		h = &http.Client{Timeout: 30 * time.Second}
	}
	// never follow a redirect: the request carries a signed token
	hc := *h
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c := &Client{appID: cfg.AppID, base: cmp.Or(cfg.BaseURL, defaultBaseURL), key: key, http: &hc, now: cfg.Now}
	if c.now == nil {
		c.now = time.Now
	}
	return c, nil
}

func parseKey(b []byte) (*rsa.PrivateKey, error) {
	bad := errors.New("enable banking: the private key must be an unencrypted RSA key in PEM")
	block, _ := pem.Decode(b)
	if block == nil {
		return nil, bad
	}
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, bad
	}
	if r, ok := k.(*rsa.PrivateKey); ok {
		return r, nil
	}
	return nil, bad
}

// jwt is the token that signs a request (RS256, kid = the application's id).
func (c *Client) jwt() (string, error) {
	part := func(v any) (string, error) {
		b, err := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(b), err
	}
	head, err := part(map[string]string{"typ": "JWT", "alg": "RS256", "kid": c.appID})
	if err != nil {
		return "", err
	}
	iat := c.now().Unix()
	body, err := part(map[string]any{"iss": "enablebanking.com", "aud": "api.enablebanking.com", "iat": iat, "exp": iat + 3600})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(head + "." + body))
	sig, err := rsa.SignPKCS1v15(rand.Reader, c.key, crypto.SHA256, sum[:])
	if err != nil {
		return "", errors.New("enable banking: cannot sign with the private key")
	}
	return head + "." + body + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

// call sends a request and decodes the answer into out. op names it in errors: a path may hold a session's id.
func (c *Client) call(ctx context.Context, op, method, path string, query url.Values, body, out any) error {
	var in io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		in = bytes.NewReader(b)
	}
	u := c.base + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, in)
	if err != nil {
		return fmt.Errorf("enable banking %s: bad request", op)
	}
	tok, err := c.jwt()
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) { // it quotes the URL, which names the session or the account
			err = ue.Err
		}
		return fmt.Errorf("enable banking %s: %w", op, err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		return fmt.Errorf("enable banking %s: %w", op, err)
	}
	if res.StatusCode != http.StatusOK {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		return mapError(res.StatusCode, e.Error)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("enable banking %s: the answer is not the JSON expected", op)
	}
	return nil
}

func mapError(status int, code string) error {
	switch code {
	case "EXPIRED_SESSION", "REVOKED_SESSION", "CLOSED_SESSION", "WRONG_SESSION_STATUS", "ASPSP_PSU_ACTION_REQUIRED":
		return connector.ErrLoginRequired
	case "SESSION_DOES_NOT_EXIST":
		return connector.ErrItemGone
	case "WRONG_AUTHORIZATION_CODE", "EXPIRED_AUTHORIZATION_CODE", "ALREADY_AUTHORIZED":
		return connector.ErrBadPublicToken
	case "ASPSP_RATE_LIMIT_EXCEEDED":
		return connector.ErrRateLimited
	}
	if status == http.StatusTooManyRequests {
		return connector.ErrRateLimited
	}
	return &connector.Error{Code: cmp.Or(code, fmt.Sprintf("HTTP_%d", status))}
}

// hasCode tells whether err is the provider's error code.
func hasCode(err error, code string) bool {
	var e *connector.Error
	return errors.As(err, &e) && e.Code == code
}

type aspsp struct {
	Name    string `json:"name"`
	Country string `json:"country"`
	// MaxConsent is how long a login may last, in seconds.
	MaxConsent int64 `json:"maximum_consent_validity"`
}

func (c *Client) aspsps(ctx context.Context, country string) ([]aspsp, error) {
	var out struct {
		List []aspsp `json:"aspsps"`
	}
	err := c.call(ctx, "banks", http.MethodGet, "/aspsps", url.Values{"country": {country}, "psu_type": {"personal"}, "service": {"AIS"}}, nil, &out)
	return out.List, err
}

// Banks implements connector.RedirectLinker. A bank's id is its country and name, "FR:La Banque Postale": Enable Banking has no other.
func (c *Client) Banks(ctx context.Context, country string) ([]connector.Bank, error) {
	list, err := c.aspsps(ctx, country)
	if err != nil {
		return nil, err
	}
	out := make([]connector.Bank, 0, len(list))
	for _, b := range list {
		out = append(out, connector.Bank{ID: b.Country + ":" + b.Name, Name: b.Name})
	}
	return out, nil
}

// StartLogin implements connector.RedirectLinker (POST /auth), for as long as the bank allows.
func (c *Client) StartLogin(ctx context.Context, r connector.LoginRequest) (connector.Login, error) {
	country, name, _ := strings.Cut(r.BankID, ":")
	list, err := c.aspsps(ctx, country)
	if err != nil {
		return connector.Login{}, err
	}
	i := slices.IndexFunc(list, func(b aspsp) bool { return b.Name == name && b.Country == country })
	if i < 0 {
		return connector.Login{}, &connector.Error{Code: "UNKNOWN_BANK"}
	}
	lasts := defaultConsent
	if s := list[i].MaxConsent; s > 0 {
		lasts = time.Duration(s) * time.Second
	}
	if lasts > time.Hour {
		lasts -= time.Minute // the limit counts from their clock
	}
	var out struct {
		URL string `json:"url"`
	}
	err = c.call(ctx, "auth", http.MethodPost, "/auth", nil, map[string]any{
		"access":       map[string]string{"valid_until": c.now().UTC().Add(lasts).Format(time.RFC3339)},
		"aspsp":        map[string]string{"name": name, "country": country},
		"state":        r.State,
		"redirect_url": r.ReturnURL,
		"psu_type":     "personal",
	}, &out)
	return connector.Login{URL: out.URL, Token: r.UserID}, err
}

// access is what the access token holds: the session, and its accounts, which are told in full only when it is made.
type access struct {
	Session string `json:"session"`
	// User keeps the lines' ids of two Users of one bank account apart: they are unique on a server.
	User     string          `json:"user"`
	Bank     string          `json:"bank"`
	Accounts []accessAccount `json:"accounts"`
}

type accessAccount struct {
	UID      string           `json:"uid"`
	Hash     string           `json:"hash"`
	Name     string           `json:"name"`
	Mask     string           `json:"mask"`
	Type     string           `json:"type"` // cash_account_type
	Currency string           `json:"currency"`
	Limit    *decimal.Decimal `json:"limit,omitempty"`
}

// id is the account's for ever. The hash given is often the IBAN's alone, which the accounts in several currencies of one IBAN
// share: the currency tells them apart. It is made shorter: without an IBAN it exceeds the 191 characters an id may have.
func (x accessAccount) id() string {
	h := sha256.Sum256(fmt.Appendf(nil, "%q %s", x.Hash, x.Currency))
	return hex.EncodeToString(h[:16])
}

func open(accessToken string) (access, error) {
	var a access
	if err := json.Unmarshal([]byte(accessToken), &a); err != nil || a.Session == "" {
		return a, connector.ErrItemGone
	}
	return a, nil
}

type amount struct {
	Currency string          `json:"currency"`
	Amount   decimal.Decimal `json:"amount"`
}

// FinishLogin implements connector.RedirectLinker (POST /sessions).
func (c *Client) FinishLogin(ctx context.Context, token string, query url.Values) (connector.Item, error) {
	if e := query.Get("error"); e != "" {
		if e == "access_denied" {
			return connector.Item{}, connector.ErrLoginCancelled
		}
		return connector.Item{}, &connector.Error{Code: e}
	}
	if query.Get("code") == "" {
		return connector.Item{}, connector.ErrBadPublicToken
	}
	var out struct {
		SessionID string `json:"session_id"`
		Aspsp     aspsp  `json:"aspsp"`
		Accounts  []struct {
			UID       string `json:"uid"`
			Hash      string `json:"identification_hash"`
			AccountID struct {
				IBAN  string `json:"iban"`
				Other struct {
					Identification string `json:"identification"`
				} `json:"other"`
			} `json:"account_id"`
			Details  string  `json:"details"`
			Product  string  `json:"product"`
			Type     string  `json:"cash_account_type"`
			Currency string  `json:"currency"`
			Limit    *amount `json:"credit_limit"`
		} `json:"accounts"`
	}
	if err := c.call(ctx, "sessions", http.MethodPost, "/sessions", nil, map[string]string{"code": query.Get("code")}, &out); err != nil {
		return connector.Item{}, err
	}
	a := access{Session: out.SessionID, User: token, Bank: out.Aspsp.Name}
	for _, x := range out.Accounts {
		if x.UID == "" || x.Hash == "" {
			continue // blocked or closed at the bank: nothing can be read from it
		}
		if strings.HasPrefix(x.Details, "features:") { // what the account can do ("features:IP,SCT"), not what it is called
			x.Details = ""
		}
		acc := accessAccount{UID: x.UID, Hash: x.Hash, Name: cmp.Or(x.Details, x.Product, out.Aspsp.Name),
			Mask: maskOf(cmp.Or(x.AccountID.IBAN, x.AccountID.Other.Identification)), Type: x.Type, Currency: x.Currency}
		if x.Limit != nil && x.Limit.Currency == x.Currency {
			acc.Limit = &x.Limit.Amount
		}
		a.Accounts = append(a.Accounts, acc)
	}
	b, err := json.Marshal(a)
	if err != nil {
		return connector.Item{}, err
	}
	item := connector.Item{ID: a.Session, AccessToken: string(b)}
	if len(a.Accounts) == 0 { // an application in restricted mode only shows the accounts linked to it
		_ = c.Remove(ctx, item.AccessToken)
		return connector.Item{}, &connector.Error{Code: "NO_ACCOUNTS_ADDED"}
	}
	return item, nil
}

// maskOf is the last 4 digits of an account's number, or nothing: some banks give a card an opaque identifier.
func maskOf(number string) string {
	mask := number[max(0, len(number)-4):]
	if strings.Trim(mask, "0123456789") != "" {
		return ""
	}
	return mask
}

// typeOf translates a cash_account_type to Plaid's words.
func typeOf(t string) (typ, subtype string) {
	switch t {
	case "CACC", "CASH":
		return "depository", "checking"
	case "SVGS":
		return "depository", "savings"
	case "CARD":
		return "credit", "credit card"
	case "LOAN":
		return "loan", ""
	}
	return "other", ""
}

// Accounts implements connector.Connector: the session's accounts, with their balances now.
func (c *Client) Accounts(ctx context.Context, accessToken string) (connector.Accounts, error) {
	a, err := open(accessToken)
	if err != nil {
		return connector.Accounts{}, err
	}
	out := connector.Accounts{InstitutionName: a.Bank}
	for _, x := range a.Accounts {
		acc := connector.Account{ID: x.id(), Name: x.Name, Mask: x.Mask}
		acc.Type, acc.Subtype = typeOf(x.Type)
		var bs struct {
			Balances []balance `json:"balances"`
		}
		err := c.call(ctx, "balances", http.MethodGet, "/accounts/"+url.PathEscape(x.UID)+"/balances", nil, nil, &bs)
		var refused *connector.Error
		if err != nil && !errors.As(err, &refused) { // an account the bank gives no balance of is still an account
			return connector.Accounts{}, err
		}
		if x.Currency == "XXX" || x.Currency == "" { // the bank does not say, or there are several: its balances tell
			x.Currency = currencyOf(bs.Balances)
		}
		if acc.Currency = x.Currency; x.Currency != "" {
			acc.Balance = balanceOf(x, bs.Balances, c.now())
		}
		out.List = append(out.List, acc)
	}
	return out, nil
}

type balance struct {
	Amount  amount `json:"balance_amount"`
	Type    string `json:"balance_type"`
	Changed string `json:"last_change_date_time"`
	Date    string `json:"reference_date"`
}

// currencyOf is the one currency of an account's balances ("": none, or several).
func currencyOf(bs []balance) string {
	cur := ""
	for _, b := range bs {
		if c := b.Amount.Currency; c == "" || c == "XXX" || (cur != "" && c != cur) {
			return ""
		}
		cur = b.Amount.Currency
	}
	return cur
}

// Balance types that say what an account holds now, best first: booked, then expected, then available. Opening ones, those of the
// previous period and forecasts would be out of date or wrong.
var balanceTypes = []string{"ITBD", "CLBD", "XPCD", "ITAV", "CLAV", "VALU", "OTHR"}

func isAvailable(t string) bool { return t == "ITAV" || t == "CLAV" }

// balanceOf picks an account's balance (nil: none it can trust).
func balanceOf(x accessAccount, bs []balance, now time.Time) *connector.Balance {
	latest := map[string]balance{}
	for _, b := range bs {
		if old, ok := latest[b.Type]; b.Amount.Currency == x.Currency && (!ok || b.Date > old.Date) {
			latest[b.Type] = b
		}
	}
	var out *connector.Balance
	for _, t := range balanceTypes {
		b, ok := latest[t]
		if !ok || (x.Type == "CARD" && isAvailable(t)) {
			// a card's available balance is the credit left or, negative, the purchases of a deferred debit card not booked
			// yet: they come as lines at the statement, so an opening balance made of it would count them twice
			continue
		}
		held := b.Amount.Amount
		if x.Type == "LOAN" { // owed, whichever sign the bank gives it
			held = held.Abs().Neg()
		}
		cur, err := money.FromDecimal(held, x.Currency)
		if err != nil {
			continue
		}
		out = &connector.Balance{Current: cur}
		if at, err := time.Parse(time.RFC3339, b.Changed); err == nil {
			out.AsOf = at
		} else if at, err := time.Parse(time.DateOnly, b.Date); err == nil && !at.After(now) {
			out.AsOf = at
		}
		if at, err := time.Parse(time.DateOnly, b.Date); t == "CLBD" && err == nil && !at.After(now) {
			out.ClosedOn = b.Date // often yesterday's, when today's lines are already told
		}
		break
	}
	if out == nil {
		return nil
	}
	for _, t := range []string{"ITAV", "CLAV"} {
		if b, ok := latest[t]; ok {
			if av, err := money.FromDecimal(b.Amount.Amount, x.Currency); err == nil {
				out.Available = &av
				break
			}
		}
	}
	if x.Limit != nil {
		if l, err := money.FromDecimal(*x.Limit, x.Currency); err == nil {
			out.Limit = &l
		}
	}
	return out
}

type party struct {
	Name string `json:"name"`
}

type transaction struct {
	Reference       string   `json:"entry_reference"`
	Amount          amount   `json:"transaction_amount"`
	Creditor        party    `json:"creditor"`
	Debtor          party    `json:"debtor"`
	Direction       string   `json:"credit_debit_indicator"`
	Status          string   `json:"status"`
	BookingDate     string   `json:"booking_date"`
	ValueDate       string   `json:"value_date"`
	TransactionDate string   `json:"transaction_date"`
	Remittance      []string `json:"remittance_information"`
	Code            struct {
		Description string `json:"description"`
	} `json:"bank_transaction_code"`
}

// Sync implements connector.Connector: the whole period since cursor, of every account, in one page. The cursor is the day it
// was read, then the ids of the lines pending that day: a bank often gives another id to a line once it is booked, or none
// before, so those no longer pending are told removed. An account the bank did not let read that day is there too, as unreadMark,
// its id, ":" and the day it was last read (none: never): once it can be read again, its lines are asked from there.
func (c *Client) Sync(ctx context.Context, accessToken, cursor string, skip []string) (connector.SyncPage, error) {
	a, err := open(accessToken)
	if err != nil {
		return connector.SyncPage{}, err
	}
	day, before, _ := strings.Cut(cursor, " ")
	var waiting []string // the ids of the lines pending then
	unread := map[string]string{}
	for _, f := range strings.Fields(before) {
		if f, is := strings.CutPrefix(f, unreadMark); is {
			id, last, _ := strings.Cut(f, ":")
			unread[id] = last
		} else {
			waiting = append(waiting, f)
		}
	}
	_, _, next, err := connector.Window(day, c.now(), historyDays, overlapDays)
	if err != nil {
		return connector.SyncPage{}, err
	}
	var booked, pending []connector.Transaction
	for _, x := range a.Accounts {
		if slices.Contains(skip, x.id()) {
			continue
		}
		last, was := unread[x.id()]
		if !was {
			last = day
		}
		from, to, _, err := connector.Window(last, c.now(), historyDays, overlapDays)
		if err != nil {
			return connector.SyncPage{}, err
		}
		rows, err := c.transactions(ctx, x.UID, from, to)
		if hasCode(err, "ASPSP_ACCOUNT_NOT_ACCESSIBLE") {
			next += " " + unreadMark + x.id() + ":" + last
			continue // the bank shows this account but not its lines: the others must not wait for it
		}
		if err != nil {
			return connector.SyncPage{}, err
		}
		for _, r := range rows {
			switch t := convert(a.User, x, r); r.Status {
			case "BOOK":
				booked = append(booked, t)
			case "PDNG", "HOLD", "OTHR": // OTHR: the purchases of a deferred debit card until its statement (BPCE)
				t.Pending = true
				pending = append(pending, t)
			}
			// cancelled, rejected or scheduled: not a movement
		}
	}
	// apart: the rank of a booked line must not depend on the pending ones, which go away
	fillIDs(a.User, booked, "h-")
	fillIDs(a.User, pending, "p-") // never the id of a booked line that says the same
	now := map[string]bool{}
	for _, t := range booked {
		now[t.ID] = true
	}
	for _, t := range pending {
		now[t.ID] = true
		next += " " + t.ID
	}
	var removed []string
	for _, id := range waiting {
		if !now[id] {
			removed = append(removed, id)
		}
	}
	return connector.SyncPage{Listed: append(booked, pending...), Removed: removed, NextCursor: next, HistoryComplete: true}, nil
}

// fillIDs is connector.FillIDs with ids of user's own (see access.User), which start with prefix.
func fillIDs(user string, txs []connector.Transaction, prefix string) {
	connector.FillIDs(txs)
	for i, t := range txs {
		if id, made := strings.CutPrefix(t.ID, "h-"); made {
			h := sha256.Sum256(fmt.Appendf(nil, "%q %s", user, id))
			txs[i].ID = prefix + hex.EncodeToString(h[:16])
		}
	}
}

// transactions reads every page of an account's period.
func (c *Client) transactions(ctx context.Context, uid, from, to string) ([]transaction, error) {
	// beyond what every bank gives, "longest" asks for what there is instead of failing
	longest := from < c.now().UTC().AddDate(0, 0, -recentDays).Format(time.DateOnly)
	rows, err := c.pages(ctx, uid, from, to, longest)
	if !longest && hasCode(err, "WRONG_TRANSACTIONS_PERIOD") {
		return c.pages(ctx, uid, from, to, true)
	}
	return rows, err
}

func (c *Client) pages(ctx context.Context, uid, from, to string, longest bool) ([]transaction, error) {
	q := url.Values{"date_from": {from}, "date_to": {to}}
	if longest {
		q = url.Values{"date_from": {from}, "strategy": {"longest"}}
	}
	var out []transaction
	for range maxPages {
		var p struct {
			Transactions []transaction `json:"transactions"`
			Continuation string        `json:"continuation_key"`
		}
		if err := c.call(ctx, "transactions", http.MethodGet, "/accounts/"+url.PathEscape(uid)+"/transactions", q, nil, &p); err != nil {
			return nil, err
		}
		out = append(out, p.Transactions...)
		if p.Continuation == "" { // an empty page with a key is not the last one
			return out, nil
		}
		q.Set("continuation_key", p.Continuation)
	}
	return nil, &connector.Error{Code: "TOO_MANY_PAGES"}
}

func convert(user string, x accessAccount, r transaction) connector.Transaction {
	said := strings.Join(strings.Fields(strings.Join(r.Remittance, " ")), " ")
	other := r.Creditor.Name
	value := r.Amount.Amount.Abs() // the indicator tells the direction, whatever the sign
	if r.Direction == "CRDT" {
		other = r.Debtor.Name
	} else {
		value = value.Neg()
	}
	t := connector.Transaction{AccountID: x.id(), Description: cmp.Or(said, other, r.Code.Description), MerchantName: other,
		OriginalDescription: said, Date: cmp.Or(r.BookingDate, r.ValueDate, r.TransactionDate)}
	// a deferred debit card books a month of purchases on one day, which may be in the future until then
	if x.Type == "CARD" || r.Status != "BOOK" {
		t.Date = cmp.Or(r.TransactionDate, r.BookingDate, r.ValueDate)
	}
	amt, err := money.FromDecimal(value, r.Amount.Currency)
	switch {
	case r.Amount.Currency == "" || errors.Is(err, money.ErrUnknownCurrency):
		t.Unsupported = connector.SkipNoCurrency
	case err != nil || (r.Direction != "CRDT" && r.Direction != "DBIT"):
		t.Unsupported = connector.SkipInexact
	default:
		t.Amount = amt
	}
	if r.Reference != "" { // unique within its account only, and some banks repeat it: the day and the amount tell those apart
		h := sha256.Sum256(fmt.Appendf(nil, "%q %s %q %s %s %s", user, x.id(), r.Reference, t.Date, value.String(), r.Amount.Currency))
		t.ID = "r-" + hex.EncodeToString(h[:16])
	}
	return t
}

// Remove implements connector.Connector (DELETE /sessions/{id}), which ends the consent at the bank too.
func (c *Client) Remove(ctx context.Context, accessToken string) error {
	a, err := open(accessToken)
	if err != nil {
		return err
	}
	var out struct{}
	err = c.call(ctx, "remove", http.MethodDelete, "/sessions/"+url.PathEscape(a.Session), nil, nil, &out)
	if errors.Is(err, connector.ErrLoginRequired) { // already over
		return connector.ErrItemGone
	}
	return err
}
