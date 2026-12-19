package projects

import (
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/coollabsio/jean/internal/core"
)

func poolSettings(enabled bool, minIdle, maxIdle uint32) ProjectWorktreePoolSettings {
	return ProjectWorktreePoolSettings{Enabled: enabled, MinIdle: minIdle, MaxIdle: maxIdle}
}

// Port of worktree_pool_refill_needed and worktree_pool_trim_needed.
func TestPoolRefillAndTrimNeeded(t *testing.T) {
	for _, c := range []struct {
		idle, filling uint32
		s             ProjectWorktreePoolSettings
		want          uint32
	}{
		{0, 0, poolSettings(true, 1, 2), 2},
		{1, 0, poolSettings(true, 1, 2), 0},
		{0, 1, poolSettings(true, 1, 3), 2},
		{0, 0, poolSettings(false, 1, 2), 0},
		{0, 5, poolSettings(true, 1, 2), 0},
	} {
		if got := PoolRefillNeeded(c.idle, c.filling, c.s); got != c.want {
			t.Errorf("refill(%d, %d, %+v) = %d, want %d", c.idle, c.filling, c.s, got, c.want)
		}
	}
	for _, c := range []struct {
		idle uint32
		s    ProjectWorktreePoolSettings
		want uint32
	}{
		{3, poolSettings(true, 1, 2), 1},
		{2, poolSettings(false, 1, 2), 2},
		{1, poolSettings(true, 1, 2), 0},
	} {
		if got := PoolTrimNeeded(c.idle, c.s); got != c.want {
			t.Errorf("trim(%d, %+v) = %d, want %d", c.idle, c.s, got, c.want)
		}
	}
}

func TestPoolSettingsNormalize(t *testing.T) {
	for _, c := range []struct{ in, want ProjectWorktreePoolSettings }{
		{poolSettings(true, 0, 0), poolSettings(true, 1, 1)},
		{poolSettings(true, 5, 2), poolSettings(true, 5, 5)},
		{poolSettings(true, 1, 50), poolSettings(true, 1, 10)},
		{poolSettings(false, 50, 50), poolSettings(false, 10, 10)},
	} {
		if got := c.in.Normalize(); got != c.want {
			t.Errorf("Normalize(%+v) = %+v, want %+v", c.in, got, c.want)
		}
	}
}

