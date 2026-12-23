package planqueue

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/projects"
)

type harness struct {
	t        *testing.T
	rt       *core.Runtime
	worktree string
	mu       sync.Mutex
	events   []string
}

// newHarness saves one project with one worktree (the folder exists, or
// LoadProjectsData drops it) and records every emitted event.
func newHarness(t *testing.T) *harness {
	rt, err := core.NewRuntime(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, rt: rt, worktree: t.TempDir()}
	if err := os.MkdirAll(filepath.Join(h.worktree, ".jean", "plans"), 0o755); err != nil {
		t.Fatal(err)
	}
	data := &projects.ProjectsData{
		Projects:  []projects.Project{{ID: "p1", Name: "P", DefaultBranch: "main", IsFolder: true}},
		Worktrees: []projects.Worktree{{ID: "w1", ProjectID: "p1", Name: "w", Path: h.worktree, Branch: "b"}},
	}
	if err := projects.SaveProjectsData(rt, data); err != nil {
		t.Fatal(err)
	}
	rt.Subscribe(func(event string, payload json.RawMessage) {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.events = append(h.events, event+" "+string(payload))
	})
	return h
}

func (h *harness) call(cmd, args string) (string, error) {
	h.t.Helper()
	out, err := core.Dispatch(context.Background(), h.rt, cmd, json.RawMessage(args))
	return string(out), err
}

func (h *harness) mustCall(cmd, args string) string {
	h.t.Helper()
	out, err := h.call(cmd, args)
	if err != nil {
		h.t.Fatalf("%s %s: %v", cmd, args, err)
	}
	return out
}

func (h *harness) takeEvents() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	e := h.events
	h.events = nil
	return e
}

func TestQueueCommandsAddGetAndPause(t *testing.T) {
	h := newHarness(t)

	out := h.mustCall("plan_queue_add", `{"worktree_id":"w1","name":"My Plan","content":"# Hello\nbody"}`)
	if out != `"001-my-plan.md"` {
		t.Fatalf("add: %s", out)
	}
	if ev := h.takeEvents(); !reflect.DeepEqual(ev, []string{`cache:invalidate {"keys":["plan-queue"]}`}) {
		t.Fatalf("events %v", ev)
	}

	out = h.mustCall("get_plan_queue", `{"worktreeId":"w1"}`)
	if !strings.Contains(out, `"pending":[{"name":"001-my-plan.md","title":"Hello"}]`) || !strings.Contains(out, `"running":[]`) {
		t.Fatalf("get: %s", out)
	}
	if ev := h.takeEvents(); len(ev) != 0 {
		t.Fatalf("a read emitted %v", ev)
	}

	h.mustCall("plan_queue_action", `{"worktreeId":"w1","action":"pause"}`)
	if out := h.mustCall("get_plan_queue", `{"worktreeId":"w1"}`); !strings.Contains(out, `"paused":true`) {
		t.Fatalf("after pause: %s", out)
	}

	h.mustCall("plan_queue_reorder", `{"worktreeId":"w1","names":["001-my-plan.md"]}`)

	out = h.mustCall("get_plan_queue_summaries", `{"projectId":"p1"}`)
	if !strings.Contains(out, `"worktreeId":"w1"`) || !strings.Contains(out, `"pending":1`) {
		t.Fatalf("summaries: %s", out)
	}
}

func TestQueueCommandsRejectUnknownIDs(t *testing.T) {
	h := newHarness(t)
	for cmd, args := range map[string]string{
		"get_plan_queue":     `{"worktreeId":"nope"}`,
		"plan_queue_add":     `{"worktreeId":"nope","name":"a","content":"x"}`,
		"plan_queue_reorder": `{"worktreeId":"nope","names":[]}`,
		"plan_queue_action":  `{"worktreeId":"nope","action":"pause"}`,
	} {
		if _, err := h.call(cmd, args); err == nil || err.Error() != "Worktree not found: nope" {
			t.Fatalf("%s: got %v", cmd, err)
		}
	}
	if _, err := h.call("get_plan_queue_summaries", `{"projectId":"zz"}`); err == nil || err.Error() != "Project not found: zz" {
		t.Fatalf("summaries: got %v", err)
	}
	if ev := h.takeEvents(); len(ev) != 0 {
		t.Fatalf("a failed command emitted %v", ev)
	}
}

func TestQueueSummariesSkipArchivedWorktrees(t *testing.T) {
	h := newHarness(t)
	data, err := projects.LoadProjectsData(h.rt)
	if err != nil {
		t.Fatal(err)
	}
	archived := uint64(1)
	data.Worktrees[0].ArchivedAt = &archived
	if err := projects.SaveProjectsData(h.rt, data); err != nil {
		t.Fatal(err)
	}
	if out := h.mustCall("get_plan_queue_summaries", `{"projectId":"p1"}`); out != "[]" {
		t.Fatalf("got %s", out)
	}
}
