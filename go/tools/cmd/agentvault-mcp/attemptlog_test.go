package main

import (
	"sync"
	"testing"

	"sign-extension/pkg/x402"
	"sign-extension/tools/pkg/agentpay"
)

// TestAttemptLog_PutGetRoundTrip proves the basic contract: what Put stores,
// Get returns.
func TestAttemptLog_PutGetRoundTrip(t *testing.T) {
	l := NewAttemptLog()
	want := agentpay.PayResult{Status: x402.StatusPaid, TxHash: "0xabc", Body: []byte("hello")}

	l.Put("attempt-1", want)

	got, ok := l.Get("attempt-1")
	if !ok {
		t.Fatalf("Get(%q) ok = false, want true", "attempt-1")
	}
	if got.Status != want.Status {
		t.Errorf("Status = %q, want %q", got.Status, want.Status)
	}
	if got.TxHash != want.TxHash {
		t.Errorf("TxHash = %q, want %q", got.TxHash, want.TxHash)
	}
	if string(got.Body) != string(want.Body) {
		t.Errorf("Body = %q, want %q", got.Body, want.Body)
	}
}

// TestAttemptLog_GetUnknown proves an id that was never Put reports ok=false
// rather than a zero-value result that could be mistaken for a real outcome.
func TestAttemptLog_GetUnknown(t *testing.T) {
	l := NewAttemptLog()

	_, ok := l.Get("never-put")
	if ok {
		t.Errorf("Get(%q) ok = true, want false for an id that was never Put", "never-put")
	}
}

// TestAttemptLog_ConcurrentPutGet is a race-detector proof: concurrent Put
// and Get across a handful of ids must never trip `go test -race`.
func TestAttemptLog_ConcurrentPutGet(t *testing.T) {
	l := NewAttemptLog()
	ids := []string{"a", "b", "c", "d", "e"}

	var wg sync.WaitGroup
	for i := 0; i < 200; i++ {
		id := ids[i%len(ids)]
		wg.Add(2)
		go func(id string, n int) {
			defer wg.Done()
			l.Put(id, agentpay.PayResult{Status: x402.StatusPaid, TxHash: id})
		}(id, i)
		go func(id string) {
			defer wg.Done()
			l.Get(id)
		}(id)
	}
	wg.Wait()
}
