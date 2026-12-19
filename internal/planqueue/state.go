package planqueue

import "sync"

// queueMu serializes runner ticks and queue mutations, so a command does not
// move files while a tick picks, claims or finishes a plan (fork TICK_LOCK).
var queueMu sync.Mutex

// ownedRun is one plan run that this runner started and owns.
type ownedRun struct {
	worktreeID   string
	worktreePath string
	plansDir     string
	planPath     string
}

// state is the in-memory runner state that the commands read.
type state struct {
	mu sync.Mutex
	// owned: session id → run.
	owned map[string]*ownedRun
	// wait: worktree id → latest WAIT reason (pending plans exist, none is ready).
	wait map[string]string
}

func newState() *state {
	return &state{owned: map[string]*ownedRun{}, wait: map[string]string{}}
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
