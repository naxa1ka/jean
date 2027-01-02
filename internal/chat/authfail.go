package chat

import (
	"encoding/json"
	"sync"

	"github.com/coollabsio/jean/internal/chat/backend"
	"github.com/coollabsio/jean/internal/core"
)

// Sessions whose last turn failed because the backend CLI is not logged in.
// Backends report failures only as chat:error events, from many places, so a
// listener records auth failures here and the send path withdraws the prompt
// (back to the composer, out of history) instead of keeping a failed attempt:
// the user must log in and resend anyway.

var (
	authFailedMu       sync.Mutex
	authFailedSessions = map[string]bool{}
)

// startAuthFailureListener records chat:error auth failures. Emit calls sinks
// synchronously, so the entry exists before the send path finishes the run.
func startAuthFailureListener(rt *core.Runtime) {
	rt.Subscribe(func(event string, payload json.RawMessage) {
		if event != backend.EventError {
			return
		}
		var error struct {
			SessionID string `json:"session_id"`
			Error     string `json:"error"`
		}
		if json.Unmarshal(payload, &error) != nil || !backend.IsCLIAuthError(error.Error) {
			return
		}
		authFailedMu.Lock()
		authFailedSessions[error.SessionID] = true
		authFailedMu.Unlock()
	})
}

// takeAuthFailure reports whether the session's turn failed on auth since
// the last call, and clears it.
func takeAuthFailure(sessionID string) bool {
	authFailedMu.Lock()
	defer authFailedMu.Unlock()
	failed := authFailedSessions[sessionID]
	delete(authFailedSessions, sessionID)
	return failed
}
