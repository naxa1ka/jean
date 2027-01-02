package projects

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/coollabsio/jean/internal/platform"
)

func anyWorkItem([]OrchestratorWorkItem, *OrchestratorWorkItem) error { return nil }

func workItem(edit func(*OrchestratorWorkItem)) OrchestratorWorkItem {
	i := OrchestratorWorkItem{Name: "Login", Project: "alpha", State: "running"}
	if edit != nil {
		edit(&i)
	}
	return i
}

func TestOrchestratorWorkRoundTrip(t *testing.T) {
	h := newHarness(t)
	p := orcCreate(t, h, "Lead")
	if got, err := OrchestratorWork(h.rt, p.ID); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("no file: %v %v", got, err)
	}
	want := workItem(func(i *OrchestratorWorkItem) {
		i.WorktreeID, i.SessionID, i.PRURL = "w-1", "s-1", "https://github.com/o/r/pull/1"
	})
	padded := want
	padded.Name = "  Login "
	if err := SetOrchestratorWork(h.rt, p.ID, []OrchestratorWorkItem{padded}, anyWorkItem); err != nil {
		t.Fatal(err)
	}
	if got, err := OrchestratorWork(h.rt, p.ID); err != nil || !reflect.DeepEqual(got, []OrchestratorWorkItem{want}) {
		t.Fatalf("%+v %v", got, err)
	}
	// check sees the saved list, and its error keeps the file.
	err := SetOrchestratorWork(h.rt, p.ID, []OrchestratorWorkItem{workItem(nil)}, func(saved []OrchestratorWorkItem, _ *OrchestratorWorkItem) error {
		if !reflect.DeepEqual(saved, []OrchestratorWorkItem{want}) {
			t.Errorf("saved %+v", saved)
		}
		return errors.New("no")
	})
	if err == nil || err.Error() != `items[0] ("Login"): no` {
		t.Fatal(err)
	}
	if got, _ := OrchestratorWork(h.rt, p.ID); len(got) != 1 || got[0] != want {
		t.Fatalf("%+v", got)
	}
}

func TestOrchestratorWorkItemRules(t *testing.T) {
	h := newHarness(t)
	p := orcCreate(t, h, "Lead")
	path := filepath.Join(p.Path, "work.json")
	for name, tc := range map[string]struct {
		edit func(*OrchestratorWorkItem)
		ok   bool
	}{
		"120 characters":        {func(i *OrchestratorWorkItem) { i.Name = strings.Repeat("ж", 120) }, true},
		"long name":             {func(i *OrchestratorWorkItem) { i.Name = strings.Repeat("a", 121) }, false},
		"blank name":            {func(i *OrchestratorWorkItem) { i.Name = "  " }, false},
		"control character":     {func(i *OrchestratorWorkItem) { i.Name = "a\x1bb" }, false},
		"blank project":         {func(i *OrchestratorWorkItem) { i.Project = "" }, false},
		"line break in project": {func(i *OrchestratorWorkItem) { i.Project = "a\nb" }, false},
		"unknown state":         {func(i *OrchestratorWorkItem) { i.State = "Done" }, false},
		"no state":              {func(i *OrchestratorWorkItem) { i.State = "" }, false},
		"worktree path":         {func(i *OrchestratorWorkItem) { i.WorktreeID = "../x" }, false},
		"session path":          {func(i *OrchestratorWorkItem) { i.SessionID = "a/b" }, false},
		"http":                  {func(i *OrchestratorWorkItem) { i.PRURL = "http://x.test/1" }, false},
		"script":                {func(i *OrchestratorWorkItem) { i.PRURL = "javascript:alert(1)" }, false},
		"no host":               {func(i *OrchestratorWorkItem) { i.PRURL = "https:///pull/1" }, false},
		"port only":             {func(i *OrchestratorWorkItem) { i.PRURL = "https://:443/1" }, false},
		"user info":             {func(i *OrchestratorWorkItem) { i.PRURL = "https://github.com@evil.test/1" }, false},
		"500 characters":        {func(i *OrchestratorWorkItem) { i.PRURL = "https://x.test/" + strings.Repeat("a", 485) }, true},
		"long link":             {func(i *OrchestratorWorkItem) { i.PRURL = "https://x.test/" + strings.Repeat("a", 486) }, false},
	} {
		t.Run(name, func(t *testing.T) {
			item := workItem(tc.edit)
			if err := SetOrchestratorWork(h.rt, p.ID, []OrchestratorWorkItem{item}, anyWorkItem); (err == nil) != tc.ok {
				t.Fatalf("write: %v", err)
			}
			// The agent writes the same item directly: a bad one drops, its neighbor stays.
			raw := fmt.Sprintf(`{"version":1,"items":[%s,{"name":1},7,{"name":"b","project":"p","state":"done"}]}`, argsJSON(t, item))
			if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
				t.Fatal(err)
			}
			want := 1
			if tc.ok {
				want = 2
			}
			if got, err := OrchestratorWork(h.rt, p.ID); err != nil || len(got) != want || got[want-1].Name != "b" {
				t.Fatalf("read: %+v %v", got, err)
			}
		})
	}
}

