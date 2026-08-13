// attemptlog.go is request_payment/payment_status's shared, in-memory,
// best-effort record of terminal Pay outcomes keyed by attempt_id.
//
// It is lost on process restart, and that is fine: the chain (Vault state,
// the settlement token's balances) remains the sole authoritative record of
// what actually settled. This log exists only so payment_status can
// reconcile a request_payment attempt for an agent whose client gave up
// waiting on the synchronous call before it returned (MCP-05/06's "same
// result" guarantee across the two tools).
package main

import (
	"sync"

	"sign-extension/tools/pkg/agentpay"
)

// AttemptLog is a mutex-guarded, in-memory map from attempt_id to the
// terminal agentpay.PayResult recorded for that attempt. The zero value is
// not usable; construct with NewAttemptLog. Safe for concurrent use.
type AttemptLog struct {
	mu sync.Mutex
	m  map[string]agentpay.PayResult
}

// NewAttemptLog constructs an empty AttemptLog.
func NewAttemptLog() *AttemptLog {
	return &AttemptLog{m: make(map[string]agentpay.PayResult)}
}

// Put records r as the terminal result for id, overwriting any prior entry
// for the same id. attempt ids are fresh crypto/rand hex per call (tools.go),
// so a collision should never happen in practice.
func (l *AttemptLog) Put(id string, r agentpay.PayResult) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.m[id] = r
}

// Get returns the terminal result recorded for id, or (_, false) if id is
// unknown — never issued, or lost across a restart. Callers must treat
// ok=false as "unknown," never as a status of its own.
func (l *AttemptLog) Get(id string) (agentpay.PayResult, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	r, ok := l.m[id]
	return r, ok
}
