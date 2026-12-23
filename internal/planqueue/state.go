package planqueue

import (
	"sync"
	"time"
)

// queueMu serializes runner ticks and queue mutations, so a command does not
// move files while a tick picks, claims or finishes a plan (fork TICK_LOCK).
var queueMu sync.Mutex

// ownedRun is one plan run that this runner started and owns.
type ownedRun struct {
	worktreeID   string
	worktreePath string
	plansDir     string
	planPath     string
	// startHead: worktree HEAD at the start of this phase for plan and fix
	// (claim time for plan); a triage run keeps the plan's start head.
	// "" = unknown.
	startHead string
	// phase: findings-review phase of this run.
	phase phase
	// planSid: session id of the plan phase (sessionId of .sid.txt).
	planSid string
	// at: claim time; reused on each .sid.txt rewrite.
	at string
	// planText: the plan text as on disk (without the report instruction).
	planText string
	// fixFindings: plan_queue_settings.fix_findings at plan start (or at recovery).
	fixFindings bool
	// seenRunning: the session was seen live or with a run.
	seenRunning bool
	send        sendState
	// eventEnd: end from a chat end event; an error end is sticky.
	eventEnd *runEnd
	// model: the resolved model ("" = backend default), reused by every phase.
	model string
	// Drain race guard (send returned, or a done end while in flight): the
	// outcome waits for two
	// observations, at least settleDelay apart, with the same run count and
	// an ended state.
	observed     bool
	observedRuns int
	observedAt   time.Time
}

// state is the in-memory runner state that the commands read.
type state struct {
	mu sync.Mutex
	// owned: session id → run.
	owned map[string]*ownedRun
	// wait: worktree id → latest WAIT reason (pending plans exist, none is ready).
	wait map[string]string
	// tries: <plansDir>/<name> → "never ran" tries. Resets on restart.
	tries map[string]int
	// skipLogged: worktree id → last SKIP, so a skip is logged once per streak.
	skipLogged map[string]skip
	// recovered: worktrees whose running/ folder was already recovered.
	recovered map[string]bool
}

func newState() *state {
	return &state{
		owned:      map[string]*ownedRun{},
		wait:       map[string]string{},
		tries:      map[string]int{},
		skipLogged: map[string]skip{},
		recovered:  map[string]bool{},
	}
}

var st = newState()

// ownedRunningPlans maps the running/ plan path of every owned run to its
// session id. A running/ plan that is not in the map is an orphan (or
// another runner's).
func ownedRunningPlans() map[string]string {
	st.mu.Lock()
	defer st.mu.Unlock()
	out := make(map[string]string, len(st.owned))
	for id, run := range st.owned {
		out[run.planPath] = id
	}
	return out
}

// waitReason is the latest WAIT reason of a worktree, "" when none.
func waitReason(worktreeID string) string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.wait[worktreeID]
}