func TestOrchestratorWorkLimits(t *testing.T) {
	h := newHarness(t)
	p := orcCreate(t, h, "Lead")
	items := make([]OrchestratorWorkItem, 201)
	for i := range items {
		items[i] = workItem(nil)
	}
	if err := SetOrchestratorWork(h.rt, p.ID, items, anyWorkItem); err == nil {
		t.Fatal("201 items saved")
	}
	if err := SetOrchestratorWork(h.rt, p.ID, items[:200], anyWorkItem); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.Path, "work.json"), []byte(argsJSON(t, map[string]any{"version": 1, "items": items})), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := OrchestratorWork(h.rt, p.ID); err != nil || len(got) != 200 {
		t.Fatalf("%d %v", len(got), err)
	}
}

func TestOrchestratorWorkIgnoresABadFile(t *testing.T) {
	h := newHarness(t)
	p := orcCreate(t, h, "Lead")
	path := filepath.Join(p.Path, "work.json")
	good := `{"version":1,"items":[{"name":"a","project":"p","state":"done"}]}`
	for name, content := range map[string]string{
		"corrupt":       `{"version":1,"items":[`,
		"empty":         "",
		"wrong shape":   `{"version":1,"items":{}}`,
		"other version": strings.Replace(good, ":1", ":2", 1),
		"too big":       good + strings.Repeat(" ", 1<<20),
	} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if got, err := OrchestratorWork(h.rt, p.ID); err != nil || len(got) != 0 {
			t.Errorf("%s: %+v %v", name, got, err)
		}
		// The next write repairs it.
		if err := SetOrchestratorWork(h.rt, p.ID, []OrchestratorWorkItem{workItem(nil)}, anyWorkItem); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if got, _ := OrchestratorWork(h.rt, p.ID); len(got) != 1 {
			t.Errorf("%s: %+v after the write", name, got)
		}
	}
}

func TestOrchestratorWorkRefusesLinks(t *testing.T) {
	h := newHarness(t)
	content := `{"version":1,"items":[{"name":"a","project":"p","state":"done"}]}`
	outside := t.TempDir()
	target := filepath.Join(outside, "work.json")
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	check := func(t *testing.T, p Project) {
		t.Helper()
		if got, err := OrchestratorWork(h.rt, p.ID); err != nil || len(got) != 0 {
			t.Errorf("read: %+v %v", got, err)
		}
		if err := SetOrchestratorWork(h.rt, p.ID, nil, anyWorkItem); err == nil {
			t.Error("written")
		}
		if raw, _ := os.ReadFile(target); string(raw) != content {
			t.Errorf("target %s", raw)
		}
	}
	t.Run("folder in place of the file", func(t *testing.T) {
		p := orcCreate(t, h, "dir")
		if err := os.Mkdir(filepath.Join(p.Path, "work.json"), 0o755); err != nil {
			t.Fatal(err)
		}
		check(t, p)
	})
	t.Run("linked file", func(t *testing.T) {
		p := orcCreate(t, h, "file")
		if err := os.Symlink(target, filepath.Join(p.Path, "work.json")); err != nil {
			t.Skip(err)
		}
		check(t, p)
	})
	t.Run("linked folder", func(t *testing.T) {
		p := orcCreate(t, h, "folder")
		if err := os.Remove(p.Path); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, p.Path); err != nil {
			t.Skip(err)
		}
		check(t, p)
	})
}

func TestOrchestratorWorkNeedsAnOrchestrator(t *testing.T) {
	h := newHarness(t)
	if err := SaveProjectsData(h.rt, &ProjectsData{Projects: []Project{{ID: "p1", Name: "App", Path: t.TempDir()}}}); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"p1": "Project is not an orchestrator.", "../p1": "Project not found: ../p1"} {
		if _, err := OrchestratorWork(h.rt, id); err == nil || err.Error() != want {
			t.Errorf("read %s: %v", id, err)
		}
		if err := SetOrchestratorWork(h.rt, id, nil, anyWorkItem); err == nil || err.Error() != want {
			t.Errorf("write %s: %v", id, err)
		}
	}
	if platform.Exists(filepath.Join(h.rt.DataDir, "orchestrators")) {
		t.Error("made a folder")
	}
}
