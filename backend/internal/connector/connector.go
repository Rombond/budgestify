// Package connector is the seam between Budgestify and the aggregator Connectors (ADR 0008, 0029; CLAUDE.md here tells how
// to add one): link a bank, list its accounts, pull transaction changes with a cursor, unlink it. Adapters translate the provider's
// conventions (Plaid: a positive amount is an outflow) into the ledger's: Transaction.Amount is negative for an
// outflow. Access tokens are opaque secrets: adapters never log them.
package connector

import (
	"context"
	"errors"
	"net/url"
	"time"

	"github.com/Rombond/budgestify/backend/internal/money"
)

// Errors adapters return for conditions callers act on. Others are *Error or transport errors.
var (
	// ErrLoginRequired: the User must log in to their bank again (update-mode link).
	ErrLoginRequired = errors.New("bank login required")
	// ErrRateLimited: the provider refuses for now; retry later.
	ErrRateLimited = errors.New("provider rate limit")
	// ErrCursorReset: the data changed during a paginated sync; restart from the cursor the sync began with.
	ErrCursorReset = errors.New("sync must restart from its first cursor")
	// ErrItemGone: the provider no longer knows this connection (already removed, token revoked).
	ErrItemGone = errors.New("connection no longer exists at the provider")
	// ErrBadPublicToken: the public token from the link flow is invalid or expired.
	ErrBadPublicToken = errors.New("invalid public token")
	// ErrLoginCancelled: the User gave up, or refused, on the bank's page.
	ErrLoginCancelled = errors.New("bank login cancelled")
	// ErrConsentRequired: the Item has no consent for Investments (ADDITIONAL_CONSENT_REQUIRED): an update-mode
	// link that adds it is needed.
	ErrConsentRequired = errors.New("investments consent required")
	// ErrProductsNotSupported: the institution offers no investments data (PRODUCTS_NOT_SUPPORTED).
	ErrProductsNotSupported = errors.New("investments not supported by the institution")
	// ErrInvestmentsUnavailable: the Plaid client is not enabled for Investments (INVALID_PRODUCT): no link can
	// ask for it.
	ErrInvestmentsUnavailable = errors.New("investments not enabled for this provider client")
	// ErrNotReady: the provider is still preparing the data (PRODUCT_NOT_READY); try again later.
	ErrNotReady = errors.New("provider data not ready")
)

// Error is any other provider error, by its stable code (never its message, which may echo request data).
type Error struct{ Code string }

func (e *Error) Error() string { return "connector error " + e.Code }

// Item is a newly linked bank login. AccessToken is a secret.
type Item struct {
	ID, AccessToken string
}

// Account is one account of a linked bank login. Currency is "" when the provider gives none (crypto, points).
type Account struct {
	ID, Name, Mask string
	// Type and Subtype are in Plaid's vocabulary, which adapters translate to: depository (checking, savings), credit
	// (credit card), loan (line of credit, mortgage…), investment (tfsa, rrsp, fhsa, crypto exchange…), other.
	Type, Subtype string
	Currency      string
	// Balance is what the bank reports the account holds; nil when it gave none (or none the ledger can hold).
	Balance *Balance
}

// Balance is a bank account's balance as the provider reports it (ADR 0018). Current is already in the ledger's
// sign: what the account holds for a deposit account, minus what is owed for a credit or loan account. Available
// and Limit are the provider's own figures (a card's available credit, its limit), nil when absent. AsOf is when
// the provider says the figure is from, the zero time when it does not say.
type Balance struct {
	Current          money.Amount
	Available, Limit *money.Amount
	AsOf             time.Time
	// ClosedOn is set (YYYY-MM-DD) for the balance at the close of that day: the lines dated later are not in it.
	ClosedOn string
}

// Accounts is a bank login's institution and accounts.
type Accounts struct {
	InstitutionName string
	List            []Account
}

// Transaction is one transaction as the ledger sees it: Amount negative for an outflow, Date "YYYY-MM-DD".
type Transaction struct {
	ID, AccountID string
	Amount        money.Amount
	Date          string
	Description   string
	Pending       bool
	// Provider's enrichment, "" when it gave none (ADR 0016): the merchant it recognised and its category guess.
	// Plaid: merchant_name, merchant_entity_id, personal_finance_category primary / detailed / confidence_level
	// (VERY_HIGH, HIGH, MEDIUM, LOW). Another adapter translates its categories to Plaid's, or leaves them "".
	MerchantName, MerchantEntityID                        string
	CategoryPrimary, CategoryDetailed, CategoryConfidence string
	CategoryVersion                                       string // taxonomy version of the category, when reported
	// OriginalDescription is the bank's own wording (Plaid original_description, asked for with
	// include_original_description), where the bank's note often survives; "" when not given.
	OriginalDescription string
	// Unsupported is why the adapter cannot give this line a ledger amount (SkipNoCurrency, SkipInexact): such a
	// line is only counted as skipped. Amount is then the zero value.
	Unsupported string
}

// Reasons a line is Unsupported.
const (
	SkipNoCurrency = "no_currency"
	SkipInexact    = "inexact_amount"
)

// SyncPage is one page of changes since a cursor. Removed lists transaction ids.
type SyncPage struct {
	Added, Modified []Transaction
	// Listed are transactions of a period read again at every sync, from a provider that tells no changes (see Window): the
	// ones never seen are imported, those already imported are left as they are, whatever a User made of them.
	Listed     []Transaction
	Removed    []string
	NextCursor string
	HasMore    bool
	// HistoryComplete: the provider has finished loading the account's whole history (Plaid:
	// transactions_update_status HISTORICAL_UPDATE_COMPLETE). Until then older lines may still arrive, so a balance
	// cannot be reconciled against the lines yet (ADR 0018).
	HistoryComplete bool
}

