package store

import "context"

// loneLeg is the SQL condition "the line (alias p) is a Transfer leg whose other leg is on no Account followed here".
func loneLeg(p string) string {
	return `(` + p + `transfer_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM transactions lo WHERE lo.transfer_id = ` + p + `transfer_id AND lo.id <> ` + p + `id))`
}

// SetHandsOff marks a line a User took back from an automatic path: no automatic pass changes it again.
func (l Ledger) SetHandsOff(ctx context.Context, id string, on bool) error {
	_, err := l.q.ExecContext(ctx, `UPDATE transactions SET hands_off = ? WHERE id = ?`, on, id)
	return err
}

// SetNoMatch keeps a line a User took off a Due item out of every later automatic match.
func (l Ledger) SetNoMatch(ctx context.Context, id string) error {
	_, err := l.q.ExecContext(ctx, `UPDATE transactions SET no_match = ? WHERE id = ?`, true, id)
	return err
}

// NoMatch reports whether no automatic pass may settle a Due item with a line.
func (l Ledger) NoMatch(ctx context.Context, id string) (bool, error) {
	var hands, match bool
	err := l.q.QueryRowContext(ctx, `SELECT hands_off, no_match FROM transactions WHERE id = ?`, id).Scan(&hands, &match)
	return hands || match, one(err)
}

// OpenTransferLines are the live lines of ownerUserID, or Shared on a joint Account, on accountIDs, that the Connector
// tags as a move between Accounts and that are no Transfer leg yet: not a Personal charge, settling nothing, with no
// category a User or a rule chose, and not taken back by a User. By date then id.
func (l Ledger) OpenTransferLines(ctx context.Context, ownerUserID string, accountIDs []string, limit int) ([]TransactionRow, error) {
	if len(accountIDs) == 0 {
		return nil, nil
	}
	args := append([]any{ownerUserID}, anys(accountIDs)...)
	args = append(args, false, limit)
	return l.queryTx(ctx, `SELECT `+txCols+` FROM transactions WHERE deleted_at IS NULL AND transfer_id IS NULL AND amount_minor <> 0
		AND charged_user_id IS NULL AND (category_id IS NULL OR category_source NOT IN ('user', 'rule'))
		AND (owner_user_id = ? OR (owner_user_id IS NULL AND household_id =
			(SELECT a.household_id FROM accounts a WHERE a.id = transactions.account_id)))
		AND account_id IN (`+placeholders(len(accountIDs))+`) AND hands_off = ? AND `+TransferHintSQL("transactions.")+`
		AND NOT EXISTS (SELECT 1 FROM due_items d WHERE d.transaction_id = transactions.id)
		AND NOT `+settlementPayment("transactions.")+`
		ORDER BY date, id LIMIT ?`, args...)
}

