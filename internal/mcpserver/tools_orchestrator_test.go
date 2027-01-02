package mcpserver

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/coollabsio/jean/internal/chat/model"
	"github.com/coollabsio/jean/internal/chat/store"
	"github.com/coollabsio/jean/internal/projects"
)

// startedBy links a session to the session that last sent it a message.
func startedBy(origin, worktreeID string, createdAt uint64) func(*model.SessionMetadata) {
	return func(m *model.SessionMetadata) {
		m.CreatedAt = createdAt
		if origin != "" {
			m.DelegatedBy = &model.SessionDelegation{OriginSessionID: origin, OriginWorktreeID: worktreeID, Hop: 1}
		}
	}
}

func savedWork(t *testing.T, f *fixture) []projects.OrchestratorWorkItem {
	t.Helper()
	items, err := projects.OrchestratorWork(f.rt, "orc")
	if err != nil {
		t.Fatal(err)
	}
	return items
}

func TestSetWorkItemsCallers(t *testing.T) {
	f := newOrchestratorFixture(t)
	f.addSession(t, "old-lead", "wt-orc", startedBy("own-child", "wt-orc", 100))
	f.addSession(t, "own-child", "wt-orc", startedBy("old-lead", "wt-orc", 200))
	f.addSession(t, "told-lead", "wt-orc", startedBy("linked", "wt-1", 100))
	f.addSession(t, "orphan-child", "wt-orc", startedBy("gone", "wt-orc", 100))
	for source, want := range map[string]bool{
		"lead": true, "old-lead": true, "told-lead": true,
		"own-child": false, "orphan-child": false, "linked": false, "normal": false, "orphan": false,
		"unknown-session": false, "anon": false, "manual-dev": false, unverifiedSource: false,
	} {
		resetRateLimits()
		_, terr := f.run(t, source, "set_work_items", `{"items":[{"name":"`+source+`","project":"acme","state":"waiting"}]}`)
		if (terr == nil) != want {
			t.Errorf("%s: %v", source, terr)
		}
		if terr != nil && (terr.Code != codeInvalidParams || !strings.Contains(terr.Message, "Only the chat of an orchestrator")) {
			t.Errorf("%s: %s", source, terr.Message)
		}
		if got := savedWork(t, f); want && (len(got) != 1 || got[0].Name != source) {
			t.Errorf("%s saved %+v", source, got)
		}
	}
}

func TestSetWorkItemsChecksTheIDs(t *testing.T) {
	f := newOrchestratorFixture(t)
	var events []string
	f.rt.Subscribe(func(event string, payload json.RawMessage) { events = append(events, event+" "+string(payload)) })
	set := func(ids string) *toolError {
		t.Helper()
		resetRateLimits()
		_, terr := f.run(t, "lead", "set_work_items", `{"items":[{"name":"Login","project":"acme","state":"running"`+ids+`}]}`)
		return terr
	}
	for ids, want := range map[string]string{
		`,"worktreeId":"wt-new"`:                    "can still be in creation",
		`,"worktreeId":"wt-new","sessionId":"x"`:    `items[0] ("Login"): Unknown worktreeId: wt-new`,
		`,"sessionId":"nope"`:                       "Unknown sessionId: nope",
		`,"sessionId":"../../x"`:                    "not a valid id",
		`,"worktreeId":"wt-2","sessionId":"linked"`: "session linked is in worktree wt-1, not in wt-2",
		`,"status":"done"`:                          "unknown field",
		`,"prUrl":"http://x.test"`:                  "https",
	} {
		if terr := set(ids); terr == nil || terr.Code != codeInvalidParams || !strings.Contains(terr.Message, want) {
			t.Errorf("%s: %v", ids, terr)
		}
	}
	if len(savedWork(t, f)) != 0 || len(events) != 0 {
		t.Fatalf("a refused call saved or emitted: %v", events)
	}
	for _, args := range []string{`{}`, `{"items":{}}`, `{"items":["a"]}`} {
		f.mustFail(t, "lead", "set_work_items", args)
	}

	if terr := set(`,"sessionId":"linked"`); terr != nil {
		t.Fatal(terr.Message)
	}
	if got := savedWork(t, f)[0]; got.WorktreeID != "wt-1" {
		t.Errorf("the worktree of the session is not filled in: %+v", got)
	}
	if !slices.Contains(events, `cache:invalidate {"keys":["orchestrator-work"]}`) {
		t.Errorf("events %v", events)
	}

	// A session that never ran is only in the index.
	if err := store.WithIndexMut(f.rt, "wt-2", func(index *model.WorktreeIndex) error {
		index.Sessions = append(index.Sessions, model.SessionIndexEntry{ID: "fresh", Name: "Fresh"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if terr := set(`,"worktreeId":"wt-2","sessionId":"fresh"`); terr != nil {
		t.Error(terr.Message)
	}
}

func TestSetWorkItemsKeepsSavedIDsOfDeletedWork(t *testing.T) {
	f := newOrchestratorFixture(t)
	item := `{"items":[{"name":"Login","project":"acme","state":"done","worktreeId":"wt-1","sessionId":"linked"}]}`
	f.mustRun(t, "lead", "set_work_items", item)
	if err := projects.UpdateProjectsData(f.rt, func(d *projects.ProjectsData) error {
		d.Worktrees = slices.DeleteFunc(d.Worktrees, func(w projects.Worktree) bool { return w.ID == "wt-1" })
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f.mustRun(t, "lead", "set_work_items", item)
	if terr := f.mustFail(t, "lead", "set_work_items", strings.Replace(item, `"wt-1"`, `"wt-2"`, 1)); !strings.Contains(terr.Message, "Unknown sessionId") {
		t.Error(terr.Message)
	}
	f.mustRun(t, "lead", "set_work_items", `{"items":[]}`)
	f.mustFail(t, "lead", "set_work_items", item)
}

func TestSetWorkItemsNeverWritesThroughABadFile(t *testing.T) {
	f := newOrchestratorFixture(t)
	path := filepath.Join(f.rt.DataDir, "orchestrators", "orc", "work.json")
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	f.mustFail(t, "lead", "set_work_items", `{"items":[]}`)
}
