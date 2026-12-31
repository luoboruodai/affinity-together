package main

import "sync"

// Pure, platform-independent pieces of coreBridge so macOS unit tests can verify
// queue coalescing and writer shutdown semantics without Win32.

type parityAuditBridgeQueue struct {
	mu    sync.Mutex
	items []map[string]any
}

// push appends a message and reports whether it transitioned the queue from
// empty to non-empty (the caller should post one wake-up message).
func (q *parityAuditBridgeQueue) push(m map[string]any) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.items = append(q.items, m)
	return len(q.items) == 1
}

// drain atomically removes and returns all queued messages.
func (q *parityAuditBridgeQueue) drain() []map[string]any {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := q.items
	q.items = nil
	return out
}

func (q *parityAuditBridgeQueue) len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.items)
}

// parityAuditCanSend reports whether a sender should attempt a channel send.
// nil done/stop channels are treated as still-open.
func parityAuditCanSend(done, stop <-chan struct{}) bool {
	select {
	case <-done:
		return false
	default:
	}
	select {
	case <-stop:
		return false
	default:
	}
	return true
}

// parityAuditNextCommand returns the next command to write to core stdin.
// Once stop is closed it returns ok=false (after any already-started write
// finishes) so the caller can close stdin and give core an EOF for graceful
// session.close({silent:true}). Commands are never lost silently by closing the
// commands channel underneath concurrent senders.
func parityAuditNextCommand(commands <-chan map[string]any, stop <-chan struct{}) (map[string]any, bool) {
	select {
	case <-stop:
		return nil, false
	default:
	}
	select {
	case <-stop:
		return nil, false
	case msg := <-commands:
		if msg == nil {
			return nil, false
		}
		return msg, true
	}
}