// LoneLegDescriptions are the descriptions of ownerUserID's own lines, with their sign, that are a Transfer to or from
// an Account not followed here.
func (l Ledger) LoneLegDescriptions(ctx context.Context, ownerUserID string) (map[[2]string]bool, error) {
	rows, err := l.q.QueryContext(ctx, `SELECT DISTINCT description, CASE WHEN amount_minor > 0 THEN 'in' ELSE 'out' END
		FROM transactions WHERE owner_user_id = ? AND deleted_at IS NULL AND `+loneLeg("transactions."), ownerUserID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[[2]string]bool{}
	for rows.Next() {
		var k [2]string
		if err := rows.Scan(&k[0], &k[1]); err != nil {
			return nil, err
		}
		out[k] = true
	}
	return out, rows.Err()
}

// AccountMasks are the last digits the bank gives for the bank accounts mapped to each of accountIDs.
func (l Ledger) AccountMasks(ctx context.Context, accountIDs []string) (map[string][]string, error) {
	out := map[string][]string{}
	if len(accountIDs) == 0 {
		return out, nil
	}
	rows, err := l.q.QueryContext(ctx, `SELECT account_id, mask FROM bank_connection_accounts WHERE mask <> '' AND account_id IN (`+
		placeholders(len(accountIDs))+`)`, anys(accountIDs)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, mask string
		if err := rows.Scan(&id, &mask); err != nil {
			return nil, err
		}
		out[id] = append(out[id], mask)
	}
	return out, rows.Err()
}

// ConnectorHint is the Connector's category of a line.
type ConnectorHint struct{ Primary, Detailed, Confidence string }

// SortableLines are the lines matching f an automatic pass may categorise: no category, or one an automatic path gave;
// no Transfer leg, no Settlement's payment, not taken back by a User. With each line's Connector category. Newest first.
func (l Ledger) SortableLines(ctx context.Context, f TransactionFilter) ([]TransactionRow, map[string]ConnectorHint, error) {
	f.Limit = 0
	where, args := f.where()
	where += ` AND transfer_id IS NULL AND hands_off = ? AND (category_id IS NULL OR category_source IN ('learned', 'connector', 'builtin'))
		AND NOT ` + settlementPayment("")
	args = append(args, false)
	lines, err := l.queryTx(ctx, `SELECT `+txCols+` FROM transactions WHERE `+where+` ORDER BY date DESC, id DESC`, args...)
	if err != nil || len(lines) == 0 {
		return nil, nil, err
	}
	rows, err := l.q.QueryContext(ctx, `SELECT transaction_id, category_primary, category_detailed, category_confidence
		FROM transaction_details WHERE transaction_id IN (SELECT id FROM transactions WHERE `+where+`)`, args...)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()
	hints := map[string]ConnectorHint{}
	for rows.Next() {
		var id string
		var h ConnectorHint
		if err := rows.Scan(&id, &h.Primary, &h.Detailed, &h.Confidence); err != nil {
			return nil, nil, err
		}
		hints[id] = h
	}
	return lines, hints, rows.Err()
}

// SetCategorySeedKey makes a category a User created the holder of a seeded default.
func (l Ledger) SetCategorySeedKey(ctx context.Context, id, key string, now int64) error {
	return affected(l.q.ExecContext(ctx, `UPDATE categories SET seed_key = ?, updated_at = ? WHERE id = ?`, key, now, id))
}

// CategorySets are the owners of a category set: every User ({user, ""}) and every Household ({"", household}) that has
// at least one category.
func (l Ledger) CategorySets(ctx context.Context) ([][2]string, error) {
	rows, err := l.q.QueryContext(ctx, `SELECT DISTINCT COALESCE(owner_user_id, ''), COALESCE(household_id, '') FROM categories`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out [][2]string
	for rows.Next() {
		var s [2]string
		if err := rows.Scan(&s[0], &s[1]); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// SharedTwin is a bank account of a connection that another User's connection already feeds into a joint Account: the
// same bank, last digits, type and currency.
type SharedTwin struct {
	ExternalID string // the bank account in the connection asked about
	MappedTo   string // the Account it goes to, "" when undecided or ignored
	Ignored    bool
	AccountID  string // the joint Account the other connection feeds
}

// SharedTwins are the SharedTwin of connection connID, whose User is a Member of the joint Account's Household. A bank
// account with two candidates is left out: nothing says which one it is.
func (l Ledger) SharedTwins(ctx context.Context, connID string) ([]SharedTwin, error) {
	rows, err := l.q.QueryContext(ctx, `SELECT DISTINCT b.external_id, COALESCE(b.account_id, ''), b.ignored, a.id
		FROM bank_connection_accounts b JOIN bank_connections c ON c.id = b.connection_id
		JOIN bank_connection_accounts ob ON ob.connection_id <> b.connection_id AND ob.mask = b.mask AND ob.type = b.type
			AND ob.subtype = b.subtype AND ob.currency = b.currency
		JOIN bank_connections oc ON oc.id = ob.connection_id AND oc.user_id <> c.user_id AND oc.provider = c.provider
			AND oc.institution_name = c.institution_name
		JOIN accounts a ON a.id = ob.account_id AND a.deleted_at IS NULL AND a.household_id IS NOT NULL
		JOIN members m ON m.household_id = a.household_id AND m.user_id = c.user_id
		WHERE b.connection_id = ? AND b.mask <> '' AND b.currency <> '' AND c.institution_name <> ''
		ORDER BY b.external_id`, connID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []SharedTwin
	seen := map[string]int{}
	for rows.Next() {
		var t SharedTwin
		if err := rows.Scan(&t.ExternalID, &t.MappedTo, &t.Ignored, &t.AccountID); err != nil {
			return nil, err
		}
		seen[t.ExternalID]++
		out = append(out, t)
	}
	kept := out[:0]
	for _, t := range out {
		if seen[t.ExternalID] == 1 && t.MappedTo != t.AccountID {
			kept = append(kept, t)
		}
	}
	return kept, rows.Err()
}

// SetChargeOwner gives a Recurring charge a new owner and the category it has there.
func (l Ledger) SetChargeOwner(ctx context.Context, id, ownerUserID, householdID, categoryID string, now int64) error {
	return affected(l.q.ExecContext(ctx, `UPDATE recurring_charges SET owner_user_id = ?, household_id = ?, category_id = ?, updated_at = ?
		WHERE id = ?`, nullable(ownerUserID), nullable(householdID), nullable(categoryID), now, id))
}

// ChargesOnAccount are the live Recurring charges planned on an Account, whoever they belong to.
func (l Ledger) ChargesOnAccount(ctx context.Context, accountID string) ([]RecurringChargeRow, error) {
	return l.queryCharges(ctx, `SELECT `+chargeCols+` FROM recurring_charges WHERE account_id = ? AND deleted_at IS NULL ORDER BY id`, accountID)
}

// RulesOnAccount are the Categorisation rules whose condition names an Account, whoever they belong to.
func (l Ledger) RulesOnAccount(ctx context.Context, accountID string) ([]RuleRow, error) {
	return l.queryRules(ctx, `account_id = ?`, accountID)
}

// RulesOnCharge are the Categorisation rules that settle a Recurring charge.
func (l Ledger) RulesOnCharge(ctx context.Context, chargeID string) ([]RuleRow, error) {
	return l.queryRules(ctx, `charge_id = ?`, chargeID)
}

// SetRuleOwner gives a Categorisation rule to a User or a Household, with the category it gives there.
func (l Ledger) SetRuleOwner(ctx context.Context, id, ownerUserID, householdID, categoryID string, now int64) error {
	return affected(l.q.ExecContext(ctx, `UPDATE categorisation_rules SET owner_user_id = ?, household_id = ?, category_id = ?, updated_at = ?
		WHERE id = ?`, nullable(ownerUserID), nullable(householdID), categoryID, now, id))
}
