package ledger

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/Rombond/budgestify/backend/internal/store"
)

// Errors of an entry sent again (ADR 0024).
var (
	// ErrKeyReused: the key came with another entry before.
	ErrKeyReused = errors.New("this idempotency key was used for another entry")
	// ErrAlreadyRecorded: the entry was recorded, then deleted or moved out of the actor's sight.
	ErrAlreadyRecorded = errors.New("this entry was recorded before and is no longer there")
)

// recorded is the id of what the actor's key recorded before, "" for a new key or none. Call it in the write transaction
// that records the entry: two identical requests at once then record one.
func recorded(ctx context.Context, sc scope, key, kind string, in any) (string, error) {
	if key == "" {
		return "", nil
	}
	k, err := sc.l.IdempotencyKey(ctx, sc.actor, key)
	if errors.Is(err, store.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	hash, err := entryHash(in)
	if err != nil {
		return "", err
	}
	if k.Kind != kind || k.RequestHash != hash {
		return "", ErrKeyReused
	}
	return k.EntityID, nil
}

// keep remembers what key recorded.
func keep(ctx context.Context, sc scope, key, kind string, in any, id string, now int64) error {
	if key == "" {
		return nil
	}
	hash, err := entryHash(in)
	if err != nil {
		return err
	}
	return sc.l.InsertIdempotencyKey(ctx, store.IdempotencyKey{UserID: sc.actor, Key: key, Kind: kind, RequestHash: hash,
		EntityID: id, CreatedAt: now})
}

// entryHash identifies an entry's content. Empty fields are left out, so a field added to the inputs later does not change
// the hash of an entry a phone still holds.
func entryHash(in any) (string, error) {
	raw, err := json.Marshal(in)
	if err != nil {
		return "", err
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		return "", err
	}
	for k, v := range fields {
		if v == nil || v == "" {
			delete(fields, k)
		}
	}
	if raw, err = json.Marshal(fields); err != nil { // keys are sorted
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func gone(err error) error {
	if errors.Is(err, ErrNotFound) {
		return ErrAlreadyRecorded
	}
	return err
}

// replayedTransfer reads a Transfer recorded before; both legs must still be there.
func replayedTransfer(ctx context.Context, sc scope, id string) (Transfer, error) {
	legs, err := sc.l.TransferLegs(ctx, id)
	if err != nil {
		return Transfer{}, err
	}
	if len(legs) != 2 {
		return Transfer{}, ErrAlreadyRecorded
	}
	tr := Transfer{ID: id}
	for i, out := range []*Transaction{&tr.Out, &tr.In} { // ordered by amount: the outflow first
		row, err := sc.line(ctx, legs[i].ID, false)
		if err != nil {
			return Transfer{}, gone(err)
		}
		*out = transactionOf(row)
	}
	return tr, nil
}
