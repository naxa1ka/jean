package chatops

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/coollabsio/jean/internal/chat/store"
	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/platform"
	"github.com/coollabsio/jean/internal/projects"
)

func orcCreate(h *harness) projects.Project {
	h.t.Helper()
	return decode[projects.Project](h.t, h.mustCall("create_orchestrator", `{"name":"Lead"}`))
}

func TestRemoveOrchestratorKeepsLinkedWorktrees(t *testing.T) {
	for _, command := range []string{"remove_orchestrator", "remove_project"} {
		t.Run(command, func(t *testing.T) {
			poolNoSchedule(t)
			p := newCWProject(t, false)
			o, other := orcCreate(p.h), orcCreate(p.h)
			writeFile(t, filepath.Join(o.Path, "notes.md"), "x")
			linked, foreign := t.TempDir(), t.TempDir()
			data := p.h.load()
			base := data.FindBaseSession(o.ID)
			sessionDir := lcSessionDir(t, p.h.rt, lcAddSession(t, p.h.rt, base.ID, "Plan", 300, nil))
			// The orchestrator went on after the first child, not after the second.
			handled := lcAddSession(t, p.h.rt, "w1", "Handled", 200, nil)
			unhandled := lcAddSession(t, p.h.rt, "w1", "Unhandled", 400, nil)
			baseID := base.ID
			data.AddWorktree(projects.Worktree{ID: "w1", ProjectID: "p1", Name: "w1", Path: linked, SessionType: projects.SessionWorktree, OrchestratorID: core.Ptr(o.ID)})
			data.AddWorktree(projects.Worktree{ID: "w2", ProjectID: "p1", Name: "w2", Path: foreign, SessionType: projects.SessionWorktree, OrchestratorID: core.Ptr(other.ID)})
			p.h.save(data)

			p.h.mustCall(command, `{"projectId":"`+o.ID+`"}`)

			data = p.h.load()
			if data.FindProject(o.ID) != nil || data.FindWorktree(baseID) != nil || platform.Exists(o.Path) || platform.Exists(sessionDir) {
				t.Fatal("the orchestrator, its folder or its sessions are still there")
			}
			if w := data.FindWorktree("w1"); w == nil || w.OrchestratorID != nil || !platform.Exists(linked) {
				t.Fatalf("linked worktree %+v", w)
			}
			if w := data.FindWorktree("w2"); w == nil || deref(w.OrchestratorID) != other.ID || !platform.Exists(other.Path) {
				t.Fatalf("worktree of another orchestrator %+v", w)
			}
			for id, want := range map[string]bool{handled: true, unhandled: false} {
				m, err := store.LoadMetadata(p.h.rt, id)
				if err != nil || m == nil || (m.LastOpenedAt != nil) != want {
					t.Errorf("session %s: opened want %v, metadata %+v, %v", id, want, m, err)
				}
			}
			if ev := p.h.eventsSnapshot(); !slices.Contains(ev, `cache:invalidate {"keys":["projects","recent-worktrees","unread-sessions"]}`) {
				t.Fatalf("events %v", ev)
			}
		})
	}
}

func TestCreatingEventNamesTheOrchestrator(t *testing.T) {
	for _, command := range []string{"create_worktree", "create_worktree_from_existing_branch"} {
		t.Run(command, func(t *testing.T) {
			p := newCWProject(t, true)
			o := orcCreate(p.h)
			gitT(t, p.repo, "branch", "child")
			p.h.mustCall(command, `{"projectId":"p1","customName":"kid","branchName":"child","orchestratorId":"`+o.ID+`"}`)
			creating := decode[projects.WorktreeCreatingEvent](t, p.h.waitEvent("worktree:creating"))
			if deref(creating.OrchestratorID) != o.ID {
				t.Errorf("creating = %+v", creating)
			}
			p.created()
		})
	}
}

func TestRemoveOrchestratorRefusesOtherProjects(t *testing.T) {
	p := newCWProject(t, false)
	if _, err := p.h.call("remove_orchestrator", `{"projectId":"p1"}`); err == nil || err.Error() != "Project is not an orchestrator." {
		t.Fatal(err)
	}
	if _, err := p.h.call("remove_orchestrator", `{"projectId":"zz"}`); err == nil || err.Error() != "Project not found: zz" {
		t.Fatal(err)
	}
	if p.h.load().FindProject("p1") == nil || !platform.Exists(p.repo) {
		t.Fatal("project removed")
	}
}

