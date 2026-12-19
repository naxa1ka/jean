package planqueue

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coollabsio/jean/internal/chat/backend"
	"github.com/coollabsio/jean/internal/chat/model"
	"github.com/coollabsio/jean/internal/projects"
)

// Flow tests of the findings review (plan → triage → fix). The fake send
// writes the findings file and the fix plan, as the sessions would.

const planA = "# A\n"

// findingsHarness: the queue with fix_findings set to fixFindings; create
// session returns s1 for the plan, t1 for triage and f1 for fix, and every
// session looks idle with one run.
func findingsHarness(t *testing.T, fixFindings bool) *runnerHarness {
	t.Helper()
	h := newRunnerHarness(t)
	data, err := projects.LoadProjectsData(h.rt)
	if err != nil {
		t.Fatal(err)
	}
	data.Projects[0].PlanQueueSettings.FixFindings = fixFindings
	if err := projects.SaveProjectsData(h.rt, data); err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{"001-a": "s1", "001-a-triage": "t1", "001-a-fix": "f1"}
	h.handlers["create_session"] = func(args map[string]any) (any, error) {
		name, _ := args["name"].(string)
		return map[string]any{"id": ids[name]}, nil
	}
	for _, id := range ids {
		h.states[id] = runView{status: model.RunStateIdle, runs: 1}
	}
	return h
}

func (h *runnerHarness) writeFinding(name, text string) {
	h.t.Helper()
	path := filepath.Join(h.worktree, ".jean", "findings", name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		h.t.Fatal(err)
	}
}

func (h *runnerHarness) sessionNames() []string {
	var out []string
	for _, args := range h.callsOf("create_session") {
		name, _ := args["name"].(string)
		out = append(out, name)
	}
	return out
}

func (h *runnerHarness) sendsCopy() []backend.SendRequest {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]backend.SendRequest(nil), h.sends...)
}

// sessionWork: per session id, what the fake session does while it runs.
type sessionWork map[string]func()

func (h *runnerHarness) work(w sessionWork) {
	h.set(func() {
		h.onSend = func(req backend.SendRequest) {
			if fn := w[req.SessionID]; fn != nil {
				fn()
			}
		}
	})
}

// runUntilSettled ticks until no plan is in running/ (max 8 ticks).
func (h *runnerHarness) runUntilSettled() {
	h.t.Helper()
	for i := 0; i < 8 && len(listBucket(filepath.Join(h.plans, "running"))) > 0; i++ {
		h.tick()
	}
}

func TestFindingsFlowFullChainMovesPlanToDone(t *testing.T) {
	h := findingsHarness(t, true)
	var triageSid sidFile
	var triageOwner string
	h.work(sessionWork{
		"s1": func() {
			h.set(func() { h.head = "h1" })
			h.writeFinding("001-a.md", "bug\n")
		},
		"t1": func() {
			triageSid, _ = readSid(filepath.Join(h.plans, "running", "001-a.md"))
			triageOwner = ownedRunningPlans()[filepath.Join(h.plans, "running", "001-a.md")]
			h.writeFinding("001-a.fix.md", "# Fix A\n")
		},
		"f1": func() { h.set(func() { h.head = "h2" }) },
	})
	h.write("001-a.md", planA)
	h.tick()
	h.runUntilSettled()

	if !h.exists("done/001-a.md") || h.exists("running/001-a.md") {
		t.Fatal("plan not in done/")
	}
	if got := strings.Join(h.sessionNames(), ","); got != "001-a,001-a-triage,001-a-fix" {
		t.Fatalf("sessions = %s", got)
	}
	sends := h.sendsCopy()
	if len(sends) != 3 {
		t.Fatalf("sends = %d", len(sends))
	}
	if want := planA + "\n\n" + reportInstruction("001-a.md"); sends[0].Message != want {
		t.Fatalf("plan message = %q", sends[0].Message)
	}
	if want := triagePrompt(planA, "001-a.md", "h0"); sends[1].SessionID != "t1" || sends[1].Message != want {
		t.Fatalf("triage send = %s %q", sends[1].SessionID, sends[1].Message)
	}
	if sends[2].SessionID != "f1" || sends[2].Message != "# Fix A\n" {
		t.Fatalf("fix send = %s %q", sends[2].SessionID, sends[2].Message)
	}
	if triageSid.sessionID != "s1" || triageSid.phase != "triage" || triageSid.phaseSid != "t1" ||
		triageSid.head != "h0" || triageSid.at == "" || triageSid.phaseHead != "" {
		t.Fatalf("running sid during triage = %+v", triageSid)
	}
	if triageOwner != "t1" {
		t.Fatalf("owner during triage = %q", triageOwner)
	}
	s := h.sid("done/001-a.md")
	if s.sessionID != "s1" || s.phase != "fix" || s.phaseSid != "f1" || s.phaseHead != "" || s.reason != "" {
		t.Fatalf("done sid = %+v", s)
	}
	if len(ownedRunningPlans()) != 0 {
		t.Fatal("run still owned")
	}
}

