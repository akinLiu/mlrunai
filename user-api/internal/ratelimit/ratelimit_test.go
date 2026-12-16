package ratelimit

import (
	"testing"
	"time"
)

func TestLimiterBurstAndRefill(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	l := New(60) // 60/min = 1 token/sec, burst 60
	l.SetClock(func() time.Time { return now })

	// 60 requests allowed immediately.
	for i := 0; i < 60; i++ {
		if !l.Allow("ip:1.2.3.4") {
			t.Fatalf("request %d should be allowed", i+1)
		}
	}
	if l.Allow("ip:1.2.3.4") {
		t.Fatal("61st request in the same instant should be denied")
	}
	// Different key has its own bucket.
	if !l.Allow("ip:5.6.7.8") {
		t.Fatal("different key should have its own bucket")
	}
	// After 1 second exactly one token is refilled.
	now = now.Add(time.Second)
	if !l.Allow("ip:1.2.3.4") {
		t.Fatal("request after refill should be allowed")
	}
	if l.Allow("ip:1.2.3.4") {
		t.Fatal("only one token should have been refilled")
	}
	// Long idle time caps at burst.
	now = now.Add(10 * time.Minute)
	for i := 0; i < 60; i++ {
		if !l.Allow("ip:1.2.3.4") {
			t.Fatalf("refilled burst request %d should be allowed", i+1)
		}
	}
	if l.Allow("ip:1.2.3.4") {
		t.Fatal("bucket should not exceed burst capacity")
	}
}

func TestLimiterDisabled(t *testing.T) {
	l := New(0)
	for i := 0; i < 1000; i++ {
		if !l.Allow("k") {
			t.Fatal("disabled limiter should always allow")
		}
	}
	l2 := New(-5)
	if !l2.Allow("k") {
		t.Fatal("negative limit should disable limiting")
	}
}

func TestLimiterIndependentKeys(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	l := New(30)
	l.SetClock(func() time.Time { return now })
	for i := 0; i < 30; i++ {
		if !l.Allow("a") {
			t.Fatalf("a request %d denied", i+1)
		}
	}
	if l.Allow("a") {
		t.Fatal("a should be exhausted")
	}
	if !l.Allow("b") {
		t.Fatal("b should be unaffected")
	}
}