// A file the Rust fork wrote loads and saves back byte for byte.
func TestWorktreePoolForkFormatRoundTrip(t *testing.T) {
	rt, err := core.NewRuntime(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	path, err := WorktreePoolPath(rt)
	if err != nil {
		t.Fatal(err)
	}

	if err := UpdateWorktreePool(rt, func(*WorktreePoolData) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != "{\n  \"entries\": []\n}" {
		t.Fatalf("empty pool written as %q", got)
	}

	fork := `{
  "entries": [
    {
      "id": "e1",
      "project_id": "p1",
      "project_path": "/repo",
      "name": "swift-falcon",
      "path": "/wt/demo/swift-falcon",
      "branch": "swift-falcon",
      "base_branch": "main",
      "created_at": 1700000000,
      "setup_script": "bun install && echo <ok>",
      "setup_output": "done",
      "setup_success": true,
      "busy": false
    },
    {
      "id": "e2",
      "project_id": "p1",
      "project_path": "/repo",
      "name": "calm-otter",
      "path": "/wt/demo/calm-otter",
      "branch": "calm-otter",
      "base_branch": "main",
      "created_at": 1700000001,
      "setup_script": null,
      "setup_output": null,
      "setup_success": null,
      "busy": true
    }
  ]
}`
	if err := os.WriteFile(path, []byte(fork), 0o644); err != nil {
		t.Fatal(err)
	}
	data, err := LoadWorktreePool(rt)
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Entries) != 2 || *data.Entries[0].SetupSuccess != true || !data.Entries[1].Busy || data.Entries[1].SetupScript != nil {
		t.Fatalf("loaded %+v", data.Entries)
	}
	if err := UpdateWorktreePool(rt, func(*WorktreePoolData) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != fork {
		t.Fatalf("saved file differs from the fork format:\n%s", got)
	}

	// A file without the optional keys still loads.
	if err := os.WriteFile(path, []byte(`{"entries":[{"id":"x","project_id":"p","project_path":"/r","name":"n","path":"/p","branch":"n","base_branch":"main","created_at":1}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if data, err := LoadWorktreePool(rt); err != nil || len(data.Entries) != 1 || data.Entries[0].Busy {
		t.Fatalf("minimal entry: %+v %v", data, err)
	}

	if err := os.WriteFile(path, []byte("  \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if data, err := LoadWorktreePool(rt); err != nil || len(data.Entries) != 0 {
		t.Fatalf("blank file: %+v %v", data, err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadWorktreePool(rt); err == nil || !strings.Contains(err.Error(), "Failed to parse") {
		t.Fatalf("corrupt file: got %v", err)
	}
}

func TestPoolEntryPaths(t *testing.T) {
	rt, err := core.NewRuntime(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	if got := PoolEntryPaths(rt); len(got) != 0 {
		t.Fatalf("no file: %v", got)
	}
	if err := UpdateWorktreePool(rt, func(d *WorktreePoolData) error {
		d.Entries = append(d.Entries, PoolEntry{ProjectID: "p1", Path: "/wt/a"}, PoolEntry{ProjectID: "p2", Path: "/wt/b"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got := PoolEntryPaths(rt); !reflect.DeepEqual(got, []string{"/wt/a", "/wt/b"}) {
		t.Fatalf("got %v", got)
	}
}

// poolRequests installs a recording reconcile requester for one test.
func poolRequests(t *testing.T) func() []string {
	var mu sync.Mutex
	var got []string
	old := poolReconcileRequester
	SetPoolReconcileRequester(func(_ *core.Runtime, id string) {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, id)
	})
	t.Cleanup(func() { poolReconcileRequester = old })
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := got
		got = nil
		return out
	}
}

func TestUpdateProjectSettingsWorktreePool(t *testing.T) {
	h := newHarness(t)
	h.save(&ProjectsData{Projects: []Project{{ID: "a", Name: "A", DefaultBranch: "main"}}})
	requests := poolRequests(t)

	h.mustCall("update_project_settings", `{"projectId":"a","worktreePoolSettings":{"enabled":true,"min_idle":0,"max_idle":50}}`)
	want := &ProjectWorktreePoolSettings{Enabled: true, MinIdle: 1, MaxIdle: 10}
	if got := h.load().FindProject("a").WorktreePoolSettings; !reflect.DeepEqual(got, want) {
		t.Fatalf("set: got %+v", got)
	}
	if got := requests(); !reflect.DeepEqual(got, []string{"a"}) {
		t.Fatalf("settings change requests: %v", got)
	}

	h.mustCall("update_project_settings", `{"projectId":"a","name":"A2"}`)
	if got := h.load().FindProject("a").WorktreePoolSettings; !reflect.DeepEqual(got, want) {
		t.Fatalf("absent must keep: got %+v", got)
	}
	if got := requests(); len(got) != 0 {
		t.Fatalf("name change requested a reconcile: %v", got)
	}

	h.mustCall("update_project_settings", `{"projectId":"a","worktreesDir":"/other"}`)
	if got := requests(); !reflect.DeepEqual(got, []string{"a"}) {
		t.Fatalf("dir change requests: %v", got)
	}
	h.mustCall("update_project_settings", `{"projectId":"a","worktreesDir":" /other "}`)
	if got := requests(); len(got) != 0 {
		t.Fatalf("same dir requested a reconcile: %v", got)
	}

	h.mustCall("update_project_settings", `{"projectId":"a","worktreePoolSettings":null}`)
	if got := h.load().FindProject("a").WorktreePoolSettings; got != nil {
		t.Fatalf("null must clear: got %+v", got)
	}
	if got := requests(); !reflect.DeepEqual(got, []string{"a"}) {
		t.Fatalf("clear requests: %v", got)
	}
}
