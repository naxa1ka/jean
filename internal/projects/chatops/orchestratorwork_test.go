package chatops

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/coollabsio/jean/internal/chat/model"
	"github.com/coollabsio/jean/internal/chat/store"
	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/platform"
	"github.com/coollabsio/jean/internal/projects"
)

func TestGetOrchestratorWork(t *testing.T) {
	p := newCWProject(t, false)
	o, other := orcCreate(p.h), orcCreate(p.h)
	data := p.h.load()
	own := data.FindBaseSession(o.ID).ID
	add := func(id string, edit func(*projects.Worktree)) {
		w := projects.Worktree{ID: id, ProjectID: "p1", Name: id, Path: t.TempDir(), SessionType: projects.SessionWorktree}
		if edit != nil {
			edit(&w)
		}
		data.AddWorktree(w)
		lcAddSession(t, p.h.rt, id, "in "+id, 50, nil)
	}
	linkedTo := func(id string) func(*projects.Worktree) {
		return func(w *projects.Worktree) { w.OrchestratorID = core.Ptr(id) }
	}
	archived := func(w *projects.Worktree) { w.OrchestratorID, w.ArchivedAt = core.Ptr(o.ID), core.Ptr(uint64(1)) }
	add("linked", linkedTo(o.ID))
	add("foreign", linkedTo(other.ID))
	add("named", nil)
	add("unnamed", nil)
	add("archived-named", archived)
	add("archived", archived)
	p.h.save(data)

	// Own chats: the lead got a message from its child, which does not make it one.
	lead := lcAddSession(t, p.h.rt, own, "Lead", 60, nil)
	child := lcAddSession(t, p.h.rt, own, "Child", 70, nil)
	lcAddSession(t, p.h.rt, own, "Deleted child", 70, core.Ptr(uint64(1)))
	for id, edit := range map[string]func(*model.SessionMetadata){
		lead: func(m *model.SessionMetadata) {
			m.CreatedAt, m.DelegatedBy = 10, &model.SessionDelegation{OriginSessionID: child, OriginWorktreeID: own}
		},
		child: func(m *model.SessionMetadata) {
			m.CreatedAt, m.DelegatedBy = 20, &model.SessionDelegation{OriginSessionID: lead, OriginWorktreeID: own}
		},
	} {
		if err := store.WithExistingMetadataMut(p.h.rt, id, edit); err != nil {
			t.Fatal(err)
		}
	}
	// The agent writes the file directly; the command checks it on read.
	work := `{"version":1,"items":[
		{"name":"A","project":"p","state":"running","worktreeId":"named"},
		{"name":"B","project":"p","state":"done","worktreeId":"archived-named"},
		{"name":"C","project":"p","state":"done","worktreeId":"deleted"},
		{"name":"bad","project":"p","state":"nope"}]}`
	if err := os.WriteFile(filepath.Join(o.Path, "work.json"), []byte(work), 0o644); err != nil {
		t.Fatal(err)
	}

	got := decode[OrchestratorWork](t, p.h.mustCall("get_orchestrator_work", `{"projectId":"`+o.ID+`"}`))
	if len(got.Items) != 3 || got.Items[2].WorktreeID != "deleted" {
		t.Errorf("items %+v", got.Items)
	}
	sessions := map[string][]string{}
	for _, w := range got.Worktrees {
		names := []string{}
		for _, s := range w.Sessions {
			names = append(names, s.Name)
			if len(s.Messages) != 0 {
				t.Errorf("%s has messages", s.Name)
			}
		}
		sessions[w.Worktree.ID] = names
		if want := p.h.load().FindProject(w.Worktree.ProjectID).Name; w.ProjectName != want {
			t.Errorf("%s: project name %q, want %q", w.Worktree.ID, w.ProjectName, want)
		}
	}
	if want := map[string][]string{
		own: {"Child"}, "linked": {"in linked"}, "named": {"in named"}, "archived-named": {},
	}; !reflect.DeepEqual(sessions, want) {
		t.Errorf("worktrees %v, want %v", sessions, want)
	}

	for id, want := range map[string]string{"p1": "Project is not an orchestrator.", "zz": "Project not found: zz"} {
		if _, err := p.h.call("get_orchestrator_work", `{"projectId":"`+id+`"}`); err == nil || err.Error() != want {
			t.Errorf("%s: %v", id, err)
		}
	}
	p.h.mustCall("remove_orchestrator", `{"projectId":"`+o.ID+`"}`)
	if platform.Exists(o.Path) {
		t.Error("the work file is still there")
	}
}
