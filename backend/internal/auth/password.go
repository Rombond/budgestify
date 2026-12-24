package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

// argon2id parameters: OWASP's 19 MiB, 2 passes, 1 lane profile. Stored in each hash, so they can be raised
// later without invalidating existing hashes.
const (
	argonMemory  = 19 * 1024
	argonTime    = 2
	argonThreads = 1
	argonKeyLen  = 32
)

// hashSlots bounds concurrent argon2 runs (each takes argonMemory KiB), so a burst of logins cannot exhaust
// memory or CPU.
var hashSlots = make(chan struct{}, runtime.NumCPU())

// hashQueue bounds how many wait for a slot, to well under a second of waiting: past it the server says it is busy.
var hashQueue = make(chan struct{}, 16*cap(hashSlots))

// ErrBusy: too many passwords are being checked, or the request ended while it waited. Nothing was checked.
var ErrBusy = errors.New("too many passwords being checked")

func withHashSlot(ctx context.Context, fn func() []byte) ([]byte, error) {
	select {
	case hashSlots <- struct{}{}:
	default:
		select {
		case hashQueue <- struct{}{}:
		default:
			return nil, ErrBusy
		}
		select {
		case hashSlots <- struct{}{}:
			<-hashQueue
		case <-ctx.Done():
			<-hashQueue
			return nil, ErrBusy
		}
	}
	defer func() { <-hashSlots }()
	if ctx.Err() != nil {
		return nil, ErrBusy
	}
	return fn(), nil
}

// hashPassword is the argon2id PHC string of password: $argon2id$v=19$m=…,t=…,p=…$salt$key.
func hashPassword(ctx context.Context, password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key, err := withHashSlot(ctx, func() []byte {
		return argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	})
	if err != nil {
		return "", err
	}
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemory, argonTime, argonThreads,
		b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

var phcParams = regexp.MustCompile(`^m=([0-9]{1,7}),t=([0-9]{1,2}),p=([0-9]{1,2})$`)

var errBadHash = errors.New("malformed password hash")

// phc is a parsed argon2id hash. parsePHC accepts only sane values: 8 KiB ≤ m ≤ 256 MiB, 1 ≤ t ≤ 10,
// 1 ≤ p ≤ 16, salt 8–64 bytes, key 16–64 bytes, canonical unpadded base64, exactly six '$' fields.
type phc struct {
	m, t      uint32
	p         uint8
	salt, key []byte
}

func parsePHC(hash string) (phc, error) {
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" || parts[2] != "v="+strconv.Itoa(argon2.Version) {
		return phc{}, errBadHash
	}
	mp := phcParams.FindStringSubmatch(parts[3])
	if mp == nil {
		return phc{}, errBadHash
	}
	m, _ := strconv.Atoi(mp[1])
	t, _ := strconv.Atoi(mp[2])
	p, _ := strconv.Atoi(mp[3])
	if m < 8 || m > 256*1024 || t < 1 || t > 10 || p < 1 || p > 16 || m < 8*p {
		return phc{}, errBadHash
	}
	b64 := base64.RawStdEncoding.Strict()
	salt, err := b64.DecodeString(parts[4])
	if err != nil || len(salt) < 8 || len(salt) > 64 {
		return phc{}, errBadHash
	}
	key, err := b64.DecodeString(parts[5])
	if err != nil || len(key) < 16 || len(key) > 64 {
		return phc{}, errBadHash
	}
	return phc{m: uint32(m), t: uint32(t), p: uint8(p), salt: salt, key: key}, nil //nolint:gosec // bounded above
}

// checkPassword reports whether password matches the PHC hash, in constant time for the key comparison. ErrBusy: it was not checked.
func checkPassword(ctx context.Context, hash, password string) (bool, error) {
	h, err := parsePHC(hash)
	if err != nil {
		return false, err
	}
	got, err := withHashSlot(ctx, func() []byte {
		return argon2.IDKey([]byte(password), h.salt, h.t, h.m, h.p, uint32(len(h.key))) //nolint:gosec // ≤ 64
	})
	if err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare(got, h.key) == 1, nil
}

// dummyHash is checked against when the login is unknown, so both failures take the same time.
var dummyHash, _ = hashPassword(context.Background(), "budgestify-dummy-password")