func TestFindingsFlowFixRunSidHasPhaseHead(t *testing.T) {
	h := findingsHarness(t, true)
	var fixSid sidFile
	h.work(sessionWork{
		"s1": func() {
			h.set(func() { h.head = "h1" })
			h.writeFinding("001-a.md", "bug\n")
		},
		"t1": func() { h.writeFinding("001-a.fix.md", "# Fix A\n") },
		"f1": func() { fixSid, _ = readSid(filepath.Join(h.plans, "running", "001-a.md")) },
	})
	h.write("001-a.md", planA)
	h.tick()
	h.runUntilSettled()
	if fixSid.sessionID != "s1" || fixSid.phase != "fix" || fixSid.phaseSid != "f1" ||
		fixSid.head != "h0" || fixSid.phaseHead != "h1" {
		t.Fatalf("running sid during fix = %+v", fixSid)
	}
}

func TestFindingsFlowEndings(t *testing.T) {
	cases := []struct {
		name        string
		fixFindings bool
		work        func(h *runnerHarness) sessionWork
		folder      string
		reason      string
		sessions    string
	}{
		{"no findings file", true, func(h *runnerHarness) sessionWork {
			return sessionWork{"s1": func() { h.set(func() { h.head = "h1" }) }}
		}, "done", "", "001-a"},
		{"triage writes no fix plan", true, func(h *runnerHarness) sessionWork {
			return sessionWork{"s1": func() {
				h.set(func() { h.head = "h1" })
				h.writeFinding("001-a.md", "bug\n")
			}}
		}, "done", "", "001-a,001-a-triage"},
		{"fix makes no commit", true, func(h *runnerHarness) sessionWork {
			return sessionWork{
				"s1": func() {
					h.set(func() { h.head = "h1" })
					h.writeFinding("001-a.md", "bug\n")
				},
				"t1": func() { h.writeFinding("001-a.fix.md", "# Fix A\n") },
			}
		}, "failed", "findings fix: no new commit on worktree HEAD", "001-a,001-a-triage,001-a-fix"},
		{"switch off", false, func(h *runnerHarness) sessionWork {
			return sessionWork{"s1": func() {
				h.set(func() { h.head = "h1" })
				h.writeFinding("001-a.md", "bug\n")
			}}
		}, "done", "", "001-a"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := findingsHarness(t, c.fixFindings)
			h.work(c.work(h))
			h.write("001-a.md", planA)
			h.tick()
			h.runUntilSettled()
			rel := c.folder + "/001-a.md"
			if !h.exists(rel) {
				t.Fatalf("plan not in %s/", c.folder)
			}
			if got := strings.Join(h.sessionNames(), ","); got != c.sessions {
				t.Fatalf("sessions = %s", got)
			}
			if s := h.sid(rel); s.reason != c.reason || s.sessionID != "s1" {
				t.Fatalf("sid = %+v", s)
			}
			hasInstruction := strings.Contains(h.sendsCopy()[0].Message, "`.jean/findings/001-a.md`")
			if hasInstruction != c.fixFindings {
				t.Fatalf("report instruction in plan message = %v", hasInstruction)
			}
		})
	}
}

func TestFindingsFlowStaleFilesAreDeletedAtPlanStart(t *testing.T) {
	h := findingsHarness(t, true)
	h.writeFinding("001-a.md", "old\n")
	h.writeFinding("001-a.fix.md", "# old fix\n")
	h.work(sessionWork{"s1": func() { h.set(func() { h.head = "h1" }) }})
	h.write("001-a.md", planA)
	h.tick()
	h.runUntilSettled()
	if !h.exists("done/001-a.md") || len(h.sessionNames()) != 1 {
		t.Fatalf("stale findings started a phase: %v", h.sessionNames())
	}
}

func TestFindingsFlowRecoveredTriageFinishesWithoutNewSession(t *testing.T) {
	h := findingsHarness(t, true)
	h.write("running/001-a.md", planA)
	h.write("running/001-a.md.sid.txt",
		"sessionId=s9\nat=2026-12-18T00:00:00.000Z\nhead=h0\nphase=triage\nphaseSid=t1\n")
	// A fix plan exists, but a reclaimed run never starts a phase.
	h.writeFinding("001-a.md", "bug\n")
	h.writeFinding("001-a.fix.md", "# Fix A\n")
	h.tick()
	if !h.exists("done/001-a.md") {
		t.Fatal("recovered triage not in done/")
	}
	if len(h.callsOf("create_session")) != 0 || h.sendCount() != 0 {
		t.Fatal("recovery started a session")
	}
	if s := h.sid("done/001-a.md"); s.sessionID != "s9" || s.phase != "triage" || s.phaseSid != "t1" {
		t.Fatalf("done sid = %+v", s)
	}
}
