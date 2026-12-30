// Package plaid is the Plaid adapter of connector.Connector, over net/http (ADR 0008). It speaks only the few
// endpoints Budgestify needs. Credentials and access tokens travel in request bodies and are never logged;
// Plaid's error messages are dropped (only error codes surface).
package plaid

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/Rombond/budgestify/backend/internal/connector"
	"github.com/Rombond/budgestify/backend/internal/money"
)

// Base URLs of Plaid's environments.
var envURLs = map[string]string{
	"sandbox":    "https://sandbox.plaid.com",
	"production": "https://production.plaid.com",
}

// Config is the Plaid client's settings.
type Config struct {
	ClientID, Secret string
	Env              string // sandbox | production
	// BaseURL overrides Env's URL (tests).
	BaseURL string
	// CountryCodes for Link (default CA, US); Language of Link (default en).
	CountryCodes []string
	Language     string
	// HTTPClient defaults to one with a 30 s timeout.
	HTTPClient *http.Client
}

// Client is the adapter.
type Client struct {
	cfg  Config
	base string
	http *http.Client
}

// New is a Plaid client (error for an unknown Env).
func New(cfg Config) (*Client, error) {
	base := cfg.BaseURL
	if base == "" {
		var ok bool
		if base, ok = envURLs[cfg.Env]; !ok {
			return nil, fmt.Errorf("plaid: unknown environment %q", cfg.Env)
		}
	}
	if len(cfg.CountryCodes) == 0 {
		cfg.CountryCodes = []string{"CA", "US"}
	}
	if cfg.Language == "" {
		cfg.Language = "en"
	}
	h := cfg.HTTPClient
	if h == nil {
		h = &http.Client{Timeout: 30 * time.Second}
	}
	// never follow a redirect: the body carries the credentials
	hc := *h
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	h = &hc
	return &Client{cfg: cfg, base: base, http: h}, nil
}

var (
	_ connector.Connector   = (*Client)(nil)
	_ connector.TokenLinker = (*Client)(nil)
	_ connector.Investments = (*Client)(nil)
)

// apiError is Plaid's error body.
type apiError struct {
	ErrorType string `json:"error_type"`
	ErrorCode string `json:"error_code"`
}

// call POSTs body (plus credentials) to path and decodes the answer into out.
func (c *Client) call(ctx context.Context, path string, body map[string]any, out any) error {
	body["client_id"], body["secret"] = c.cfg.ClientID, c.cfg.Secret
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Plaid-Version", "2020-09-14")
	res, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("plaid %s: %w", path, err) // *url.Error quotes the URL only: no body, no secret
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		return fmt.Errorf("plaid %s: %w", path, err)
	}
	if res.StatusCode != http.StatusOK {
		var e apiError
		_ = json.Unmarshal(raw, &e)
		return mapError(res.StatusCode, e)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("plaid %s: decode: %w", path, err)
	}
	return nil
}

func mapError(status int, e apiError) error {
	switch {
	case e.ErrorCode == "ITEM_LOGIN_REQUIRED" || e.ErrorCode == "PENDING_EXPIRATION" || e.ErrorCode == "ACCESS_NOT_GRANTED":
		return connector.ErrLoginRequired
	case status == http.StatusTooManyRequests || e.ErrorType == "RATE_LIMIT_EXCEEDED":
		return connector.ErrRateLimited
	case e.ErrorCode == "TRANSACTIONS_SYNC_MUTATION_DURING_PAGINATION":
		return connector.ErrCursorReset
	case e.ErrorCode == "ITEM_NOT_FOUND" || e.ErrorCode == "INVALID_ACCESS_TOKEN":
		return connector.ErrItemGone
	case e.ErrorCode == "INVALID_PUBLIC_TOKEN":
		return connector.ErrBadPublicToken
	case e.ErrorCode == "ADDITIONAL_CONSENT_REQUIRED":
		return connector.ErrConsentRequired
	case e.ErrorCode == "PRODUCTS_NOT_SUPPORTED" || e.ErrorCode == "NO_INVESTMENT_ACCOUNTS" || e.ErrorCode == "NO_INVESTMENT_AUTH_ACCOUNTS":
		return connector.ErrProductsNotSupported
	case e.ErrorCode == "PRODUCT_NOT_READY":
		return connector.ErrNotReady
	case e.ErrorCode == "":
		return &connector.Error{Code: fmt.Sprintf("HTTP_%d", status)}
	}
	return &connector.Error{Code: e.ErrorCode}
}

