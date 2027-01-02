package queue

import (
	"encoding/json"
	"sync"

	"github.com/coollabsio/jean/internal/chat/backend"
	"github.com/coollabsio/jean/internal/chat/model"
	"github.com/coollabsio/jean/internal/chat/store"
	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/projects"
)

// An error after partial output is saved as a cancelled run with its reply. The
// run has no place for the error, so the lead of a child would read "cancelled"
// while the quiet chat:error told nobody. The last error of a turn is kept here
// until reportRunEnd takes it.
var turnErrors sync.Map // session id -> error text

func init() { core.OnStart(startTurnErrorListener) }

// startTurnErrorListener records chat:error. A stop of the user wins over an
// error that came before it.
func startTurnErrorListener(rt *core.Runtime) {
	rt.Subscribe(func(event string, payload json.RawMessage) {
		if event != backend.EventError && event != backend.EventCancelled {
			return
		}
		var p struct {
			SessionID string `json:"session_id"`
			Error     string `json:"error"`
		}
		if json.Unmarshal(payload, &p) != nil {
			return
		}
		if event == backend.EventCancelled {
			turnErrors.Delete(p.SessionID)
		} else {
			turnErrors.Store(p.SessionID, p.Error)
		}
	})
}

// takeTurnError returns and clears the error of the session's last turn.
func takeTurnError(sessionID string) *string {
	text, ok := turnErrors.LoadAndDelete(sessionID)
	if !ok {
		return nil
	}
	return core.Ptr(text.(string))
}

// cancelledByError reports whether the error of a turn must replace "cancelled"
// in the report. Only for a child of an orchestrator: other delegated sessions
// showed the error to the user already.
func cancelledByError(rt *core.Runtime, m *model.SessionMetadata) bool {
	run := lastRun(m)
	if run == nil || run.Status != model.RunCancelled || run.ProviderRejected {
		return false
	}
	data, err := projects.LoadProjectsData(rt)
	return err == nil && store.OrchestratorOfChild(rt, data, m) != nil
}
