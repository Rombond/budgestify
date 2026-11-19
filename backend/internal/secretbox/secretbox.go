// Package secretbox encrypts small secrets at rest (bank connection access tokens) with AES-256-GCM under the
// server's key, and resolves that key from its configured source (key.go). Keys and plaintexts are never logged.
package secretbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
)

// KeySize is the key length in bytes (AES-256).
const KeySize = 32

// ErrBadKey: the key is not 32 bytes (raw, or standard/URL base64).
var ErrBadKey = errors.New("secret key must be 32 bytes, base64-encoded")

// ErrOpen: a sealed value is corrupt, was sealed under an unknown key or bound to other data.
var ErrOpen = errors.New("cannot decrypt sealed value")

// ParseKey decodes a base64 (standard or URL, padded or not) 32-byte key.
func ParseKey(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if k, err := enc.DecodeString(s); err == nil && len(k) == KeySize {
			return k, nil
		}
	}
	return nil, ErrBadKey
}

type key struct {
	id   string
	aead cipher.AEAD
}

// keyID names a key in sealed values without revealing it: 8 hex digits of SHA-256("budgestify-key-id" || key).
func keyID(k []byte) string {
	h := sha256.Sum256(append([]byte("budgestify-key-id"), k...))
	return hex.EncodeToString(h[:4])
}

func newKey(k []byte) (key, error) {
	if len(k) != KeySize {
		return key{}, ErrBadKey
	}
	block, err := aes.NewCipher(k)
	if err != nil {
		return key{}, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return key{}, err
	}
	return key{id: keyID(k), aead: aead}, nil
}

// Box seals under its current key and opens under the current or a previous one (key rotation).
type Box struct {
	current key
	all     map[string]key
}

// New is a Box sealing with current; previous keys only open.
func New(current []byte, previous ...[]byte) (*Box, error) {
	c, err := newKey(current)
	if err != nil {
		return nil, err
	}
	b := &Box{current: c, all: map[string]key{c.id: c}}
	for _, p := range previous {
		k, err := newKey(p)
		if err != nil {
			return nil, err
		}
		if _, dup := b.all[k.id]; !dup {
			b.all[k.id] = k
		}
	}
	return b, nil
}

// Seal encrypts plaintext bound to context (e.g. the row's id: a sealed value copied to another row does not
// open). The result is "v1.<key id>." + base64url(nonce || ciphertext || tag).
func (b *Box) Seal(plaintext, context string) string {
	nonce := make([]byte, b.current.aead.NonceSize())
	_, _ = rand.Read(nonce) // crypto/rand never fails
	out := b.current.aead.Seal(nonce, nonce, []byte(plaintext), []byte(context))
	return "v1." + b.current.id + "." + base64.RawURLEncoding.EncodeToString(out)
}

// Open decrypts a value sealed with a known key and the same context (ErrOpen otherwise). stale is true when it
// was sealed under a previous key: the caller should store Seal(plaintext) again.
func (b *Box) Open(sealed, context string) (plaintext string, stale bool, err error) {
	parts := strings.SplitN(sealed, ".", 3)
	if len(parts) != 3 || parts[0] != "v1" {
		return "", false, ErrOpen
	}
	k, ok := b.all[parts[1]]
	data, derr := base64.RawURLEncoding.DecodeString(parts[2])
	if !ok || derr != nil || len(data) < k.aead.NonceSize()+k.aead.Overhead() {
		return "", false, ErrOpen
	}
	n := k.aead.NonceSize()
	pt, err := k.aead.Open(nil, data[:n], data[n:], []byte(context))
	if err != nil {
		return "", false, ErrOpen
	}
	return string(pt), k.id != b.current.id, nil
}

var randRead = rand.Read
