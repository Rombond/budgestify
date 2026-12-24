package auth

import (
	"context"
	"testing"
)

// Malformed or hostile PHC strings are errors: never a panic, never a match.
func TestCheckPasswordRejectsMalformedHashes(t *testing.T) {
	ctx := context.Background()
	good, err := hashPassword(ctx, "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := checkPassword(ctx, good, "correct horse"); !ok || err != nil {
		t.Fatalf("good hash: %v %v", ok, err)
	}
	const salt16, key32 = "c2FsdHNhbHRzYWx0c2FsdA", "a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2U"
	for name, h := range map[string]string{
		"empty key":    "$argon2id$v=19$m=19456,t=2,p=1$" + salt16 + "$",
		"short key":    "$argon2id$v=19$m=19456,t=2,p=1$" + salt16 + "$a2V5",
		"short salt":   "$argon2id$v=19$m=19456,t=2,p=1$c2E$" + key32,
		"t=0":          "$argon2id$v=19$m=19456,t=0,p=1$" + salt16 + "$" + key32,
		"p=0":          "$argon2id$v=19$m=19456,t=2,p=0$" + salt16 + "$" + key32,
		"huge m":       "$argon2id$v=19$m=4294967295,t=2,p=1$" + salt16 + "$" + key32,
		"trailing":     "$argon2id$v=19$m=19456,t=2,p=1x$" + salt16 + "$" + key32,
		"extra field":  "$argon2id$v=19$m=19456,t=2,p=1,k=3$" + salt16 + "$" + key32,
		"argon2i":      "$argon2i$v=19$m=19456,t=2,p=1$" + salt16 + "$" + key32,
		"not base64":   "$argon2id$v=19$m=19456,t=2,p=1$!!!!!!!!!!!$" + key32,
		"padded":       "$argon2id$v=19$m=19456,t=2,p=1$" + salt16 + "==$" + key32,
		"seven fields": "$argon2id$v=19$m=19456,t=2,p=1$" + salt16 + "$" + key32 + "$x",
	} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("%s: panic %v", name, r)
				}
			}()
			if ok, err := checkPassword(ctx, h, "x"); ok || err == nil {
				t.Errorf("%s: ok=%v err=%v, want an error", name, ok, err)
			}
		}()
	}
}