func TestOrchestratorIsNoGitTarget(t *testing.T) {
	p := newCWProject(t, false)
	o := orcCreate(p.h)
	base := p.h.load().FindBaseSession(o.ID)
	sessionID := lcAddSession(t, p.h.rt, base.ID, "Plan", 0, nil)
	for command, args := range map[string]string{
		"create_worktree":                      `{"projectId":"` + o.ID + `"}`,
		"create_worktree_from_existing_branch": `{"projectId":"` + o.ID + `","branchName":"main"}`,
		"checkout_pr":                          `{"projectId":"` + o.ID + `","prNumber":1}`,
		"fork_session_to_worktree":             `{"sourceWorktreeId":"` + base.ID + `","sourceSessionId":"` + sessionID + `"}`,
	} {
		if _, err := p.h.call(command, args); err == nil || err.Error() != "Lead is an orchestrator, not a git project" {
			t.Errorf("%s: %v", command, err)
		}
	}
	// start_prompt_on_models creates its worktrees directly, not by command.
	out, err := p.h.call("start_prompt_on_models", `{"projectId":"`+o.ID+`","prompt":"x","targets":[{"backend":"claude","model":"claude-opus-5-6"}]}`)
	if err == nil || !strings.Contains(err.Error(), "is an orchestrator") {
		t.Errorf("start_prompt_on_models: %s %v", out, err)
	}
	if n := len(p.h.load().WorktreesForProject(o.ID)); n != 1 {
		t.Errorf("%d worktrees", n)
	}
}

func TestCreateWorktreeCommandsLinkTheOrchestrator(t *testing.T) {
	check := func(t *testing.T, p *cwProject, o projects.Project, pending projects.Worktree) {
		t.Helper()
		if w := p.created(); w.ID != pending.ID || deref(w.OrchestratorID) != o.ID || deref(pending.OrchestratorID) != o.ID {
			t.Fatalf("pending %+v created %+v", pending, w)
		}
		if w := p.stored(pending.ID); deref(w.OrchestratorID) != o.ID {
			t.Fatalf("stored %+v", w)
		}
	}
	t.Run("create_worktree", func(t *testing.T) {
		p := newCWProject(t, false)
		o := orcCreate(p.h)
		check(t, p, o, p.create(map[string]any{"customName": "a", "orchestratorId": o.ID}))
	})
	t.Run("from the worktree pool", func(t *testing.T) {
		p, entry, _ := poolFilledProject(t, "")
		o := orcCreate(p.h)
		pending := p.create(map[string]any{"customName": "a", "orchestratorId": o.ID})
		check(t, p, o, pending)
		if p.stored(pending.ID).Path != entry.Path {
			t.Fatal("the pool entry was not used")
		}
	})
	t.Run("existing branch", func(t *testing.T) {
		p := newCWProject(t, false)
		o := orcCreate(p.h)
		gitT(t, p.repo, "branch", "feat")
		check(t, p, o, exCreate(p, map[string]any{"branchName": "feat", "orchestratorId": o.ID}))
	})
	t.Run("empty is no link", func(t *testing.T) {
		p := newCWProject(t, false)
		pending := p.create(map[string]any{"customName": "a", "orchestratorId": ""})
		if p.created(); p.stored(pending.ID).OrchestratorID != nil {
			t.Fatal("linked")
		}
	})
	t.Run("unknown id", func(t *testing.T) {
		p := newCWProject(t, false)
		for _, id := range []string{"gone", "p1"} {
			for command, args := range map[string]string{
				"create_worktree":                      `{"projectId":"p1","orchestratorId":"` + id + `"}`,
				"create_worktree_from_existing_branch": `{"projectId":"p1","branchName":"main","orchestratorId":"` + id + `"}`,
			} {
				if _, err := p.h.call(command, args); err == nil || err.Error() != "Orchestrator not found: "+id {
					t.Errorf("%s %s: %v", command, id, err)
				}
			}
		}
	})
}

func TestForkKeepsTheOrchestratorLink(t *testing.T) {
	f := newFKFixture(t)
	o := orcCreate(f.h)
	data := f.h.load()
	data.FindWorktree("wt1").OrchestratorID = core.Ptr(o.ID)
	f.h.save(data)
	resp, err := f.fork()
	if err != nil {
		t.Fatal(err)
	}
	if w := f.h.load().FindWorktree(resp.Worktree.ID); deref(w.OrchestratorID) != o.ID {
		t.Fatalf("%+v", w)
	}
}