// LinkToken implements connector.Connector (/link/token/create).
func (c *Client) LinkToken(ctx context.Context, userID, accessToken string, o connector.LinkOptions) (string, error) {
	l, err := c.createLink(ctx, userID, accessToken, o, nil)
	return l.Token, err
}

// HostedLink implements connector.Connector (/link/token/create with hosted_link). is_mobile_app is not set: it needs a
// redirect_uri that opens the app, so a domain declared in it, which a self-hosted server cannot give (ADR 0008).
func (c *Client) HostedLink(ctx context.Context, userID, accessToken string, o connector.LinkOptions) (connector.HostedLink, error) {
	return c.createLink(ctx, userID, accessToken, o, map[string]any{"completion_redirect_uri": o.ReturnTo})
}

// HostedResult implements connector.Connector (/link/token/get).
func (c *Client) HostedResult(ctx context.Context, token string) (connector.HostedResult, error) {
	var out struct {
		Sessions []struct {
			FinishedAt *string `json:"finished_at"`
			Results    *struct {
				Added []struct {
					PublicToken string `json:"public_token"`
				} `json:"item_add_results"`
			} `json:"results"`
		} `json:"link_sessions"`
	}
	if err := c.call(ctx, "/link/token/get", map[string]any{"link_token": token}, &out); err != nil {
		return connector.HostedResult{}, err
	}
	var res connector.HostedResult
	for _, s := range out.Sessions {
		res.Finished = res.Finished || s.FinishedAt != nil
		if s.Results == nil {
			continue
		}
		for _, a := range s.Results.Added {
			if a.PublicToken != "" {
				res.PublicTokens = append(res.PublicTokens, a.PublicToken)
			}
		}
	}
	return res, nil
}

func (c *Client) createLink(ctx context.Context, userID, accessToken string, o connector.LinkOptions, hosted map[string]any) (connector.HostedLink, error) {
	body := map[string]any{"client_name": "Budgestify", "language": c.cfg.Language,
		"country_codes": c.cfg.CountryCodes, "user": map[string]any{"client_user_id": userID}}
	if accessToken != "" {
		body["access_token"] = accessToken // update mode: no products
	} else {
		body["products"] = []string{"transactions"}
		body["transactions"] = map[string]any{"days_requested": 730}
	}
	if o.Investments {
		// consent only: not billed until /investments/holdings/get is called, and an institution without
		// investments data is not refused (also how an existing Item gains the consent, in update mode)
		body["additional_consented_products"] = []string{"investments"}
	}
	if hosted != nil {
		body["hosted_link"] = hosted
	}
	var out struct {
		LinkToken string `json:"link_token"`
		HostedURL string `json:"hosted_link_url"`
	}
	err := c.call(ctx, "/link/token/create", body, &out)
	if o.Investments {
		err = investmentsUnavailable(err)
	}
	if err == nil && hosted != nil && out.HostedURL == "" {
		err = &connector.Error{Code: "NO_HOSTED_LINK"}
	}
	return connector.HostedLink{Token: out.LinkToken, URL: out.HostedURL}, err
}

// investmentsUnavailable maps INVALID_PRODUCT to ErrInvestmentsUnavailable: only where Investments is what was
// asked for (the Holdings and Investments link-token paths), never for the other calls.
func investmentsUnavailable(err error) error {
	var ce *connector.Error
	if errors.As(err, &ce) && ce.Code == "INVALID_PRODUCT" {
		return connector.ErrInvestmentsUnavailable
	}
	return err
}

// Exchange implements connector.Connector (/item/public_token/exchange).
func (c *Client) Exchange(ctx context.Context, publicToken string) (connector.Item, error) {
	var out struct {
		AccessToken string `json:"access_token"`
		ItemID      string `json:"item_id"`
	}
	if err := c.call(ctx, "/item/public_token/exchange", map[string]any{"public_token": publicToken}, &out); err != nil {
		return connector.Item{}, err
	}
	if out.AccessToken == "" || out.ItemID == "" {
		return connector.Item{}, &connector.Error{Code: "EMPTY_EXCHANGE"}
	}
	return connector.Item{ID: out.ItemID, AccessToken: out.AccessToken}, nil
}

