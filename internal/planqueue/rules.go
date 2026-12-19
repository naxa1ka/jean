package planqueue

import (
	"fmt"
	"strings"

	"github.com/coollabsio/jean/internal/chat/model"
	"github.com/coollabsio/jean/internal/chat/store"
)

// Pure runner rules (port of the top of the fork's scheduler.rs). The IO in
// scheduler.go only gathers facts and applies these decisions.

// worktreeFacts decide whether the runner may start a plan in a worktree.
type worktreeFacts struct {
	// ownedLive: a run that this runner owns is live in the worktree.
	ownedLive bool
	// paused: .jean/plans/QUEUE_PAUSED exists.
	paused bool
	// blocked: .jean/blocked/ has a *.md file.
	blocked bool
	// unownedRunning: running/ has a plan that this runner does not own.
	unownedRunning bool
	// foreignLive: a live session that this runner does not own is not in plan mode.
	foreignLive bool
}

type skip int

const (
	skipNone skip = iota
	skipOwnedRun
	skipPaused
	skipBlocked
	skipUnownedRunning
	skipForeignSession
)

func (s skip) reason() string {
	switch s {
	case skipOwnedRun:
		return "a queue run is live"
	case skipPaused:
		return "queue paused (QUEUE_PAUSED marker)"
	case skipBlocked:
		return "blocker marker in .jean/blocked/; queue stopped until a human clears it"
	case skipUnownedRunning:
		return "running/ holds a plan this runner does not own"
	case skipForeignSession:
		return "foreign build/yolo session running; deferring queue"
	}
	return ""
}

func skipReason(f worktreeFacts) skip {
	switch {
	case f.ownedLive:
		return skipOwnedRun
	case f.paused:
		return skipPaused
	case f.blocked:
		return skipBlocked
	case f.unownedRunning:
		return skipUnownedRunning
	case f.foreignLive:
		return skipForeignSession
	}
	return skipNone
}

// sessionView is one session as the foreign-session rule sees it.
type sessionView struct {
	id   string
	live bool
	// mode: the live run's execution mode, else the selected mode; "" = unknown.
	mode string
}

// hasForeignLiveSession: a live session that the runner does not own blocks
// the queue unless it is in plan mode. Upstream has more modes than the
// fork's build/yolo (auto, supervised); all of them can change files. An
// unknown mode does not block (as in the fork).
func hasForeignLiveSession(sessions []sessionView, owned map[string]bool) bool {
	for _, s := range sessions {
		if s.live && !owned[s.id] && s.mode != "" && !strings.EqualFold(s.mode, "plan") {
			return true
		}
	}
	return false
}

// planText is one pending plan and its text, in run order.
type planText struct {
	name, text string
}

// pick is the result of pickPlan: ready with name and text, or a wait
// reason, or neither (no pending plan).
type pick struct {
	ready      bool
	name, text string
	wait       string
}

// pickPlan returns the lowest-sorted pending plan whose gate is met.
func pickPlan(pending []planText, gate func(text string) gateResult) pick {
	firstReason := ""
	for _, p := range pending {
		r := gate(p.text)
		if r.met {
			return pick{ready: true, name: p.name, text: p.text}
		}
		if firstReason == "" {
			firstReason = p.name + ": " + r.reason
		}
	}
	if firstReason == "" {
		return pick{}
	}
	return pick{wait: fmt.Sprintf("%d pending, none ready (%s)", len(pending), firstReason)}
}

// runEndFor maps a run state to the outcome status. ok is false while it is live.
func runEndFor(status model.RunStateStatus) (runEnd, bool) {
	switch status {
	case model.RunStateRunning, model.RunStateResumable:
		return 0, false
	case model.RunStateError, model.RunStateCancelled:
		return runError, true
	}
	return runDone, true
}

type recoveryKind int

const (
	recoverOrphan recoveryKind = iota
	recoverAdopt
	recoverReclaim
)

type recovery struct {
	kind recoveryKind
	// end: the run end of a reclaim.
	end runEnd
}

// recoveryAction is what startup recovery does with a running/*.md plan.
// statusOK is false when the session metadata is missing.
func recoveryAction(sessionID string, status model.RunStateStatus, statusOK bool) recovery {
	if sessionID == "" || !statusOK {
		return recovery{kind: recoverOrphan}
	}
	if end, ok := runEndFor(status); ok {
		return recovery{kind: recoverReclaim, end: end}
	}
	return recovery{kind: recoverAdopt}
}

type sendState int

const (
	// sendAdopted: adopted after a restart; no send goroutine, the run state decides.
	sendAdopted sendState = iota
	// sendInFlight: backend.Send has not returned yet. It blocks for the whole turn.
	sendInFlight
	sendReturnedOK
	sendReturnedErr
)

// runView is what the runner reads from the session metadata.
type runView struct {
	status model.RunStateStatus
	// runs: len(metadata.Runs).
	runs int
	// pendingQueue: the session has queued prompts that the queue drain will
	// start as a new turn (not waiting for input, last run not provider-rejected).
	pendingQueue bool
}

// ownedRunEnd tells whether an owned run has ended, and how.
//   - A live run state never ends the run. Queued prompts count as live for
//     runs that the runner started: Jean's queue drain starts them right
//     after the plan turn. Not for adopted runs: the resume path never drains.
//   - While the send is in flight, only a chat end event ends it.
//   - A failed send, an error event or an error state is a session error.
//
// view is nil when the metadata is gone.
func ownedRunEnd(send sendState, eventEnd *runEnd, view *runView) (runEnd, bool) {
	if view != nil && (view.status.IsLive() || (view.pendingQueue && send != sendAdopted)) {
		return 0, false
	}
	if send == sendReturnedErr || (eventEnd != nil && *eventEnd == runError) {
		return runError, true
	}
	switch {
	case send == sendInFlight && eventEnd == nil:
		return 0, false
	case view != nil:
		return runEndFor(view.status)
	case send == sendAdopted:
		// Metadata is gone. An adopted run waits; a returned send cannot be checked.
		return 0, false
	}
	return runError, true
}

// claimOrDiscard claims plan into runningDir. When the atomic rename fails
// (another runner took it), it calls discard so the caller can close the
// new session.
func claimOrDiscard(plan, runningDir string, discard func(error)) (string, bool) {
	path, err := claimAtomic(plan, runningDir)
	if err != nil {
		discard(err)
		return "", false
	}
	return path, true
}

// planStem is the plan file name minus its last 3 bytes (".md").
func planStem(name string) string {
	if len(name) >= 3 {
		return name[:len(name)-3]
	}
	return name
}

// isNonClaudeModel: a model id that upstream send routes to another backend
// (inferBackendFromModel in internal/chat/resolve.go). The queue runs plans
// on Claude only, as the fork did.
func isNonClaudeModel(m string) bool {
	for _, prefix := range []string{"commandcode/", "kimi/", "devin/", "antigravity/"} {
		if strings.HasPrefix(m, prefix) {
			return true
		}
	}
	return store.IsCursorModel(m) || store.IsPiModel(m) || store.IsOpencodeModel(m) ||
		store.IsGrokModel(m) || store.IsKiroModel(m) || store.IsCopilotModel(m) ||
		store.IsMuseModel(m) || store.IsCodexModel(m)
}
