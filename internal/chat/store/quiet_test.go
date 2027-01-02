package store

import (
	"os"
	"testing"

	"github.com/coollabsio/jean/internal/chat/model"
	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/projects"
)

// quietWorld is an orchestrator "orc" with the chat "chat", its children
// "child", "other" (linked worktrees) and "inner" (the orchestrator's own
// worktree), and the normal session "normal". Every last run ended at 100.
type quietWorld struct {
	data     *projects.ProjectsData
	sessions map[string]*model.SessionMetadata
}

func quietRun(status model.RunStatus, start, end uint64) []model.RunEntry {
	run := model.RunEntry{RunID: "r", UserMessageID: "u", UserMessage: "hi", StartedAt: start, Status: status}
	if end > 0 {
		run.EndedAt = &end
	}
	return []model.RunEntry{run}
}

func newQuietWorld() *quietWorld {
	w := &quietWorld{
		data: &projects.ProjectsData{
			Projects: []projects.Project{{ID: "orc", Name: "Lead", Orchestrator: true}, {ID: "app", Name: "App"}},
			Worktrees: []projects.Worktree{
				{ID: "w-orc", ProjectID: "orc", SessionType: projects.SessionBase},
				{ID: "w-child", ProjectID: "app", OrchestratorID: core.Ptr("orc")},
				{ID: "w-other", ProjectID: "app", OrchestratorID: core.Ptr("orc")},
				{ID: "w-normal", ProjectID: "app"},
			},
		},
		sessions: map[string]*model.SessionMetadata{},
	}
	for id, worktree := range map[string]string{
		"chat": "w-orc", "inner": "w-orc", "child": "w-child", "other": "w-other", "normal": "w-normal",
	} {
		m := model.NewSessionMetadata(id, worktree, id, 0)
		m.CreatedAt = 20
		m.Runs = quietRun(model.RunCompleted, 90, 100)
		w.sessions[id] = &m
	}
	w.sessions["chat"].CreatedAt = 10
	w.sessions["chat"].Runs = quietRun(model.RunCompleted, 50, 60)
	w.sessions["inner"].DelegatedBy = w.link("chat", false)
	return w
}

func (w *quietWorld) link(origin string, armed bool) *model.SessionDelegation {
	return &model.SessionDelegation{OriginSessionID: origin, OriginWorktreeID: w.sessions[origin].WorktreeID, Hop: 1, Armed: armed}
}

func (w *quietWorld) live(id string) {
	w.sessions[id].Runs = quietRun(model.RunRunning, 90, 0)
}

func (w *quietWorld) queue(id string) {
	w.sessions[id].QueuedMessages = []model.Value{model.Value(`{"id":"q","message":"next"}`)}
}

func (w *quietWorld) wait(id, kind string) {
	w.sessions[id].WaitingForInput, w.sessions[id].WaitingForInputType = true, &kind
}

// asked arms the link of a child that ended with a question at 100. The user
// closed the question; no run came after it.
func (w *quietWorld) asked(id string) {
	link := w.link("chat", true)
	link.CreatedAt = 80
	link.Outcome = &model.DelegationOutcome{Status: model.DelegationQuestion, EndedAt: 100, ReportedAt: core.Ptr(uint64(100))}
	w.sessions[id].DelegatedBy = link
}

func (w *quietWorld) wakeup(id string, fireAt uint64) {
	w.sessions[id].ScheduledWakeup = &model.ScheduledWakeup{FireAtUnix: fireAt, Prompt: "go on"}
}

func (w *quietWorld) reject(id string) { w.sessions[id].Runs[0].ProviderRejected = true }

func (w *quietWorld) save(t *testing.T) *core.Runtime {
	t.Helper()
	rt := newRuntime(t)
	for i := range w.data.Worktrees {
		worktree := &w.data.Worktrees[i]
		worktree.Path = t.TempDir()
		index := model.NewEmptyWorktreeIndex(worktree.ID)
		must(t, SaveEmptyIndex(rt, worktree.ID))
		for _, m := range w.sessions {
			if m.WorktreeID == worktree.ID {
				must(t, SaveMetadata(rt, m))
				index.Sessions = append(index.Sessions, m.ToIndexEntry())
			}
		}
		must(t, WithIndexMut(rt, worktree.ID, func(x *model.WorktreeIndex) error { *x = index; return nil }))
	}
	for i := range w.data.Projects {
		w.data.Projects[i].Path = t.TempDir()
	}
	must(t, projects.SaveProjectsData(rt, w.data))
	return rt
}

func archived() *uint64 { return core.Ptr(uint64(99)) }

