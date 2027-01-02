package projects

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/platform"
)

func orcCreate(t *testing.T, h *harness, name string) Project {
	t.Helper()
	var p Project
	if err := json.Unmarshal([]byte(h.mustCall("create_orchestrator", argsJSON(t, map[string]string{"name": name}))), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCreateOrchestrator(t *testing.T) {
	h := newHarness(t)
	var hooked []string
	InitServerSession = func(_ context.Context, _ *core.Runtime, worktreeID, worktreePath string) error {
		hooked = append(hooked, worktreeID, worktreePath)
		return nil
	}
	t.Cleanup(func() { InitServerSession = nil })

	p := orcCreate(t, h, "  Release 2  ")
	if !p.Orchestrator || p.Name != "Release 2" || p.DefaultBranch != "orchestrator" || p.Server != nil ||
		p.Path != filepath.Join(h.rt.DataDir, "orchestrators", p.ID) || !platform.Exists(p.Path) {
		t.Fatalf("%+v", p)
	}
	worktrees := h.load().WorktreesForProject(p.ID)
	if len(worktrees) != 1 || worktrees[0].SessionType != SessionBase || worktrees[0].OrchestratorID != nil ||
		!reflect.DeepEqual(hooked, []string{worktrees[0].ID, p.Path}) {
		t.Fatalf("worktrees %+v hooked %v", worktrees, hooked)
	}
	if ev := h.takeEvents(); !slices.Contains(ev, projectsInvalidated) {
		t.Fatalf("events %v", ev)
	}
	if !IsScratchWorktree(h.rt, worktrees[0].ID) || IsServerWorktree(h.rt, worktrees[0].ID) {
		t.Fatal("an orchestrator is a scratch project, not a server")
	}
}

func TestCreateOrchestratorKeepsTheProjectVisibleWhenTheSessionFails(t *testing.T) {
	h := newHarness(t)
	InitServerSession = func(context.Context, *core.Runtime, string, string) error { return errors.New("no session") }
	t.Cleanup(func() { InitServerSession = nil })
	if _, err := h.call("create_orchestrator", `{"name":"x"}`); err == nil || err.Error() != "no session" {
		t.Fatal(err)
	}
	if ev := h.takeEvents(); len(h.load().Projects) != 1 || !slices.Contains(ev, projectsInvalidated) {
		t.Fatalf("events %v", ev)
	}
}

func TestOrchestratorNames(t *testing.T) {
	h := newHarness(t)
	long := strings.Repeat("é", 101)
	for name, want := range map[string]string{
		"  ": "Orchestrator name cannot be empty",
		long: "Orchestrator name is too long (max 100 characters)",
	} {
		if _, err := h.call("create_orchestrator", argsJSON(t, map[string]string{"name": name})); err == nil || err.Error() != want {
			t.Errorf("create %q: %v", name, err)
		}
	}
	if len(h.load().Projects) != 0 || platform.Exists(filepath.Join(h.rt.DataDir, "orchestrators")) {
		t.Fatal("a refused name left something behind")
	}

	p := orcCreate(t, h, strings.Repeat("é", 100))
	rename := func(id, name string) error {
		_, err := h.call("update_project_settings", argsJSON(t, map[string]string{"projectId": id, "name": name}))
		return err
	}
	if err := rename(p.ID, " Renamed "); err != nil {
		t.Fatal(err)
	}
	if err := rename(p.ID, long); err == nil || !strings.Contains(err.Error(), "max 100") {
		t.Fatalf("rename: %v", err)
	}
	if got := h.load().FindProject(p.ID); got.Name != "Renamed" || !got.Orchestrator || got.Path != p.Path {
		t.Fatalf("%+v", got)
	}
	// The limit is only for orchestrators.
	data := h.load()
	data.AddProject(Project{ID: "git", Name: "g", Path: "/nope"})
	h.save(data)
	if err := rename("git", long); err != nil {
		t.Fatal(err)
	}
}

func TestOrchestratorFieldsRoundTrip(t *testing.T) {
	raw, err := json.Marshal(ProjectsData{
		Projects:  []Project{{ID: "o", Orchestrator: true}, {ID: "p"}},
		Worktrees: []Worktree{{ID: "a", OrchestratorID: core.Ptr("o")}, {ID: "b"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if s := string(raw); strings.Count(s, `"orchestrator":true`) != 1 || strings.Count(s, `"orchestrator"`) != 1 ||
		strings.Count(s, `"orchestrator_id":"o"`) != 1 || strings.Count(s, `"orchestrator_id"`) != 1 {
		t.Fatal(s)
	}
	var back ProjectsData
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if !back.Projects[0].Orchestrator || back.Projects[1].Orchestrator ||
		deref(back.Worktrees[0].OrchestratorID) != "o" || back.Worktrees[1].OrchestratorID != nil {
		t.Fatalf("%+v", back)
	}
}

func TestOrchestratorForIgnoresDeadLinks(t *testing.T) {
	d := &ProjectsData{Projects: []Project{{ID: "o", Orchestrator: true}, {ID: "p"}}}
	for id, want := range map[string]bool{"o": true, "p": false, "gone": false} {
		if got := d.OrchestratorFor(&Worktree{OrchestratorID: &id}); (got != nil) != want {
			t.Errorf("%s: %+v", id, got)
		}
	}
	if d.OrchestratorFor(&Worktree{}) != nil {
		t.Error("no link")
	}
}

// The folder is deleted only when it is exactly Jean's own one for that id.
func TestRemoveOrchestratorFolderOnlyDeletesItsOwnFolder(t *testing.T) {
	h := newHarness(t)
	own := orcScratchPath(h.rt, "id")
	outside := t.TempDir()
	skWrite(t, filepath.Join(own, "notes.md"), "x")
	skWrite(t, filepath.Join(outside, "keep"), "x")
	for _, p := range []Project{
		{ID: "id", Path: outside, Orchestrator: true},
		{ID: "id", Path: own},
		{ID: "..", Path: h.rt.DataDir, Orchestrator: true},
		{ID: "", Path: filepath.Dir(own), Orchestrator: true},
	} {
		RemoveOrchestratorFolder(h.rt, p)
		if !platform.Exists(filepath.Join(own, "notes.md")) || !platform.Exists(filepath.Join(outside, "keep")) {
			t.Fatalf("deleted by %+v", p)
		}
	}
	RemoveOrchestratorFolder(h.rt, Project{ID: "id", Path: own, Orchestrator: true})
	if platform.Exists(own) {
		t.Fatal("own folder kept")
	}
}

// The orchestrator folder here is a git repo, so each skip is visible.
func TestGitReadsSkipOrchestrators(t *testing.T) {
	h := newHarness(t)
	scratch := initRepo(t, filepath.Join(t.TempDir(), "scratch"))
	repo := initRepo(t, filepath.Join(t.TempDir(), "repo"))
	skWrite(t, filepath.Join(scratch, ".env"), "A=1")
	for _, dir := range []string{scratch, repo} {
		gitT(t, dir, "remote", "add", "origin", "https://example.com/"+filepath.Base(dir)+".git")
	}
	h.save(&ProjectsData{Projects: []Project{
		{ID: "o", Name: "Lead", Path: scratch, DefaultBranch: "main", Orchestrator: true},
		{ID: "p", Name: "App", Path: repo, DefaultBranch: "main"},
	}})

	if got := h.mustCall("get_project_origin_urls", `{}`); got != `{"p":"https://example.com/repo.git"}` {
		t.Errorf("origin urls %s", got)
	}
	if _, err := h.call("list_project_env_files", `{"projectId":"o"}`); err == nil || err.Error() != "Project not found: o" {
		t.Errorf("env files: %v", err)
	}
	if _, err := h.call("import_worktree", argsJSON(t, map[string]string{"projectId": "o", "path": repo})); err == nil ||
		err.Error() != "Lead is an orchestrator, not a git project" {
		t.Errorf("import: %v", err)
	}

	// The status of p arrives; the one of o, asked first, never starts.
	h.mustCall("fetch_worktrees_status", `{"projectId":"o"}`)
	h.mustCall("fetch_worktrees_status", `{"projectId":"p"}`)
	var statuses []string
	for deadline := time.Now().Add(30 * time.Second); len(statuses) == 0 && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		for _, e := range h.takeEvents() {
			if strings.HasPrefix(e, "git:status-update ") {
				statuses = append(statuses, e)
			}
		}
	}
	base := h.load().FindBaseSession("p").ID
	if len(statuses) != 1 || !strings.Contains(statuses[0], base) {
		t.Fatalf("statuses %v, want only %s", statuses, base)
	}
}

func TestImportWorktreeLinksTheOrchestrator(t *testing.T) {
	h := newHarness(t)
	repo := initRepo(t, filepath.Join(t.TempDir(), "repo"))
	h.save(&ProjectsData{Projects: []Project{{ID: "p", Name: "App", Path: repo, DefaultBranch: "main"}}})
	o := orcCreate(t, h, "Lead")
	// Only an import by the user opens the worktree.
	opens := func(id string) bool {
		t.Helper()
		h.mu.Lock()
		defer h.mu.Unlock()
		for _, event := range h.events {
			if payload, ok := strings.CutPrefix(event, "worktree:created "); ok {
				if e := decode[WorktreeCreatedEvent](t, payload); e.Worktree.ID == id {
					return e.AutoOpenInJean
				}
			}
		}
		t.Fatalf("no worktree:created for %s", id)
		return false
	}
	importAs := func(name, orchestratorID string) (Worktree, error) {
		path := filepath.Join(t.TempDir(), name)
		gitT(t, repo, "worktree", "add", "-q", "-b", name, path)
		out, err := h.call("import_worktree", argsJSON(t, map[string]string{"projectId": "p", "path": path, "orchestratorId": orchestratorID}))
		var w Worktree
		if err == nil {
			err = json.Unmarshal([]byte(out), &w)
		}
		return w, err
	}
	if w, err := importAs("linked", o.ID); err != nil || deref(h.load().FindWorktree(w.ID).OrchestratorID) != o.ID || opens(w.ID) {
		t.Fatalf("%+v %v", w, err)
	}
	if w, err := importAs("plain", ""); err != nil || h.load().FindWorktree(w.ID).OrchestratorID != nil || !opens(w.ID) {
		t.Fatalf("%+v %v", w, err)
	}
	for _, id := range []string{"gone", "p"} {
		if _, err := importAs("bad-"+id, id); err == nil || err.Error() != "Orchestrator not found: "+id {
			t.Fatalf("%s: %v", id, err)
		}
	}
}
