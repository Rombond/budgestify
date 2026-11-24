package store

import "context"

// LearnedRow counts the lines of one category set (HouseholdID "" = the personal set) with one key (a Merchant
// key, or a Connector's detailed category) in one category.
type LearnedRow struct {
	HouseholdID, Key, CategoryID, Sign string // Sign: in | out
	N                                  int
}

// learnedSources are the Category sources worth learning from: a User's own choice, or a rule a User wrote.
const learnedSources = `category_source IN ('user', 'rule')`

// LearnedMerchants counts, per category set and Merchant key, the categorised lines matching f's visibility
// (never Transfer legs), only those a User or a rule categorised. A Household's set learns from its Shared lines
// only: a Member's own line recorded in the Household is theirs alone (ADR 0004), not evidence for the others.
func (l Ledger) LearnedMerchants(ctx context.Context, f TransactionFilter) ([]LearnedRow, error) {
	where, args := f.where()
	return l.learned(ctx, `SELECT COALESCE(household_id, ''), merchant_key, category_id, CASE WHEN amount_minor > 0 THEN 'in' ELSE 'out' END,
		count(*) FROM transactions
		WHERE `+where+` AND `+learnedSources+` AND category_id IS NOT NULL AND transfer_id IS NULL AND merchant_key <> ''
		AND (household_id IS NULL OR owner_user_id IS NULL)
		GROUP BY household_id, merchant_key, category_id, CASE WHEN amount_minor > 0 THEN 'in' ELSE 'out' END`, args)
}

// LearnedConnector is LearnedMerchants keyed by the Connector's detailed category.
func (l Ledger) LearnedConnector(ctx context.Context, f TransactionFilter) ([]LearnedRow, error) {
	where, args := f.whereAs("t.")
	return l.learned(ctx, `SELECT COALESCE(t.household_id, ''), d.category_detailed, t.category_id,
		CASE WHEN t.amount_minor > 0 THEN 'in' ELSE 'out' END, count(*)
		FROM transactions t JOIN transaction_details d ON d.transaction_id = t.id
		WHERE `+where+` AND t.`+learnedSources+` AND t.category_id IS NOT NULL AND t.transfer_id IS NULL
		AND (t.household_id IS NULL OR t.owner_user_id IS NULL) AND d.category_detailed <> '' GROUP BY t.household_id, d.category_detailed, t.category_id,
		CASE WHEN t.amount_minor > 0 THEN 'in' ELSE 'out' END`, args)
}

func (l Ledger) learned(ctx context.Context, q string, args []any) ([]LearnedRow, error) {
	rows, err := l.q.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []LearnedRow
	for rows.Next() {
		var r LearnedRow
		if err := rows.Scan(&r.HouseholdID, &r.Key, &r.CategoryID, &r.Sign, &r.N); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// TransferHintSQL is the SQL condition "the Connector tags the line (alias prefix p, "" or "t.") as a move between
// the User's own Accounts": any Plaid TRANSFER_* primary category, a TRANSFER_IN_ / TRANSFER_OUT_ detailed one or a
// credit card payment, whatever the confidence. Mirrors categorise.isTransfer (a test holds both to the same lines).
func TransferHintSQL(p string) string {
	// substr and = rather than LIKE: LIKE ignores case in SQLite, not in PostgreSQL nor in strings.HasPrefix
	return `EXISTS (SELECT 1 FROM transaction_details x WHERE x.transaction_id = ` + p + `id AND (
		substr(x.category_primary, 1, 9) = 'TRANSFER_' OR substr(x.category_detailed, 1, 12) = 'TRANSFER_IN_'
		OR substr(x.category_detailed, 1, 13) = 'TRANSFER_OUT_' OR x.category_detailed = 'LOAN_PAYMENTS_CREDIT_CARD_PAYMENT'))`
}

// GroupRow is the uncategorised lines of one category set with one Merchant key, sign and currency.
type GroupRow struct {
	HouseholdID, MerchantKey, Sign, Currency string
	Transfer                                 bool // the Connector tags these lines as a move between Accounts
	N                                        int
	SumMinor                                 int64
	From, To                                 string
}

// UncategorisedGroups groups the uncategorised lines matching f (Uncategorised is implied) that have a Merchant
// key, by category set, key, sign and currency.
func (l Ledger) UncategorisedGroups(ctx context.Context, f TransactionFilter) ([]GroupRow, error) {
	f.Uncategorised = true
	where, args := f.where()
	tr := `CASE WHEN ` + TransferHintSQL("") + ` THEN 1 ELSE 0 END`
	rows, err := l.q.QueryContext(ctx, `SELECT COALESCE(household_id, ''), merchant_key,
		CASE WHEN amount_minor > 0 THEN 'in' ELSE 'out' END, currency, `+tr+`, count(*), sum(amount_minor), min(date), max(date)
		FROM transactions WHERE `+where+` AND merchant_key <> ''
		GROUP BY household_id, merchant_key, CASE WHEN amount_minor > 0 THEN 'in' ELSE 'out' END, currency, `+tr, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []GroupRow
	for rows.Next() {
		var r GroupRow
		if err := rows.Scan(&r.HouseholdID, &r.MerchantKey, &r.Sign, &r.Currency, &r.Transfer, &r.N, &r.SumMinor, &r.From, &r.To); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// CountUncategorised is how many lines match f with no category and no Transfer link.
func (l Ledger) CountUncategorised(ctx context.Context, f TransactionFilter) (int, error) {
	f.Uncategorised = true
	where, args := f.where()
	var n int
	err := l.q.QueryRowContext(ctx, `SELECT count(*) FROM transactions WHERE `+where, args...).Scan(&n)
	return n, err
}

// ConnectorGroupRow counts uncategorised lines of a group by the Connector's category of each.
type ConnectorGroupRow struct {
	HouseholdID, MerchantKey, Sign string
	Primary, Detailed, Confidence  string
	Transfer                       bool
	N                              int
}

// UncategorisedConnector groups the uncategorised lines matching f that have Connector details, by category set,
// Merchant key, sign and Connector category.
func (l Ledger) UncategorisedConnector(ctx context.Context, f TransactionFilter) ([]ConnectorGroupRow, error) {
	f.Uncategorised = true
	where, args := f.whereAs("t.")
	tr := `CASE WHEN ` + TransferHintSQL("t.") + ` THEN 1 ELSE 0 END`
	rows, err := l.q.QueryContext(ctx, `SELECT COALESCE(t.household_id, ''), t.merchant_key,
		CASE WHEN t.amount_minor > 0 THEN 'in' ELSE 'out' END, d.category_primary, d.category_detailed,
		d.category_confidence, `+tr+`, count(*) FROM transactions t JOIN transaction_details d ON d.transaction_id = t.id
		WHERE `+where+` AND t.merchant_key <> ''
		GROUP BY t.household_id, t.merchant_key, CASE WHEN t.amount_minor > 0 THEN 'in' ELSE 'out' END,
		d.category_primary, d.category_detailed, d.category_confidence, `+tr, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []ConnectorGroupRow
	for rows.Next() {
		var r ConnectorGroupRow
		if err := rows.Scan(&r.HouseholdID, &r.MerchantKey, &r.Sign, &r.Primary, &r.Detailed, &r.Confidence, &r.Transfer, &r.N); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
