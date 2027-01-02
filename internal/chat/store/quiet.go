package store

import (
	"log"
	"slices"

	"github.com/coollabsio/jean/internal/chat/model"
	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/projects"
)

// Quiet notifications. A child of an orchestrator disturbs the user only when
// the user must act, or when nobody else handles the end of its run. See
// docs/developer/notifications.md.

// RunEndQuiet reports whether the end of the session's run needs no
// notification. Call it while the run ends, before the delegation link is
// disarmed. failed: the event is chat:error; a run that is recorded as failed
// counts as failed for chat:done too. On a read error the user is notified.
//
// It takes metadata locks: never call it inside a With*MetadataMut callback.
func RunEndQuiet(rt *core.Runtime, sessionID string, failed bool) bool {
	quiet, err := runEndQuiet(rt, sessionID, failed)
	if err != nil {
		log.Printf("[Quiet] session %s: %v", sessionID, err)
		return false
	}
	return quiet
}

func runEndQuiet(rt *core.Runtime, sessionID string, failed bool) (bool, error) {
	m, err := LoadMetadata(rt, sessionID)
	if err != nil || m == nil || WaitsForUser(m) {
		return false, err
	}
	data, err := projects.LoadProjectsData(rt)
	if err != nil {
		return false, err
	}
	failed = failed || lastRunFailed(m)
	orchestrator := OrchestratorOfChild(rt, data, m)
	if orchestrator == nil { // a normal session or a chat of an orchestrator
		project := data.ProjectForWorktree(m.WorktreeID)
		if failed || project == nil || !project.Orchestrator {
			return false, nil
		}
		if startsItself(m) {
			return true, nil
		}
		f, err := loadFamily(rt, data, project.ID)
		return err == nil && f.childWorks(), err
	}
	if gets, err := leadGetsResult(rt, data, m); err != nil || gets || failed {
		return gets, err
	}
	f, err := loadFamily(rt, data, orchestrator.ID)
	if err != nil {
		return false, err
	}
	return f.continues(rt, data, m.ID)
}

// WaitsForUser reports a question, a plan or an approval that is open.
func WaitsForUser(m *model.SessionMetadata) bool {
	return m.WaitingForInput || m.HasPendingPlanWaiting() || m.HasPendingApproval()
}

// ReachableLead loads the lead of a delegation link and its worktree. Both are
// nil when the lead cannot get a message: the session or its worktree is gone
// or archived.
func ReachableLead(rt *core.Runtime, data *projects.ProjectsData, leadID string) (*model.SessionMetadata, *projects.Worktree, error) {
	lead, err := LoadMetadata(rt, leadID)
	if err != nil || lead == nil || lead.ArchivedAt != nil {
		return nil, nil, err
	}
	// The lead may have moved worktrees since it sent the work.
	worktree := data.FindWorktree(lead.WorktreeID)
	if worktree == nil || worktree.ArchivedAt != nil {
		return nil, nil, nil
	}
	return lead, worktree, nil
}

// LinkOpen reports whether the session's delegation link will still give its
// lead a result. A child that ends with a question or a plan keeps its link
// armed for the run after the answer. The user can close that wait without such
// a run (skip the question, carry out the plan in another session): then the
// link stays armed, but nothing comes. Callers check separately whether the
// session waits for the user now.
func LinkOpen(m *model.SessionMetadata) bool {
	link := m.DelegatedBy
	if link == nil || !link.Armed {
		return false
	}
	asked := link.Outcome
	// Arm keeps the older outcome of the same lead: that one is not of this work.
	if asked == nil || !asked.Status.NeedsUser() || asked.EndedAt < link.CreatedAt {
		return true
	}
	run := latestRun(m)
	return run != nil && (lastRunLive(m) || runEnd(run) > asked.EndedAt)
}

// leadGetsResult reports whether the end of the current run goes to a lead that
// acts on it. DelegatedBy alone is not enough: it stays after the result was
// delivered. A lead with a held queue keeps the result without a turn.
func leadGetsResult(rt *core.Runtime, data *projects.ProjectsData, m *model.SessionMetadata) (bool, error) {
	if !LinkOpen(m) {
		return false, nil
	}
	lead, _, err := ReachableLead(rt, data, m.DelegatedBy.OriginSessionID)
	return lead != nil && QueueHoldReason(lead) == "", err
}