func TestRunEndQuiet(t *testing.T) {
	for _, c := range []struct {
		name    string
		session string
		failed  bool
		quiet   bool
		setup   func(w *quietWorld)
	}{
		{"normal finish", "normal", false, false, func(w *quietWorld) {}},
		{"normal finish of an armed session", "normal", false, false, func(w *quietWorld) { w.sessions["normal"].DelegatedBy = w.link("chat", true) }},
		{"normal failure", "normal", true, false, func(w *quietWorld) { w.live("chat") }},

		// (a) a lead gets the result
		{"armed child", "child", false, true, func(w *quietWorld) { w.sessions["child"].DelegatedBy = w.link("chat", true) }},
		{"armed child in the orchestrator's worktree", "inner", false, true, func(w *quietWorld) { w.sessions["inner"].DelegatedBy.Armed = true }},
		{"armed child that failed", "child", true, true, func(w *quietWorld) { w.sessions["child"].DelegatedBy = w.link("chat", true) }},
		{"armed child, lead session archived", "child", false, false, func(w *quietWorld) {
			w.sessions["child"].DelegatedBy = w.link("chat", true)
			w.sessions["chat"].ArchivedAt = archived()
		}},
		{"armed child, lead worktree archived", "child", true, false, func(w *quietWorld) {
			w.sessions["child"].DelegatedBy = w.link("other", true)
			w.data.Worktrees[2].ArchivedAt = archived()
		}},
		{"armed child, lead gone", "child", true, false, func(w *quietWorld) {
			w.sessions["child"].DelegatedBy = &model.SessionDelegation{OriginSessionID: "gone", OriginWorktreeID: "w-orc", Hop: 1, Armed: true}
		}},

		// (b) a chat goes on
		{"idle orchestrator", "child", false, false, func(w *quietWorld) {}},
		{"running orchestrator", "child", false, true, func(w *quietWorld) { w.live("chat") }},
		{"resumable orchestrator", "child", false, true, func(w *quietWorld) { w.live("chat"); w.sessions["chat"].Runs[0].Status = model.RunResumable }},
		{"running orchestrator that waits", "child", false, false, func(w *quietWorld) { w.live("chat"); w.wait("chat", "question") }},
		{"queued message in the orchestrator", "child", false, true, func(w *quietWorld) { w.queue("chat") }},
		{"held queue in the orchestrator", "child", false, false, func(w *quietWorld) {
			w.queue("chat")
			w.reject("chat")
		}},
		{"running archived chat", "child", false, false, func(w *quietWorld) { w.live("chat"); w.sessions["chat"].ArchivedAt = archived() }},

		// (c) another child wakes the orchestrator
		{"another armed child without a run", "child", false, true, func(w *quietWorld) {
			w.sessions["other"].DelegatedBy = w.link("chat", true)
			w.sessions["other"].Runs = nil
		}},
		{"another armed child that waits", "child", false, false, func(w *quietWorld) {
			w.sessions["other"].DelegatedBy = w.link("chat", true)
			w.wait("other", "question")
		}},
		{"another running child without a link", "child", false, false, func(w *quietWorld) { w.live("other") }},

		// A link that stays armed after its question was closed gives no result
		{"another child with a closed question", "child", false, false, func(w *quietWorld) { w.asked("other") }},
		{"chat, child with a closed question", "chat", false, false, func(w *quietWorld) { w.asked("other") }},
		{"child fails, sibling with a closed question", "child", true, false, func(w *quietWorld) { w.asked("other") }},
		{"chat, child with an answered question runs", "chat", false, true, func(w *quietWorld) { w.asked("other"); w.live("other") }},
		{"child ends after its question was answered", "child", false, true, func(w *quietWorld) {
			w.asked("child")
			w.sessions["child"].Runs = quietRun(model.RunCompleted, 110, 120)
		}},
		{"chat, child armed again after a question", "chat", false, true, func(w *quietWorld) {
			w.asked("other")
			w.sessions["other"].DelegatedBy.CreatedAt = 110
		}},

		// A lead with a held queue gets the result, but does not act on it
		{"armed child, lead was rejected", "child", false, false, func(w *quietWorld) {
			w.sessions["child"].DelegatedBy = w.link("chat", true)
			w.reject("chat")
		}},
		{"armed child fails, lead was rejected", "child", true, false, func(w *quietWorld) {
			w.sessions["child"].DelegatedBy = w.link("chat", true)
			w.reject("chat")
		}},
		{"armed child, lead was stopped", "child", false, false, func(w *quietWorld) {
			w.sessions["child"].DelegatedBy = w.link("inner", true)
			w.sessions["inner"].DelegatedBy.Stopped = true
		}},
		{"another armed child, lead was rejected", "child", false, false, func(w *quietWorld) {
			w.sessions["other"].DelegatedBy = w.link("chat", true)
			w.reject("chat")
		}},

		// A scheduled wakeup starts the next run
		{"chat with a wakeup", "chat", false, true, func(w *quietWorld) { w.wakeup("chat", core.NowSecs()+600) }},
		{"chat failed with a wakeup", "chat", true, false, func(w *quietWorld) { w.wakeup("chat", core.NowSecs()+600) }},
		{"chat with a stale wakeup", "chat", false, false, func(w *quietWorld) { w.wakeup("chat", core.NowSecs()-600) }},
		{"chat, child with a wakeup", "chat", false, true, func(w *quietWorld) { w.wakeup("other", core.NowSecs()+600) }},
		{"chat, waiting child with a wakeup", "chat", false, false, func(w *quietWorld) {
			w.wakeup("other", core.NowSecs()+600)
			w.wait("other", "question")
		}},
		{"orchestrator with a wakeup", "child", false, true, func(w *quietWorld) { w.wakeup("chat", core.NowSecs()+600) }},
		{"orchestrator with a stale wakeup", "child", false, false, func(w *quietWorld) { w.wakeup("chat", core.NowSecs()-600) }},
		{"rejected orchestrator with a wakeup", "child", false, false, func(w *quietWorld) {
			w.wakeup("chat", core.NowSecs()+600)
			w.reject("chat")
		}},
		{"child fails, orchestrator with a wakeup", "child", true, false, func(w *quietWorld) { w.wakeup("chat", core.NowSecs()+600) }},
		{"normal finish with a wakeup", "normal", false, false, func(w *quietWorld) { w.wakeup("normal", core.NowSecs()+600) }},

		// Failures without a lead
		{"failure while the orchestrator runs", "child", true, false, func(w *quietWorld) { w.live("chat") }},
		{"former child fails", "child", true, false, func(w *quietWorld) { w.sessions["child"].DelegatedBy = w.link("chat", false) }},
		{"recovered crash sent as done", "child", false, false, func(w *quietWorld) { w.live("chat"); w.sessions["child"].Runs[0].Status = model.RunCrashed }},
		{"provider rejection sent as done", "child", false, false, func(w *quietWorld) { w.live("chat"); w.sessions["child"].Runs[0].ProviderRejected = true }},

		// The child itself
		{"child with a question", "child", false, false, func(w *quietWorld) {
			w.sessions["child"].DelegatedBy = w.link("chat", true)
			w.wait("child", "question")
		}},
		{"child with an approval", "child", false, false, func(w *quietWorld) {
			w.sessions["child"].DelegatedBy = w.link("chat", true)
			w.sessions["child"].PendingPermissionDenials = []model.PermissionDenial{{ToolName: "Bash", ToolUseID: "t"}}
		}},
		{"orchestrator removed", "child", false, false, func(w *quietWorld) {
			w.sessions["child"].DelegatedBy = w.link("chat", true)
			w.data.Projects, w.data.Worktrees = w.data.Projects[1:], w.data.Worktrees[1:]
			delete(w.sessions, "chat")
			delete(w.sessions, "inner")
		}},

		// Orchestrator chat
		{"chat, nothing works", "chat", false, false, func(w *quietWorld) {}},
		{"chat, queue child works", "chat", false, true, func(w *quietWorld) { w.live("other") }},
		{"chat, armed child without a run", "chat", false, true, func(w *quietWorld) { w.sessions["other"].DelegatedBy = w.link("chat", true) }},
		{"chat, working child waits", "chat", false, false, func(w *quietWorld) { w.live("other"); w.wait("other", "question") }},
		{"chat, working child archived", "chat", false, false, func(w *quietWorld) { w.live("other"); w.sessions["other"].ArchivedAt = archived() }},
		{"chat, worktree of the working child archived", "chat", false, false, func(w *quietWorld) { w.live("other"); w.data.Worktrees[2].ArchivedAt = archived() }},
		{"chat with a queued message", "chat", false, true, func(w *quietWorld) { w.queue("chat") }},
		{"chat failed while a child works", "chat", true, false, func(w *quietWorld) { w.live("other") }},
		{"chat with a question while a child works", "chat", false, false, func(w *quietWorld) { w.live("other"); w.wait("chat", "question") }},
		// A message of a child sets the link of the chat, but makes it no child.
		{"child messaged the chat first", "chat", false, false, func(w *quietWorld) { w.sessions["chat"].DelegatedBy = w.link("inner", true) }},
		{"child finishes after it messaged the chat", "inner", false, true, func(w *quietWorld) {
			w.sessions["chat"].DelegatedBy = w.link("inner", true)
			w.live("chat")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newQuietWorld()
			c.setup(w)
			if got := RunEndQuiet(w.save(t), c.session, c.failed); got != c.quiet {
				t.Errorf("quiet = %v, want %v", got, c.quiet)
			}
		})
	}
}

