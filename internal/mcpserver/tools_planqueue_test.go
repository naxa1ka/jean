package mcpserver

import (
	"strings"
	"testing"

	"github.com/coollabsio/jean/internal/projects"

	// Registers the queue commands, so the tools run a real round trip.
	_ "github.com/coollabsio/jean/internal/planqueue"
)

// planQueueFixture is newFixture with proj-1's plan queue settings set to
// enabled:false, default_model:"claude-x".
func planQueueFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	data, err := projects.LoadProjectsData(f.rt)
	if err != nil {
		t.Fatal(err)
	}
	model := "claude-x"
	data.FindProject("proj-1").PlanQueueSettings = &projects.ProjectPlanQueueSettings{DefaultModel: &model}
	if err := projects.SaveProjectsData(f.rt, data); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestPlanQueueToolsRoundTrip(t *testing.T) {
	f := planQueueFixture(t)
	added := f.mustRun(t, "anon", "plan_queue_add", `{"worktreeId":"wt-1","name":"fix-login.md","content":"# Fix login\n"}`)
	file, _ := field(added, "name").(string)
	if !strings.HasSuffix(file, "fix-login.md") {
		t.Fatalf("queued name = %q", file)
	}

	read := f.mustRun(t, "anon", "get_plan_queue", `{"worktreeId":"wt-1"}`)
	if field(read, "enabled") != false || field(read, "defaultModel") != "claude-x" || field(read, "fixFindings") != false {
		t.Fatalf("settings = %v", read)
	}
	pending, _ := path(read, "queue", "pending").([]any)
	if len(pending) != 1 || field(pending[0], "name") != file {
		t.Fatalf("pending = %v", pending)
	}

	if got := f.mustRun(t, "anon", "plan_queue_action", `{"worktreeId":"wt-1","action":"pause"}`); field(got, "ok") != true {
		t.Fatalf("pause = %v", got)
	}
	if paused := f.mustRun(t, "anon", "get_plan_queue", `{"worktreeId":"wt-1"}`); path(paused, "queue", "paused") != true {
		t.Fatalf("queue not paused: %v", paused)
	}

	f.mustRun(t, "anon", "plan_queue_action", `{"worktreeId":"wt-1","action":"remove","name":"`+file+`"}`)
	empty := f.mustRun(t, "anon", "get_plan_queue", `{"worktreeId":"wt-1"}`)
	if pending, _ := path(empty, "queue", "pending").([]any); len(pending) != 0 {
		t.Fatalf("pending after remove = %v", pending)
	}
}

func TestPlanQueueToolsRejectBadInput(t *testing.T) {
	f := planQueueFixture(t)
	terr := f.mustFail(t, "anon", "plan_queue_action", `{"worktreeId":"wt-1","action":"explode"}`)
	want := "Invalid action: explode. Supported values: pause, resume, retry, skip, unskip, remove, clear_blocked"
	if terr.Code != codeInvalidParams || terr.Message != want {
		t.Fatalf("got %d %s", terr.Code, terr.Message)
	}
	for name, a := range map[string]string{
		"plan_queue_add":    `{"worktreeId":"wt-old","name":"a.md","content":"# A"}`,
		"plan_queue_action": `{"worktreeId":"wt-old","action":"pause"}`,
	} {
		if terr := f.mustFail(t, "anon", name, a); terr.Code != codeInvalidParams || !strings.Contains(terr.Message, "no longer active") {
			t.Errorf("%s on archived worktree: %d %s", name, terr.Code, terr.Message)
		}
	}
	if terr := f.mustFail(t, "anon", "plan_queue_add", `{"worktreeId":"wt-1","name":"a.md","content":"  \n "}`); terr.Code != codeInvalidParams {
		t.Errorf("blank content: %d %s", terr.Code, terr.Message)
	}
}

func TestSetPlanQueueEnabledKeepsClearsAndValidatesModel(t *testing.T) {
	f := planQueueFixture(t)
	model := func() any {
		return field(f.mustRun(t, "anon", "get_plan_queue", `{"worktreeId":"wt-1"}`), "defaultModel")
	}

	got := f.mustRun(t, "anon", "set_plan_queue_enabled", `{"projectId":"proj-1","enabled":true}`)
	if field(got, "projectId") != "proj-1" || field(got, "enabled") != true || field(got, "defaultModel") != "claude-x" {
		t.Fatalf("result = %v", got)
	}
	if m := model(); m != "claude-x" {
		t.Fatalf("absent defaultModel must keep: %v", m)
	}
	if read := f.mustRun(t, "anon", "get_plan_queue", `{"worktreeId":"wt-1"}`); field(read, "enabled") != true {
		t.Fatalf("enabled not stored: %v", read)
	}

	f.mustRun(t, "anon", "set_plan_queue_enabled", `{"projectId":"proj-1","enabled":true,"defaultModel":"  claude-y "}`)
	if m := model(); m != "claude-y" {
		t.Fatalf("defaultModel = %v, want trimmed claude-y", m)
	}
	f.mustRun(t, "anon", "set_plan_queue_enabled", `{"projectId":"proj-1","enabled":true,"defaultModel":""}`)
	if m := model(); m != nil {
		t.Fatalf("blank defaultModel must clear: %v", m)
	}
	f.mustRun(t, "anon", "set_plan_queue_enabled", `{"projectId":"proj-1","enabled":true,"defaultModel":"claude-x"}`)
	f.mustRun(t, "anon", "set_plan_queue_enabled", `{"projectId":"proj-1","enabled":true,"defaultModel":null}`)
	if m := model(); m != nil {
		t.Fatalf("null defaultModel must clear: %v", m)
	}

	for _, bad := range []string{
		`{"projectId":"proj-1","enabled":"yes"}`,
		`{"projectId":"proj-1","enabled":true,"defaultModel":5}`,
		`{"projectId":"missing","enabled":true}`,
	} {
		if terr := f.mustFail(t, "anon", "set_plan_queue_enabled", bad); terr.Code != codeInvalidParams {
			t.Errorf("%s: %d %s", bad, terr.Code, terr.Message)
		}
	}
}

func TestSetPlanQueueEnabledKeepsAndSetsFixFindings(t *testing.T) {
	f := planQueueFixture(t)
	fix := func() any {
		return field(f.mustRun(t, "anon", "get_plan_queue", `{"worktreeId":"wt-1"}`), "fixFindings")
	}
	if v := fix(); v != false {
		t.Fatalf("fixFindings = %v", v)
	}
	f.mustRun(t, "anon", "set_plan_queue_enabled", `{"projectId":"proj-1","enabled":true,"fixFindings":true}`)
	if v := fix(); v != true {
		t.Fatalf("fixFindings = %v", v)
	}
	// Absent keeps the stored value.
	got := f.mustRun(t, "anon", "set_plan_queue_enabled", `{"projectId":"proj-1","enabled":true}`)
	if field(got, "fixFindings") != true || fix() != true {
		t.Fatalf("absent fixFindings must keep: %v", got)
	}
	if terr := f.mustFail(t, "anon", "set_plan_queue_enabled", `{"projectId":"proj-1","enabled":true,"fixFindings":"yes"}`); terr.Code != codeInvalidParams {
		t.Fatalf("got %d %s", terr.Code, terr.Message)
	}
}

func TestGetPlanQueueWithoutStoredSettings(t *testing.T) {
	f := newFixture(t)
	read := f.mustRun(t, "anon", "get_plan_queue", `{"worktreeId":"wt-1"}`)
	if field(read, "enabled") != false || field(read, "defaultModel") != nil || field(read, "fixFindings") != false {
		t.Fatalf("settings = %v", read)
	}
}
