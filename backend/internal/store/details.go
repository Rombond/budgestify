package store

import "context"

// TransactionDetailsRow is what a Connector reported about an imported Transaction (transaction_details).
type TransactionDetailsRow struct {
	TransactionID                                         string
	MerchantName, MerchantEntityID                        string
	CategoryPrimary, CategoryDetailed, CategoryConfidence string
	// CategoryVersion is the taxonomy version the Connector reported ("v1", "v2"), "" when it did not say
	CategoryVersion string
	// OriginalDescription is the bank's own wording of the line, "" when the Connector gave none
	OriginalDescription string
	UpdatedAt           int64
}

// UpsertTransactionDetails stores or replaces the details of a Transaction.
func (l Ledger) UpsertTransactionDetails(ctx context.Context, d TransactionDetailsRow) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO transaction_details (transaction_id, merchant_name, merchant_entity_id,
		category_primary, category_detailed, category_confidence, category_version, original_description, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (transaction_id) DO UPDATE SET merchant_name = excluded.merchant_name,
		merchant_entity_id = excluded.merchant_entity_id, category_primary = excluded.category_primary,
		category_detailed = excluded.category_detailed, category_confidence = excluded.category_confidence,
		category_version = excluded.category_version, original_description = excluded.original_description,
		updated_at = excluded.updated_at`, d.TransactionID, d.MerchantName, d.MerchantEntityID, d.CategoryPrimary,
		d.CategoryDetailed, d.CategoryConfidence, d.CategoryVersion, d.OriginalDescription, d.UpdatedAt)
	return err
}

// SetOriginalDescription stores only the bank's wording of a Transaction, leaving every other detail untouched
// (the row is created, with empty merchant and category details, when the line has none).
func (l Ledger) SetOriginalDescription(ctx context.Context, transactionID, original string, now int64) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO transaction_details (transaction_id, merchant_name, merchant_entity_id,
		category_primary, category_detailed, category_confidence, category_version, original_description, updated_at)
		VALUES (?, '', '', '', '', '', '', ?, ?)
		ON CONFLICT (transaction_id) DO UPDATE SET original_description = excluded.original_description,
		updated_at = excluded.updated_at`, transactionID, original, now)
	return err
}

// TransactionDetails reads the details of a Transaction (ErrNotFound when it has none).
func (l Ledger) TransactionDetails(ctx context.Context, transactionID string) (TransactionDetailsRow, error) {
	var d TransactionDetailsRow
	err := l.q.QueryRowContext(ctx, `SELECT transaction_id, merchant_name, merchant_entity_id, category_primary,
		category_detailed, category_confidence, category_version, original_description, updated_at FROM transaction_details WHERE transaction_id = ?`,
		transactionID).Scan(&d.TransactionID, &d.MerchantName, &d.MerchantEntityID, &d.CategoryPrimary,
		&d.CategoryDetailed, &d.CategoryConfidence, &d.CategoryVersion, &d.OriginalDescription, &d.UpdatedAt)
	return d, one(err)
}
