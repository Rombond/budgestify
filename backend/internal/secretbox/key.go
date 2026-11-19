package secretbox

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/crypto/argon2"
)

// Passphrase derivation (argon2id): 3 passes over 64 MiB, 4 lanes, 32-byte output. The 16-byte salt is random
// and kept by the caller (the database). Changing these values changes the key: never edit them, add a version.
const (
	kdfTime    = 3
	kdfMemory  = 64 * 1024 // KiB
	kdfThreads = 4
	SaltSize   = 16
)

// Sources are the configured places the key may come from; at most one may be set (an error otherwise). With
// none, a key file is generated at AutoPath on first start.
type Sources struct {
	File       string // BUDGESTIFY_SECRET_KEY_FILE: 32 raw bytes, or base64 text
	Base64     string // BUDGESTIFY_SECRET_KEY
	Passphrase string // BUDGESTIFY_SECRET_PASSPHRASE
	AutoPath   string // generated key file, next to the database ("" = no auto key)
	// KeepAuto: data sealed under the auto key exists, so a missing AutoPath file is an error (a volume not
	// mounted?), never a reason to generate a new key.
	KeepAuto bool
}

// Resolve returns the key and a description of where it came from (never the key). salt returns the stored
// passphrase salt, generating and storing one on first use.
func Resolve(ctx context.Context, s Sources, salt func(context.Context) ([]byte, error)) (key []byte, origin string, err error) {
	set := 0
	for _, v := range []string{s.File, s.Base64, s.Passphrase} {
		if v != "" {
			set++
		}
	}
	switch {
	case set > 1:
		return nil, "", errors.New("set only one of BUDGESTIFY_SECRET_KEY_FILE, BUDGESTIFY_SECRET_KEY, BUDGESTIFY_SECRET_PASSPHRASE")
	case s.File != "":
		k, err := ReadKeyFile(s.File)
		return k, "key file " + s.File, err
	case s.Base64 != "":
		k, err := ParseKey(s.Base64)
		if err != nil {
			return nil, "", errors.New("BUDGESTIFY_SECRET_KEY must be 32 bytes, base64-encoded (openssl rand -base64 32)")
		}
		return k, "BUDGESTIFY_SECRET_KEY", nil
	case s.Passphrase != "":
		sl, err := salt(ctx)
		if err != nil {
			return nil, "", err
		}
		return DeriveKey(s.Passphrase, sl), "passphrase (argon2id)", nil
	case s.AutoPath == "":
		return nil, "", errors.New("no secret key configured")
	}
	k, created, err := autoKey(s.AutoPath, s.KeepAuto)
	if err != nil {
		return nil, "", err
	}
	if created {
		return k, "generated key file " + s.AutoPath, nil
	}
	return k, "key file " + s.AutoPath, nil
}

// DeriveKey is the argon2id key of a passphrase and salt.
func DeriveKey(passphrase string, salt []byte) []byte {
	return argon2.IDKey([]byte(passphrase), salt, kdfTime, kdfMemory, kdfThreads, KeySize)
}

// ReadKeyFile reads a key file: exactly 32 raw bytes, or base64 text of 32 bytes. Errors never quote it.
func ReadKeyFile(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read secret key file %s: %w", path, errors.Unwrap(err))
	}
	if len(b) == KeySize {
		return b, nil
	}
	k, err := ParseKey(string(b))
	if err != nil {
		return nil, fmt.Errorf("secret key file %s: %w", path, ErrBadKey)
	}
	return k, nil
}

// autoKey reads the key file at path, or creates it (0600, 32 random bytes) when missing.
func autoKey(path string, keep bool) ([]byte, bool, error) {
	if k, err := ReadKeyFile(path); err == nil {
		return k, false, nil
	} else if _, serr := os.Stat(path); !errors.Is(serr, fs.ErrNotExist) {
		return nil, false, err
	}
	if keep {
		return nil, false, fmt.Errorf("secret key file %s is missing but encrypted secrets exist: restore it "+
			"(is its volume mounted?) or set BUDGESTIFY_SECRET_KEY_FILE", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, false, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, false, fmt.Errorf("create secret key file %s: %w", path, errors.Unwrap(err))
	}
	k := make([]byte, KeySize)
	_, _ = randRead(k)
	if _, err := f.Write(k); err != nil {
		_ = f.Close()
		return nil, false, err
	}
	if err := f.Close(); err != nil {
		return nil, false, err
	}
	return k, true, nil
}