func TestRunEndQuietNotifiesOnAReadError(t *testing.T) {
	for _, broken := range []string{"child", "chat"} {
		w := newQuietWorld()
		w.sessions["child"].DelegatedBy = w.link("chat", true)
		rt := w.save(t)
		path, err := MetadataPath(rt, broken)
		must(t, err)
		must(t, os.WriteFile(path, []byte("{"), 0o644))
		if RunEndQuiet(rt, "child", false) {
			t.Errorf("quiet with unreadable metadata of %s", broken)
		}
	}
	if RunEndQuiet(newRuntime(t), "unknown", false) {
		t.Error("unknown session is quiet")
	}
}

func TestUnreadChildrenHides(t *testing.T) {
	outcome := func(w *quietWorld, status model.DelegationStatus, endedAt uint64) {
		link := w.link("chat", false)
		link.Outcome = &model.DelegationOutcome{Status: status, EndedAt: endedAt, ReportedAt: core.Ptr(endedAt)}
		w.sessions["child"].DelegatedBy = link
	}
	for _, c := range []struct {
		name    string
		session string
		hidden  bool
		setup   func(w *quietWorld)
	}{
		{"normal session", "normal", false, func(w *quietWorld) { w.live("chat") }},
		{"orchestrator chat", "chat", false, func(w *quietWorld) { w.live("other") }},
		{"queue child, idle orchestrator", "child", false, func(w *quietWorld) {}},
		{"queue child, orchestrator ran later", "child", true, func(w *quietWorld) { w.sessions["chat"].Runs = quietRun(model.RunCompleted, 110, 120) }},
		{"queue child, orchestrator runs", "child", true, func(w *quietWorld) { w.live("chat") }},
		{"queue child, another child wakes it", "child", true, func(w *quietWorld) { w.sessions["other"].DelegatedBy = w.link("chat", true) }},
		{"waiting child, orchestrator runs", "child", false, func(w *quietWorld) { w.live("chat"); w.wait("child", "plan") }},
		{"running child", "child", true, func(w *quietWorld) { w.live("child") }},
		{"lead will get the result", "child", true, func(w *quietWorld) { w.sessions["child"].DelegatedBy = w.link("chat", true) }},
		{"lead got the result", "child", true, func(w *quietWorld) { outcome(w, model.DelegationDone, 100) }},
		{"lead got an older result", "child", false, func(w *quietWorld) { outcome(w, model.DelegationDone, 99) }},
		{"lead got a question", "child", false, func(w *quietWorld) { outcome(w, model.DelegationQuestion, 100) }},
		{"lead archived", "child", false, func(w *quietWorld) {
			outcome(w, model.DelegationDone, 100)
			w.sessions["chat"].ArchivedAt = archived()
		}},
		{"lead got the failure", "child", true, func(w *quietWorld) {
			outcome(w, model.DelegationFailed, 100)
			w.sessions["child"].Runs[0].Status = model.RunCrashed
		}},
		{"closed question", "child", false, func(w *quietWorld) { w.asked("child") }},
		{"lead will get the result, but was rejected", "child", false, func(w *quietWorld) {
			w.sessions["child"].DelegatedBy = w.link("chat", true)
			w.reject("chat")
		}},
		{"lead got the result, but was rejected before", "child", false, func(w *quietWorld) {
			outcome(w, model.DelegationDone, 100)
			w.reject("chat")
		}},
		{"lead got the result and was rejected after a later run", "child", true, func(w *quietWorld) {
			outcome(w, model.DelegationDone, 100)
			w.sessions["chat"].Runs = append(quietRun(model.RunCompleted, 110, 120), quietRun(model.RunCancelled, 130, 130)...)
			w.sessions["chat"].Runs[1].ProviderRejected = true
		}},
		{"queue child, orchestrator with a wakeup", "child", true, func(w *quietWorld) { w.wakeup("chat", core.NowSecs()+600) }},
		{"old failed outcome before a new crash", "child", false, func(w *quietWorld) {
			outcome(w, model.DelegationFailed, 80)
			w.sessions["child"].Runs[0].Status = model.RunCrashed
		}},
		{"failure without a lead, orchestrator runs", "child", false, func(w *quietWorld) {
			w.live("chat")
			w.sessions["child"].Runs[0].Status = model.RunCrashed
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newQuietWorld()
			c.setup(w)
			rt := w.save(t)
			data, err := projects.LoadProjectsData(rt)
			must(t, err)
			worktree := data.FindWorktree(w.sessions[c.session].WorktreeID)
			if got := NewUnreadChildren(rt, data).Hides(worktree, c.session); got != c.hidden {
				t.Errorf("hidden = %v, want %v", got, c.hidden)
			}
		})
	}
}
