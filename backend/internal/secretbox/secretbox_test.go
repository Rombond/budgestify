package secretbox_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/secretbox"
)

func TestSealOpenIsBoundToKeyAndContext(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	b, err := secretbox.New(key)
	if err != nil {
		t.Fatal(err)
	}
	s := b.Seal("access-sandbox-xyz", "conn-1")
	if strings.Contains(s, "access") || s == b.Seal("access-sandbox-xyz", "conn-1") {
		t.Fatalf("sealed = %q (plaintext visible or nonce reused)", s)
	}
	if pt, stale, err := b.Open(s, "conn-1"); err != nil || pt != "access-sandbox-xyz" || stale {
		t.Fatalf("open = %q, %v, %v", pt, stale, err)
	}
	if _, _, err := b.Open(s, "conn-2"); !errors.Is(err, secretbox.ErrOpen) {
		t.Fatal("opened under another context")
	}
	other, _ := secretbox.New(bytes.Repeat([]byte{8}, 32))
	if _, _, err := other.Open(s, "conn-1"); !errors.Is(err, secretbox.ErrOpen) {
		t.Fatal("opened under another key")
	}
	for _, bad := range []string{"", "v1.", "v2" + s[2:], s[:len(s)-2]} {
		if _, _, err := b.Open(bad, "conn-1"); !errors.Is(err, secretbox.ErrOpen) {
			t.Fatalf("opened %q", bad)
		}
	}
}

func TestRotationOpensWithPreviousKeyAndReportsStale(t *testing.T) {
	old, cur := bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 32)
	ob, _ := secretbox.New(old)
	sealed := ob.Seal("tok", "c")
	b, err := secretbox.New(cur, old)
	if err != nil {
		t.Fatal(err)
	}
	pt, stale, err := b.Open(sealed, "c")
	if err != nil || pt != "tok" || !stale {
		t.Fatalf("open old = %q %v %v", pt, stale, err)
	}
	if _, stale, _ := b.Open(b.Seal("tok", "c"), "c"); stale {
		t.Fatal("current-key value reported stale")
	}
}

func TestParseKey(t *testing.T) {
	k := bytes.Repeat([]byte{0xfb}, 32)
	for _, s := range []string{base64.StdEncoding.EncodeToString(k), base64.RawURLEncoding.EncodeToString(k)} {
		if got, err := secretbox.ParseKey(s); err != nil || !bytes.Equal(got, k) {
			t.Fatalf("ParseKey(%q) = %v", s, err)
		}
	}
	for _, s := range []string{"", "short", base64.StdEncoding.EncodeToString(k[:16])} {
		if _, err := secretbox.ParseKey(s); !errors.Is(err, secretbox.ErrBadKey) {
			t.Fatalf("ParseKey(%q) accepted", s)
		}
	}
}

func TestResolveKeySources(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	noSalt := func(context.Context) ([]byte, error) { t.Fatal("salt asked"); return nil, nil }

	// auto: generated once (0600), then reused
	auto := filepath.Join(dir, "budgestify.key")
	k1, origin, err := secretbox.Resolve(ctx, secretbox.Sources{AutoPath: auto}, noSalt)
	if err != nil || len(k1) != 32 || !strings.Contains(origin, "generated") {
		t.Fatalf("auto = %v %q", err, origin)
	}
	if st, _ := os.Stat(auto); st.Mode().Perm() != 0o600 {
		t.Fatalf("key file mode = %v", st.Mode())
	}
	k2, origin, _ := secretbox.Resolve(ctx, secretbox.Sources{AutoPath: auto}, noSalt)
	if !bytes.Equal(k1, k2) || strings.Contains(origin, "generated") || strings.Contains(origin, base64.StdEncoding.EncodeToString(k1)) {
		t.Fatalf("second start: %q", origin)
	}

	// a missing auto key while sealed data exists is an error, never a new key
	if _, _, err := secretbox.Resolve(ctx, secretbox.Sources{AutoPath: filepath.Join(dir, "gone.key"), KeepAuto: true}, noSalt); err == nil {
		t.Fatal("new auto key generated over existing connections")
	}
	if _, err := os.Stat(filepath.Join(dir, "gone.key")); err == nil {
		t.Fatal("key file created")
	}

	// file: raw or base64 text; a bad file is an error that never quotes it
	b64 := filepath.Join(dir, "b64.key")
	_ = os.WriteFile(b64, []byte(base64.StdEncoding.EncodeToString(k1)+"\n"), 0o600)
	if k, _, err := secretbox.Resolve(ctx, secretbox.Sources{File: b64, AutoPath: auto}, noSalt); err != nil || !bytes.Equal(k, k1) {
		t.Fatalf("base64 file: %v", err)
	}
	bad := filepath.Join(dir, "bad.key")
	_ = os.WriteFile(bad, []byte("hunter2-secret"), 0o600)
	if _, _, err := secretbox.Resolve(ctx, secretbox.Sources{File: bad}, noSalt); err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("bad file: %v", err)
	}

	// passphrase: argon2id with the stored salt, stable
	salt := bytes.Repeat([]byte{9}, 16)
	calls := 0
	getSalt := func(context.Context) ([]byte, error) { calls++; return salt, nil }
	p1, _, err := secretbox.Resolve(ctx, secretbox.Sources{Passphrase: "correct horse"}, getSalt)
	p2, _, _ := secretbox.Resolve(ctx, secretbox.Sources{Passphrase: "correct horse"}, getSalt)
	if err != nil || !bytes.Equal(p1, p2) || len(p1) != 32 || calls != 2 || bytes.Equal(p1, secretbox.DeriveKey("other", salt)) {
		t.Fatalf("passphrase: %v", err)
	}

	if _, _, err := secretbox.Resolve(ctx, secretbox.Sources{File: b64, Passphrase: "x"}, getSalt); err == nil {
		t.Fatal("two sources accepted")
	}
	if _, _, err := secretbox.Resolve(ctx, secretbox.Sources{Base64: "short"}, noSalt); err == nil {
		t.Fatal("bad base64 accepted")
	}
}
