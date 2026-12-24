package store

import (
	"context"
	"database/sql"
	"errors"
)

// IdempotencyKey is the key a client gave one entry, and what was recorded for it (ADR 0024).
type IdempotencyKey struct {
	UserID      string
	Key         string
	Kind        string // transaction, transfer
	RequestHash string
	EntityID    string
	CreatedAt   int64
}

// IdempotencyKey returns a User's key (ErrNotFound when it was never used).
func (l Ledger) IdempotencyKey(ctx context.Context, userID, key string) (IdempotencyKey, error) {
	k := IdempotencyKey{UserID: userID, Key: key}
	err := l.q.QueryRowContext(ctx, `SELECT kind, request_hash, entity_id, created_at FROM idempotency_keys
		WHERE user_id = ? AND idem_key = ?`, userID, key).Scan(&k.Kind, &k.RequestHash, &k.EntityID, &k.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return k, err
}

// InsertIdempotencyKey keeps a key, in the transaction that records its entry.
func (l Ledger) InsertIdempotencyKey(ctx context.Context, k IdempotencyKey) error {
	_, err := l.q.ExecContext(ctx, `INSERT INTO idempotency_keys (user_id, idem_key, kind, request_hash, entity_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`, k.UserID, k.Key, k.Kind, k.RequestHash, k.EntityID, k.CreatedAt)
	return err
}
