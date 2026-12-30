# Connectors: how to add a bank aggregator

One package per provider (`plaid/` is the model), behind the interfaces of `connector.go`. Design and reasons: `docs/adr/0029-several-connectors.md`. Nothing outside the steps below should need a change: no route, no screen, no migration, no `if provider == ...` anywhere. If something seems to, say so before doing it.

## Before writing
Read the provider's current API reference; never write an endpoint, a field or a limit from memory. Find out: how a login starts and ends, how long a consent lasts, whether account and transaction ids survive a new login, how far back the history goes, how many reads a day are allowed without the User, and whether a self-hoster can get keys for their own accounts.

## Steps
1. `<provider>/<provider>.go`: a `Config`, `New(Config) (*Client, error)`, and `var _ connector.X = (*Client)(nil)` for each interface:
   - `Connector` always: `Accounts`, `Sync`, `Remove`.
   - Exactly one of `RedirectLinker` (the User picks the bank in Budgestify, logs in on its page, comes back with a query: European open banking) and `TokenLinker` (the provider's own window and a public token). A second `TokenLinker` also needs its script in the web app, its CSP hosts in `cmd/budgestify/main.go` and the `connector` enums of the API: prefer the provider's redirect flow.
   - `Investments` only if the provider has them. Without it, investments are simply not offered.
2. `internal/config/config.go`: a struct with `Enabled()`, read in `Load` from `<PROVIDER>_*` variables, checked there. Refuse it together with `BUDGESTIFY_CONNECTOR=fake`, as for Plaid. Never log a value.
3. `cmd/budgestify/connectors.go`: append an `Entry` to the set. Its `Info.ID` is stored with every connection and in every line's id: it never changes. `StateParam` if the provider does not bring the state back as `state`. `SyncInterval` if it limits the reads made without the User.
4. `docs/configuration.md` (a test checks every variable is there) and a section in `docs/self-hosting.md`: how to get keys, and the return URL to declare, `https://<host>/settings/connections/return`.
5. `<provider>/<provider>_test.go` against an `httptest` server with invented answers, as `plaid/plaid_test.go`. **Never the real API in a test**, never a real person's data in a fixture.
6. `cd backend && go test ./... && go vet ./...`, then `make lint`.

## What an adapter owes the rest
- **Amounts**: negative is money out. Parse the text of the number (`decimal`, then `money.FromDecimal`), never a float. Many European APIs give an unsigned amount and a debit/credit mark. A line that cannot be converted keeps `Unsupported` set, it is not dropped in silence.
- **Balances**: what the account holds, minus what is owed for a credit or loan. Prefer the booked balance to the available one. Give `ClosedOn` for the balance of a closed day: later lines are not in it. Give none that counts purchases that will come as lines later (a deferred debit card): the opening balance is made of it.
- **Account ids** must survive a new login: if the provider gives new ones with each consent, use its stable hash or the IBAN hashed, never the session's id. Otherwise every renewal leaves a connection without its accounts (it is refused with 409).
- **Account types**: Plaid's words (see `Account`), which the rest reads. `investment` only with `Investments`.
- **Transactions**: a provider that tells changes since a cursor fills `Added`, `Modified`, `Removed`. One that lists a period uses `Window`, puts the lines in `Listed` (a known line is then never touched again, so what a User changed stays) and calls `FillIDs` once on the whole period when some lines have no id. Read every page of the period in one `Sync`: `Window`'s cursor is only good once it was read whole. If the lines are asked account by account, leave out those of `skip`.
- **Pending lines**: `Pending: true`; they are shown apart and imported once posted.
- `HistoryComplete` true once the oldest lines are in: it lets the opening balance be computed.
- **Categories**: translate to Plaid's `personal_finance_category` with a confidence, or leave empty: rules, history and the local model do the rest. A wrong guess is worse than none.
- **Errors**: `ErrLoginRequired` when a consent expired or was revoked, `ErrRateLimited` for a 429, `ErrItemGone` when the login no longer exists (a `RedirectLinker`'s User is then asked to log in again), `ErrLoginCancelled` when the User gave up on the bank's page, `ErrBadPublicToken` for a code refused or used; else `*Error{Code}` with the provider's code. Never its message, never a token, an IBAN or a body in an error or a log.
- **HTTP**: `net/http` with a timeout, a cap on what is read, no redirect followed when the request carries credentials. A new dependency needs a reason.

## Trying it
`BUDGESTIFY_CONNECTOR=fake make dev` offers both flows with invented banks (`fake`, `fake-redirect`); `fake_redirect.go` is the smallest `RedirectLinker`. Then the provider's sandbox with your own keys in `.env`. The native apps need nothing: they open the web page for a `RedirectLinker`.
