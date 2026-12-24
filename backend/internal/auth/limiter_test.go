package auth

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

// A full table lets new keys in, and a flood of invented logins does not wipe the counter of the one being guessed.
func TestAFullLimiterRefusesNobodyAndKeepsTheBlockedLogin(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	l := newLimiter(15*time.Minute, 50)
	try := func(key string, max int) time.Duration {
		now = now.Add(time.Millisecond)
		wait, _ := l.reserve(now, limitedKey{key: key, max: max})
		return wait
	}
	for range 5 {
		if try("login:alice", 5) != 0 {
			t.Fatal("alice blocked too early")
		}
	}
	for i := range 1000 {
		for range 4 { // several tries each: still fewer than alice's
			if wait := try(fmt.Sprintf("login:x%d", i), 5); wait != 0 {
				t.Fatalf("new key %d refused for %s", i, wait)
			}
		}
	}
	if len(l.tries) > 50 {
		t.Fatalf("%d keys kept, want at most 50", len(l.tries))
	}
	if try("login:alice", 5) == 0 {
		t.Fatal("the flood wiped alice's counter")
	}
}

// Password checks nobody waits for any more stop queueing, and a full queue is refused at once.
func TestTheQueueOfPasswordChecksIsBounded(t *testing.T) {
	for range cap(hashSlots) {
		hashSlots <- struct{}{}
	}
	drained := false
	drain := func() {
		if !drained {
			drained = true
			for range cap(hashSlots) {
				<-hashSlots
			}
		}
	}
	defer drain()
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	done := make(chan error, cap(hashQueue))
	for range cap(hashQueue) {
		go func() { _, err := checkPassword(ctx, dummyHash, "x"); done <- err }()
	}
	for deadline := time.Now().Add(5 * time.Second); len(hashQueue) < cap(hashQueue); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d waiting, want %d", len(hashQueue), cap(hashQueue))
		}
	}
	if _, err := checkPassword(context.Background(), dummyHash, "x"); !errors.Is(err, ErrBusy) {
		t.Fatalf("past the queue: %v, want ErrBusy", err)
	}
	leave()
	for range cap(hashQueue) {
		if err := <-done; !errors.Is(err, ErrBusy) {
			t.Fatalf("abandoned check: %v, want ErrBusy", err)
		}
	}
	drain()
	if ok, err := checkPassword(context.Background(), dummyHash, "budgestify-dummy-password"); !ok || err != nil {
		t.Fatalf("after the flood: %v %v", ok, err)
	}
}