// LinkOptions tune a link flow. Investments asks for the Investments product as an additional consented
// product: not billed until used, and an institution without it is not refused (ADR 0017).
type LinkOptions struct {
	Investments bool
	// ReturnTo is where a hosted flow sends the browser once it ends.
	ReturnTo string
}

// HostedLink is a link flow on the provider's own page: Token names it for HostedResult, URL is what to open.
type HostedLink struct {
	Token, URL string
}

// HostedResult is where a HostedLink stands. Finished: its page was closed or completed; PublicTokens are the logins it
// made (none when the User gave up, nor in update mode).
type HostedResult struct {
	Finished     bool
	PublicTokens []string
}

// Holding is one Security held in an investment account, as of a Holdings snapshot. Quantity, Price and the
// cost are exact decimal text in Currency (the holding's ISO code). Cash is true for cash and cash equivalents.
type Holding struct {
	AccountID string
	// Security as the provider describes it.
	Ticker, Name, ISIN, CUSIP string
	Type                      string // provider's type: equity, etf, mutual fund, cryptocurrency, cash, fixed income, derivative, other
	Cash                      bool
	Currency                  string
	Quantity                  string
	// Price is the provider's price per unit (institution price, else the security's close price) on PriceAsOf
	// (YYYY-MM-DD); "" when it gave none.
	Price, PriceAsOf string
	// CostBasis is the total cost of the holding; nil when the provider does not know it.
	CostBasis *money.Amount
	// Unsupported is why the adapter cannot use this holding (SkipNoCurrency, SkipInexact): it is only counted.
	Unsupported string
}

// HoldingsSnapshot is the provider's Holdings snapshot: AccountIDs are the investment accounts it answered for
// (an account with no holding is sold out), Holdings what they hold.
type HoldingsSnapshot struct {
	AccountIDs []string
	Holdings   []Holding
}

// Movement kinds. MovementOther is one that moves Securities in a way the adapter cannot tell (a transfer, a merger).
const (
	MovementBuy      = "buy"
	MovementSell     = "sell"
	MovementDividend = "dividend"
	MovementInterest = "interest"
	MovementFee      = "fee"
	MovementOther    = "other"
)

// Movement is something that happened in an investment account. Its figures are exact decimal text without a sign, in
// Currency; Amount is the whole of it, Fees included for a buy and taken off for a sale. Quantity and Price are only for
// a buy or a sale.
type Movement struct {
	ID, Kind, Date                string
	Security                      Holding // what identifies the Security, and the account; empty Ticker, ISIN and CUSIP: none
	Currency                      string
	Quantity, Price, Amount, Fees string
}

// Connector is an aggregator: what every adapter does. How a bank is linked, and investments, are capabilities an
// adapter adds: exactly one of TokenLinker and RedirectLinker, and Investments if the provider has them (ADR 0029).
type Connector interface {
	// Accounts lists the Item's institution and accounts. An account keeps its ID for as long as it is linked, a new
	// login to the same bank included.
	Accounts(ctx context.Context, accessToken string) (Accounts, error)
	// Sync returns the changes after cursor ("" = from the beginning), one page at a time. The cursor is the adapter's own.
	// skip are the ids of the accounts whose lines are not wanted: an adapter that asks account by account leaves them
	// out, so that one that fails does not stop the others; any other may ignore it.
	Sync(ctx context.Context, accessToken, cursor string, skip []string) (SyncPage, error)
	// Remove revokes the Item at the provider.
	Remove(ctx context.Context, accessToken string) error
}

// TokenLinker links a bank in the provider's own window, which picks the bank and gives a public token (Plaid Link).
type TokenLinker interface {
	// LinkToken starts a link flow for userID; with accessToken it is update mode (log in again, same login, or
	// with o.Investments add the Investments consent to that login).
	LinkToken(ctx context.Context, userID, accessToken string, o LinkOptions) (string, error)
	// HostedLink is LinkToken for a flow on the provider's own page, for an app that cannot run the provider's script.
	HostedLink(ctx context.Context, userID, accessToken string, o LinkOptions) (HostedLink, error)
	// HostedResult tells where the flow of a HostedLink stands.
	HostedResult(ctx context.Context, token string) (HostedResult, error)
	// Exchange turns the link flow's public token into an Item.
	Exchange(ctx context.Context, publicToken string) (Item, error)
}

// RedirectLinker links a bank the User picks here first, on a page that sends the browser back (European open banking).
type RedirectLinker interface {
	// Banks lists the banks of a country (ISO 3166-1 alpha-2, one of Info.Countries).
	Banks(ctx context.Context, country string) ([]Bank, error)
	// StartLogin opens a login to a bank. It serves a new login to a linked bank too: the provider then gives a new Item.
	StartLogin(ctx context.Context, r LoginRequest) (Login, error)
	// FinishLogin turns what came back in the return URL's query into an Item. ErrLoginCancelled: the User gave up.
	FinishLogin(ctx context.Context, token string, query url.Values) (Item, error)
}

// Investments reads the investment accounts.
type Investments interface {
	// Holdings returns the Holdings snapshot of the given investment accounts of the Item (none: all of them).
	// ErrConsentRequired, ErrProductsNotSupported and ErrNotReady are the errors callers act on.
	Holdings(ctx context.Context, accessToken string, accountIDs []string) (HoldingsSnapshot, error)
	// Movements returns what happened in the given investment accounts of the Item from..to (YYYY-MM-DD, inclusive), as far
	// back as the institution tells. Its errors are those of Holdings.
	Movements(ctx context.Context, accessToken string, accountIDs []string, from, to string) ([]Movement, error)
}
