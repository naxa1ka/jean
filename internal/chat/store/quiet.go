package store

import (
	"log"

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
		if queueContinues(m) {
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

// leadGetsResult reports whether the end of the current run goes to a lead.
// DelegatedBy alone is not enough: it stays after the result was delivered.
func leadGetsResult(rt *core.Runtime, data *projects.ProjectsData, m *model.SessionMetadata) (bool, error) {
	if m.DelegatedBy == nil || !m.DelegatedBy.Armed {
		return false, nil
	}
	lead, _, err := ReachableLead(rt, data, m.DelegatedBy.OriginSessionID)
	return lead != nil, err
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
	return lead != nil, err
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

// queueContinues reports whether a queued prompt starts the next turn by
// itself: the queue drain does not hold it until the user acts.
func queueContinues(m *model.SessionMetadata) bool {
	run := latestRun(m)
	held := m.WaitingForInput || (run != nil && run.ProviderRejected) || (m.DelegatedBy != nil && m.DelegatedBy.Stopped)
	return len(m.QueuedMessages) > 0 && !held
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
// a moment before the run starts. Plan queue children have no link.
func (f *family) childWorks() bool {
	for _, m := range f.children {
		if !WaitsForUser(m) && (lastRunLive(m) || (m.DelegatedBy != nil && m.DelegatedBy.Armed)) {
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
		if (lastRunLive(m) && !WaitsForUser(m)) || queueContinues(m) {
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
		if run := latestRun(m); run != nil && run.StartedAt >= at {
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
