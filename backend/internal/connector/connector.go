// Package connector is the seam between Budgestify and an aggregator Connector (Plaid, ADR 0008): link a bank,
// list its accounts, pull transaction changes with a cursor, unlink it. Adapters translate the provider's
// conventions (Plaid: a positive amount is an outflow) into the ledger's: Transaction.Amount is negative for an
// outflow. Access tokens are opaque secrets: adapters never log them.
package connector

import (
	"context"
	"errors"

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
	Type, Subtype  string // provider's (Plaid: depository/checking, credit/credit card, investment/tfsa…)
	Currency       string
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
	// (VERY_HIGH, HIGH, MEDIUM, LOW).
	MerchantName, MerchantEntityID                        string
	CategoryPrimary, CategoryDetailed, CategoryConfidence string
	CategoryVersion                                       string // taxonomy version of the category, when reported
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
	Removed         []string
	NextCursor      string
	HasMore         bool
}

// LinkOptions tune a link flow. Investments asks for the Investments product as an additional consented
// product: not billed until used, and an institution without it is not refused (ADR 0017).
type LinkOptions struct {
	Investments bool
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

// Connector is an aggregator.
type Connector interface {
	// LinkToken starts a link flow for userID; with accessToken it is update mode (log in again, same login, or
	// with o.Investments add the Investments consent to that login).
	LinkToken(ctx context.Context, userID, accessToken string, o LinkOptions) (string, error)
	// Exchange turns the link flow's public token into an Item.
	Exchange(ctx context.Context, publicToken string) (Item, error)
	// Accounts lists the Item's institution and accounts.
	Accounts(ctx context.Context, accessToken string) (Accounts, error)
	// Sync returns the changes after cursor ("" = from the beginning), one page at a time.
	Sync(ctx context.Context, accessToken, cursor string) (SyncPage, error)
	// Holdings returns the Holdings snapshot of the given investment accounts of the Item (none: all of them).
	// ErrConsentRequired, ErrProductsNotSupported and ErrNotReady are the errors callers act on.
	Holdings(ctx context.Context, accessToken string, accountIDs []string) (HoldingsSnapshot, error)
	// Remove revokes the Item at the provider.
	Remove(ctx context.Context, accessToken string) error
}