// leadGotResult reports whether the outcome on the link is the one of the last
// run and went to a lead. ReportedAt proves nothing: it is set before the lead
// is checked.
func leadGotResult(rt *core.Runtime, data *projects.ProjectsData, m *model.SessionMetadata) (bool, error) {
	link, run := m.DelegatedBy, latestRun(m)
	if link == nil || link.Outcome == nil || run == nil || link.Outcome.EndedAt < runEnd(run) {
		return false, nil
	}
	status := link.Outcome.Status
	if status.NeedsUser() || (lastRunFailed(m) && status != model.DelegationFailed) {
		return false, nil
	}
	lead, _, err := ReachableLead(rt, data, link.OriginSessionID)
	if err != nil || lead == nil {
		return false, err
	}
	// A queue that is held now can be held since a later turn.
	return QueueHoldReason(lead) == "" || ranSince(lead, link.Outcome.EndedAt), nil
}

func latestRun(m *model.SessionMetadata) *model.RunEntry {
	if len(m.Runs) == 0 {
		return nil
	}
	return &m.Runs[len(m.Runs)-1]
}

func runEnd(run *model.RunEntry) uint64 {
	if run.EndedAt != nil {
		return *run.EndedAt
	}
	return run.StartedAt
}

func lastRunFailed(m *model.SessionMetadata) bool {
	run := latestRun(m)
	return run != nil && (run.Status == model.RunCrashed || run.ProviderRejected)
}

func lastRunLive(m *model.SessionMetadata) bool {
	run := latestRun(m)
	return run != nil && (run.Status == model.RunRunning || run.Status == model.RunResumable)
}

// QueueHoldReason is why the session's queued prompts wait for an explicit user
// action; "" when they do not. After a provider rejection (usage limit, auth,
// API error) the next prompt would hit the same wall.
func QueueHoldReason(m *model.SessionMetadata) string {
	switch run := latestRun(m); {
	case run != nil && run.ProviderRejected:
		return "provider_rejected"
	case m.DelegatedBy != nil && m.DelegatedBy.Stopped:
		return "stopped_with_lead"
	}
	return ""
}

// wakeupGrace is how long after its time a wakeup still counts. The background
// loop fires one within 10 seconds and clears it; if the clear fails, the saved
// one is stale.
const wakeupGrace = 60

// wakesUp reports whether a scheduled wakeup starts the next turn. It goes
// through the queue, so a held queue stops it too.
func wakesUp(m *model.SessionMetadata) bool {
	wakeup := m.ScheduledWakeup
	return wakeup != nil && wakeup.FireAtUnix+wakeupGrace >= core.NowSecs() && !WaitsForUser(m) && QueueHoldReason(m) == ""
}

// startsItself reports whether the next turn of the session starts without the
// user: from a queued prompt or a wakeup.
func startsItself(m *model.SessionMetadata) bool {
	return wakesUp(m) || (len(m.QueuedMessages) > 0 && !m.WaitingForInput && QueueHoldReason(m) == "")
}

// ranSince reports whether the session started a run at or after the given
// time. A run that the provider rejected did nothing.
func ranSince(m *model.SessionMetadata, at uint64) bool {
	return slices.ContainsFunc(m.Runs, func(run model.RunEntry) bool {
		return run.StartedAt >= at && !run.ProviderRejected
	})
}

// family is every open session of one orchestrator in an open worktree.
type family struct {
	chats, children []*model.SessionMetadata
}