type account struct {
	AccountID string  `json:"account_id"`
	Name      string  `json:"name"`
	Official  *string `json:"official_name"`
	Mask      *string `json:"mask"`
	Type      string  `json:"type"`
	Subtype   *string `json:"subtype"`
	Balances  struct {
		// exact: decoded from the JSON number's text, never a float
		Current         *decimal.Decimal `json:"current"`
		Available       *decimal.Decimal `json:"available"`
		Limit           *decimal.Decimal `json:"limit"`
		ISOCurrencyCode *string          `json:"iso_currency_code"`
		LastUpdated     *string          `json:"last_updated_datetime"`
	} `json:"balances"`
}

// balanceOf converts Plaid's balances (ADR 0018). Plaid's current is what a deposit account holds but what a
// credit or loan account owes, so it is negated for those types: the ledger balance of a card is its debt below
// zero. Available and limit stay as Plaid gives them. Amounts go through money.FromDecimal: exact, no rounding
// beyond float noise; a balance with no ISO currency, no current figure or one the currency cannot hold is nil.
func balanceOf(a account) *connector.Balance {
	code := deref(a.Balances.ISOCurrencyCode)
	if a.Balances.Current == nil || code == "" {
		return nil
	}
	cur := *a.Balances.Current
	if a.Type == "credit" || a.Type == "loan" {
		cur = cur.Neg()
	}
	current, err := money.FromDecimal(cur, code)
	if err != nil {
		return nil
	}
	out := &connector.Balance{Current: current}
	opt := func(d *decimal.Decimal) *money.Amount {
		if d == nil {
			return nil
		}
		m, err := money.FromDecimal(*d, code)
		if err != nil {
			return nil
		}
		return &m
	}
	out.Available, out.Limit = opt(a.Balances.Available), opt(a.Balances.Limit)
	if t, err := time.Parse(time.RFC3339, deref(a.Balances.LastUpdated)); err == nil {
		out.AsOf = t.UTC()
	}
	return out
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// Accounts implements connector.Connector (/accounts/get).
func (c *Client) Accounts(ctx context.Context, accessToken string) (connector.Accounts, error) {
	var out struct {
		Accounts []account `json:"accounts"`
		Item     struct {
			InstitutionName *string `json:"institution_name"`
			InstitutionID   *string `json:"institution_id"`
		} `json:"item"`
	}
	if err := c.call(ctx, "/accounts/get", map[string]any{"access_token": accessToken}, &out); err != nil {
		return connector.Accounts{}, err
	}
	res := connector.Accounts{InstitutionName: deref(out.Item.InstitutionName)}
	if res.InstitutionName == "" {
		res.InstitutionName = deref(out.Item.InstitutionID)
	}
	for _, a := range out.Accounts {
		res.List = append(res.List, connector.Account{ID: a.AccountID, Name: a.Name, Mask: deref(a.Mask),
			Type: a.Type, Subtype: deref(a.Subtype), Currency: deref(a.Balances.ISOCurrencyCode), Balance: balanceOf(a)})
	}
	return res, nil
}

type transaction struct {
	TransactionID    string          `json:"transaction_id"`
	AccountID        string          `json:"account_id"`
	Amount           decimal.Decimal `json:"amount"` // exact: decoded from the JSON number's text, never a float
	ISOCurrency      *string         `json:"iso_currency_code"`
	Date             string          `json:"date"`
	Name             string          `json:"name"`
	MerchantName     *string         `json:"merchant_name"`
	MerchantEntityID *string         `json:"merchant_entity_id"`
	OriginalDesc     *string         `json:"original_description"`
	Pending          bool            `json:"pending"`
	PFC              *struct {
		Primary    string `json:"primary"`
		Detailed   string `json:"detailed"`
		Confidence string `json:"confidence_level"`
		Version    string `json:"version"`
	} `json:"personal_finance_category"`
}

// Sync implements connector.Connector (/transactions/sync, 500 per page). Plaid's positive amount (money out)
// becomes a negative ledger amount. A transaction with no ISO currency (crypto, unofficial codes) or an amount
// its currency cannot hold is passed on as Unsupported, so it is counted as skipped.
func (c *Client) Sync(ctx context.Context, accessToken, cursor string, _ []string) (connector.SyncPage, error) {
	// personal_finance_category comes back by default (include_personal_finance_category is deprecated)
	body := map[string]any{"access_token": accessToken, "count": 500,
		"options": map[string]any{"include_original_description": true}}
	if cursor != "" {
		body["cursor"] = cursor
	}
	var out struct {
		Added    []transaction `json:"added"`
		Modified []transaction `json:"modified"`
		Removed  []struct {
			TransactionID string `json:"transaction_id"`
		} `json:"removed"`
		NextCursor string `json:"next_cursor"`
		HasMore    bool   `json:"has_more"`
		// NOT_READY | INITIAL_UPDATE_COMPLETE | HISTORICAL_UPDATE_COMPLETE
		UpdateStatus string `json:"transactions_update_status"`
	}
	if err := c.call(ctx, "/transactions/sync", body, &out); err != nil {
		return connector.SyncPage{}, err
	}
	p := connector.SyncPage{Added: convert(out.Added), Modified: convert(out.Modified), NextCursor: out.NextCursor,
		HasMore: out.HasMore, HistoryComplete: out.UpdateStatus == "HISTORICAL_UPDATE_COMPLETE"}
	for _, r := range out.Removed {
		p.Removed = append(p.Removed, r.TransactionID)
	}
	return p, nil
}

func convert(in []transaction) []connector.Transaction {
	var out []connector.Transaction
	for _, t := range in {
		desc := t.Name
		if desc == "" {
			desc = deref(t.MerchantName)
		}
		tx := connector.Transaction{ID: t.TransactionID, AccountID: t.AccountID, Date: t.Date, Description: desc,
			Pending: t.Pending, MerchantName: deref(t.MerchantName), MerchantEntityID: deref(t.MerchantEntityID),
			OriginalDescription: deref(t.OriginalDesc)}
		if t.PFC != nil {
			tx.CategoryPrimary, tx.CategoryDetailed, tx.CategoryConfidence = t.PFC.Primary, t.PFC.Detailed, t.PFC.Confidence
			tx.CategoryVersion = t.PFC.Version
		}
		code := deref(t.ISOCurrency)
		amt, err := money.FromDecimal(t.Amount.Neg(), code)
		switch {
		case code == "" || errors.Is(err, money.ErrUnknownCurrency):
			tx.Unsupported = connector.SkipNoCurrency
		case err != nil:
			tx.Unsupported = connector.SkipInexact
		default:
			tx.Amount = amt
		}
		out = append(out, tx)
	}
	return out
}

// Remove implements connector.Connector (/item/remove).
func (c *Client) Remove(ctx context.Context, accessToken string) error {
	var out struct{}
	return c.call(ctx, "/item/remove", map[string]any{"access_token": accessToken}, &out)
}

type holdingsAccount struct {
	AccountID string  `json:"account_id"`
	Type      string  `json:"type"`
	Subtype   *string `json:"subtype"`
}

type holdingRow struct {
	AccountID      string           `json:"account_id"`
	SecurityID     string           `json:"security_id"`
	Price          *decimal.Decimal `json:"institution_price"`
	PriceAsOf      *string          `json:"institution_price_as_of"`
	CostBasis      *decimal.Decimal `json:"cost_basis"`
	Quantity       *decimal.Decimal `json:"quantity"`
	ISOCurrency    *string          `json:"iso_currency_code"`
	UnofficialCode *string          `json:"unofficial_currency_code"`
}

type securityRow struct {
	SecurityID      string           `json:"security_id"`
	ISIN            *string          `json:"isin"`
	CUSIP           *string          `json:"cusip"`
	Name            *string          `json:"name"`
	Ticker          *string          `json:"ticker_symbol"`
	IsCash          *bool            `json:"is_cash_equivalent"`
	Type            *string          `json:"type"`
	ClosePrice      *decimal.Decimal `json:"close_price"`
	ClosePriceAsOf  *string          `json:"close_price_as_of"`
	ISOCurrencyCode *string          `json:"iso_currency_code"`
	Proxy           *string          `json:"proxy_security_id"`
}

// Holdings implements connector.Connector (/investments/holdings/get). Quantities, prices and costs are decoded
// from the JSON numbers' text (exact). The price is the holding's institution price, else the security's close
// price; the currency is the holding's ISO code, else the security's. A holding with no ISO currency or a
// quantity its decimals cannot express is passed on as Unsupported.
func (c *Client) Holdings(ctx context.Context, accessToken string, accountIDs []string) (connector.HoldingsSnapshot, error) {
	body := map[string]any{"access_token": accessToken}
	if len(accountIDs) > 0 {
		body["options"] = map[string]any{"account_ids": accountIDs}
	}
	var out struct {
		Accounts   []holdingsAccount `json:"accounts"`
		Holdings   []holdingRow      `json:"holdings"`
		Securities []securityRow     `json:"securities"`
	}
	err := c.call(ctx, "/investments/holdings/get", body, &out)
	var ce *connector.Error
	if errors.As(err, &ce) && ce.Code == "INVALID_ACCOUNT_ID" && len(accountIDs) > 0 {
		// a requested id no longer exists at the bank: ask for every account and keep the ones wanted
		delete(body, "options")
		out.Accounts, out.Holdings, out.Securities = nil, nil, nil
		if err = c.call(ctx, "/investments/holdings/get", body, &out); err == nil {
			want := map[string]bool{}
			for _, id := range accountIDs {
				want[id] = true
			}
			accs, hs := out.Accounts[:0], out.Holdings[:0]
			for _, a := range out.Accounts {
				if want[a.AccountID] {
					accs = append(accs, a)
				}
			}
			for _, h := range out.Holdings {
				if want[h.AccountID] {
					hs = append(hs, h)
				}
			}
			out.Accounts, out.Holdings = accs, hs
		}
	}
	if err != nil {
		return connector.HoldingsSnapshot{}, investmentsUnavailable(err)
	}
	secs := map[string]securityRow{}
	for _, s := range out.Securities {
		secs[s.SecurityID] = s
	}
	var snap connector.HoldingsSnapshot
	for _, a := range out.Accounts {
		snap.AccountIDs = append(snap.AccountIDs, a.AccountID)
	}
	for _, h := range out.Holdings {
		sec := secs[h.SecurityID]
		hd := connector.Holding{AccountID: h.AccountID, Ticker: deref(sec.Ticker), Name: deref(sec.Name), ISIN: deref(sec.ISIN),
			CUSIP: deref(sec.CUSIP), Type: deref(sec.Type), Cash: deref(sec.Type) == "cash" || strings.HasPrefix(strings.ToUpper(deref(sec.Ticker)), "CUR:")}
		// is_cash_equivalent alone (a money market fund, say) stays an ordinary security with its own price
		hd.Currency = deref(h.ISOCurrency)
		if hd.Currency == "" {
			hd.Currency = deref(sec.ISOCurrencyCode)
		}
		if h.Quantity == nil || hd.Currency == "" || h.UnofficialCode != nil && *h.UnofficialCode != "" && h.ISOCurrency == nil {
			hd.Unsupported = connector.SkipNoCurrency
			snap.Holdings = append(snap.Holdings, hd)
			continue
		}
		hd.Quantity = h.Quantity.String()
		switch {
		case h.Price != nil:
			hd.Price, hd.PriceAsOf = h.Price.String(), deref(h.PriceAsOf)
		case sec.ClosePrice != nil:
			hd.Price, hd.PriceAsOf = sec.ClosePrice.String(), deref(sec.ClosePriceAsOf)
		}
		if h.CostBasis != nil {
			// the cost is a total: rounded half to even to the currency's minor unit (a price has more decimals)
			if cur, err := money.ParseCurrency(hd.Currency); err != nil {
				hd.Unsupported = connector.SkipNoCurrency
			} else if b := h.CostBasis.Shift(int32(cur.Digits())).RoundBank(0).BigInt(); b.IsInt64() {
				if amt, err := money.New(b.Int64(), hd.Currency); err == nil {
					hd.CostBasis = &amt
				}
			}
		}
		snap.Holdings = append(snap.Holdings, hd)
	}
	return snap, nil
}

type movementRow struct {
	ID          string           `json:"investment_transaction_id"`
	AccountID   string           `json:"account_id"`
	SecurityID  *string          `json:"security_id"`
	Date        string           `json:"date"`
	Type        string           `json:"type"`
	Subtype     *string          `json:"subtype"`
	Quantity    *decimal.Decimal `json:"quantity"`
	Price       *decimal.Decimal `json:"price"`
	Amount      *decimal.Decimal `json:"amount"`
	Fees        *decimal.Decimal `json:"fees"`
	ISOCurrency *string          `json:"iso_currency_code"`
}

// movementPage is what Plaid returns at most in one answer; maxMovements bounds what is read of one Item.
const (
	movementPage = 500
	maxMovements = 10000
)

// Movements implements connector.Connector (/investments/transactions/get). The first call on an Item adds Plaid's Investments
// Transactions subscription to it (ADR 0027). The history is prepared in the background: ErrNotReady until it is there.
func (c *Client) Movements(ctx context.Context, accessToken string, accountIDs []string, from, to string) ([]connector.Movement, error) {
	var out []connector.Movement
	for offset := 0; offset < maxMovements; {
		var page struct {
			Total      int           `json:"total_investment_transactions"`
			Rows       []movementRow `json:"investment_transactions"`
			Securities []securityRow `json:"securities"`
		}
		if err := c.call(ctx, "/investments/transactions/get", map[string]any{"access_token": accessToken, "start_date": from, "end_date": to,
			"options": map[string]any{"account_ids": accountIDs, "count": movementPage, "offset": offset, "async_update": true}}, &page); err != nil {
			return nil, investmentsUnavailable(err)
		}
		secs := map[string]securityRow{}
		for _, s := range page.Securities {
			secs[s.SecurityID] = s
		}
		for _, r := range page.Rows {
			sec := secs[deref(r.SecurityID)]
			m := connector.Movement{ID: r.ID, Date: r.Date, Currency: deref(r.ISOCurrency), Security: connector.Holding{AccountID: r.AccountID,
				Ticker: deref(sec.Ticker), Name: deref(sec.Name), ISIN: deref(sec.ISIN), CUSIP: deref(sec.CUSIP), Type: deref(sec.Type),
				Cash: deref(sec.Type) == "cash" || strings.HasPrefix(strings.ToUpper(deref(sec.Ticker)), "CUR:")}}
			if m.Kind = movementKind(r, m.Security.Cash); m.Kind == "" {
				continue
			}
			m.Amount, m.Fees = unsigned(r.Amount), unsigned(r.Fees)
			if m.Kind == connector.MovementBuy || m.Kind == connector.MovementSell {
				m.Quantity, m.Price = unsigned(r.Quantity), unsigned(r.Price)
			}
			out = append(out, m)
		}
		offset += len(page.Rows)
		if len(page.Rows) == 0 || offset >= page.Total {
			return out, nil
		}
	}
	return nil, &connector.Error{Code: "TOO_MANY_MOVEMENTS"}
}

// movementKind reads Plaid's type and subtype; "" for what neither moves a Security nor says something of one (a deposit).
func movementKind(r movementRow, cash bool) string {
	switch r.Type {
	case "buy", "sell":
		if cash {
			return ""
		}
		return r.Type
	case "cancel":
		return ""
	case "fee":
		return connector.MovementFee
	case "cash":
		switch sub := deref(r.Subtype); {
		case strings.Contains(sub, "dividend"):
			return connector.MovementDividend
		case strings.Contains(sub, "interest"):
			return connector.MovementInterest
		case strings.Contains(sub, "fee"):
			return connector.MovementFee
		}
		return ""
	}
	if cash || r.SecurityID == nil || r.Quantity == nil || r.Quantity.IsZero() {
		return ""
	}
	return connector.MovementOther
}

func unsigned(d *decimal.Decimal) string {
	if d == nil {
		return ""
	}
	return d.Abs().String()
}