func loadFamily(rt *core.Runtime, data *projects.ProjectsData, orchestratorID string) (*family, error) {
	f := &family{}
	for i := range data.Worktrees {
		worktree := &data.Worktrees[i]
		linked := data.OrchestratorFor(worktree)
		if worktree.ArchivedAt != nil || (worktree.ProjectID != orchestratorID && (linked == nil || linked.ID != orchestratorID)) {
			continue
		}
		index, err := LoadIndex(rt, worktree.ID)
		if err != nil {
			return nil, err
		}
		for _, entry := range index.Sessions {
			if entry.ArchivedAt != nil {
				continue
			}
			m, err := LoadMetadata(rt, entry.ID)
			if err != nil {
				return nil, err
			}
			if m == nil || m.ArchivedAt != nil {
				continue
			}
			if OrchestratorOfChild(rt, data, m) != nil {
				f.children = append(f.children, m)
			} else {
				f.chats = append(f.chats, m)
			}
		}
	}
	return f, nil
}

// childWorks reports whether a child runs or is about to: a send arms the link
// a moment before the run starts, and a wakeup starts the next run. Plan queue
// children have no link.
func (f *family) childWorks() bool {
	for _, m := range f.children {
		if !WaitsForUser(m) && (lastRunLive(m) || LinkOpen(m) || wakesUp(m)) {
			return true
		}
	}
	return false
}

// continues reports whether the orchestrator goes on by itself after child
// childID ended: one of its chats works, or the result of another child will
// wake it.
func (f *family) continues(rt *core.Runtime, data *projects.ProjectsData, childID string) (bool, error) {
	for _, m := range f.chats {
		if (lastRunLive(m) && !WaitsForUser(m)) || startsItself(m) {
			return true, nil
		}
	}
	for _, m := range f.children {
		if m.ID == childID || WaitsForUser(m) {
			continue
		}
		if gets, err := leadGetsResult(rt, data, m); err != nil || gets {
			return gets, err
		}
	}
	return false, nil
}

// chatRanSince reports whether a chat of the orchestrator started a run at or
// after the given time.
func (f *family) chatRanSince(at uint64) bool {
	for _, m := range f.chats {
		if ranSince(m, at) {
			return true
		}
	}
	return false
}

// UnreadChildren decides for the unread bell which children need the user. It
// loads each orchestrator at most once: make one per request.
type UnreadChildren struct {
	rt       *core.Runtime
	data     *projects.ProjectsData
	families map[string]*family
}

// NewUnreadChildren returns the rule for one read of the unread sessions.
func NewUnreadChildren(rt *core.Runtime, data *projects.ProjectsData) *UnreadChildren {
	return &UnreadChildren{rt: rt, data: data, families: map[string]*family{}}
}

// Hides reports whether the bell leaves out an unread session: a child that
// does not wait for the user and whose end somebody else handled. Orchestrator
// chats and normal sessions are never hidden.
func (u *UnreadChildren) Hides(worktree *projects.Worktree, sessionID string) bool {
	project := u.data.FindProject(worktree.ProjectID)
	if u.data.OrchestratorFor(worktree) == nil && (project == nil || !project.Orchestrator) {
		return false
	}
	hidden, err := u.hides(sessionID)
	if err != nil {
		log.Printf("[Quiet] unread session %s: %v", sessionID, err)
		return false
	}
	return hidden
}

func (u *UnreadChildren) hides(sessionID string) (bool, error) {
	m, err := LoadMetadata(u.rt, sessionID)
	if err != nil || m == nil {
		return false, err
	}
	orchestrator := OrchestratorOfChild(u.rt, u.data, m)
	if orchestrator == nil || WaitsForUser(m) {
		return false, nil
	}
	run := latestRun(m)
	if run == nil || lastRunLive(m) {
		return true, nil // nothing ended
	}
	for _, handled := range []func(*core.Runtime, *projects.ProjectsData, *model.SessionMetadata) (bool, error){leadGetsResult, leadGotResult} {
		if ok, err := handled(u.rt, u.data, m); err != nil || ok {
			return ok, err
		}
	}
	if lastRunFailed(m) {
		return false, nil
	}
	f := u.families[orchestrator.ID]
	if f == nil {
		if f, err = loadFamily(u.rt, u.data, orchestrator.ID); err != nil {
			return false, err
		}
		u.families[orchestrator.ID] = f
	}
	if f.chatRanSince(runEnd(run)) {
		return true, nil
	}
	return f.continues(u.rt, u.data, m.ID)
}
