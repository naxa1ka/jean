package planqueue

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coollabsio/jean/internal/chat/backend"
	"github.com/coollabsio/jean/internal/chat/model"
	"github.com/coollabsio/jean/internal/chat/store"
	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/projects"
)

// Flow tests of the runner: a temp data dir, one project with the queue on,
// one worktree folder, and fakes for dispatch, send, git and the run state.
// No real CLI, no git.

type call struct {
	command string
	args    map[string]any
}

type runnerHarness struct {
	t        *testing.T
	rt       *core.Runtime
	worktree string
	plans    string

	mu            sync.Mutex
	calls         []call
	sends         []backend.SendRequest
	head          string
	states        map[string]runView // missing = no metadata
	sessions      []sessionView
	handlers      map[string]func(args map[string]any) (any, error)
	invalidations int
	// onSend runs in the fake send (without h.mu), as the session's work.
	onSend func(req backend.SendRequest)
}

func newRunnerHarness(t *testing.T) *runnerHarness {
	t.Helper()
	rt, err := core.NewRuntime(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	// Without a preferences file, preferences.Load probes the machine for CLIs.
	if err := os.WriteFile(filepath.Join(rt.DataDir, "preferences.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	h := &runnerHarness{
		t:        t,
		rt:       rt,
		worktree: t.TempDir(),
		head:     "h0",
		states:   map[string]runView{},
		handlers: map[string]func(map[string]any) (any, error){
			"create_session": func(map[string]any) (any, error) { return map[string]any{"id": "s1"}, nil },
		},
	}
	h.plans = plansDirOf(h.worktree)
	if err := os.MkdirAll(h.plans, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := projects.SaveProjectsData(rt, &projects.ProjectsData{
		Projects: []projects.Project{{
			ID: "p", Name: "proj", Path: t.TempDir(),
			PlanQueueSettings: &projects.ProjectPlanQueueSettings{Enabled: true},
		}},
		Worktrees: []projects.Worktree{{ID: "w1", ProjectID: "p", Name: "wt", Path: h.worktree}},
	}); err != nil {
		t.Fatal(err)
	}
	unsubscribe := rt.Subscribe(func(event string, payload json.RawMessage) {
		if event == "cache:invalidate" && strings.Contains(string(payload), cacheKey) {
			h.mu.Lock()
			h.invalidations++
			h.mu.Unlock()
		}
	})

	oldDispatch, oldSend, oldState, oldSessions, oldGit, oldSettle :=
		dispatchCommand, sendTurn, loadRunState, loadWorktreeSessions, gitOutput, settleDelay
	t.Cleanup(func() {
		runners.Wait()
		unsubscribe()
		dispatchCommand, sendTurn, loadRunState, loadWorktreeSessions, gitOutput, settleDelay =
			oldDispatch, oldSend, oldState, oldSessions, oldGit, oldSettle
		resetStateForTest()
	})
	resetStateForTest()
	settleDelay = 0
	dispatchCommand = func(_ context.Context, _ *core.Runtime, name string, raw json.RawMessage) (json.RawMessage, error) {
		var args map[string]any
		_ = json.Unmarshal(raw, &args)
		h.mu.Lock()
		h.calls = append(h.calls, call{name, args})
		fn := h.handlers[name]
		h.mu.Unlock()
		if fn == nil {
			return json.RawMessage("null"), nil
		}
		out, err := fn(args)
		if err != nil {
			return nil, err
		}
		return json.Marshal(out)
	}
	sendTurn = func(_ context.Context, _ *core.Runtime, req backend.SendRequest) (model.ChatMessage, error) {
		h.mu.Lock()
		h.sends = append(h.sends, req)
		onSend := h.onSend
		h.mu.Unlock()
		if onSend != nil {
			onSend(req)
		}
		return model.ChatMessage{}, nil
	}
	loadRunState = func(_ *core.Runtime, id string) (runView, bool) {
		h.mu.Lock()
		defer h.mu.Unlock()
		v, ok := h.states[id]
		return v, ok
	}
	loadWorktreeSessions = func(*core.Runtime, string) []sessionView {
		h.mu.Lock()
		defer h.mu.Unlock()
		return append([]sessionView(nil), h.sessions...)
	}
	gitOutput = func(_ string, args ...string) (string, bool) {
		if len(args) == 2 && args[0] == "rev-parse" && args[1] == "HEAD" {
			h.mu.Lock()
			defer h.mu.Unlock()
			return h.head + "\n", h.head != ""
		}
		return "", false
	}
	return h
}

func (h *runnerHarness) set(fn func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	fn()
}

func (h *runnerHarness) write(rel, text string) {
	h.t.Helper()
	path := filepath.Join(h.plans, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		h.t.Fatal(err)
	}
}

// tick runs one tick and waits for the goroutines it started.
func (h *runnerHarness) tick() {
	tick(h.rt)
	runners.Wait()
}

func (h *runnerHarness) exists(rel string) bool {
	return pathExists(filepath.Join(h.plans, rel))
}

func (h *runnerHarness) sid(rel string) sidFile {
	h.t.Helper()
	s, ok := readSid(filepath.Join(h.plans, rel))
	if !ok {
		h.t.Fatalf("no sid file for %s", rel)
	}
	return s
}

func (h *runnerHarness) callsOf(command string) []map[string]any {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []map[string]any
	for _, c := range h.calls {
		if c.command == command {
			out = append(out, c.args)
		}
	}
	return out
}

func (h *runnerHarness) sendCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.sends)
}

func (h *runnerHarness) invalidationCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.invalidations
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

const pinnedPlan = "<!-- model: claude-sonnet-5-5 -->\n# A\n"

// startOne claims 001-a.md and lets the send return; the run then looks
// idle with one run.
func (h *runnerHarness) startOne(text string) {
	h.t.Helper()
	h.write("001-a.md", text)
	h.set(func() { h.states["s1"] = runView{status: model.RunStateIdle, runs: 1} })
	h.tick()
	if !h.exists("running/001-a.md") {
		h.t.Fatal("plan not claimed into running/")
	}
}

func TestFlowHappyPathMovesPlanToDone(t *testing.T) {
	h := newRunnerHarness(t)
	h.startOne(pinnedPlan)

	s := h.sid("running/001-a.md")
	if s.sessionID != "s1" || s.head != "h0" || s.worktree != h.worktree || s.at == "" {
		t.Fatalf("running sid = %+v", s)
	}
	if got := h.callsOf("create_session"); len(got) != 1 || got[0]["name"] != "001-a" || got[0]["backend"] != "claude" {
		t.Fatalf("create_session = %v", got)
	}
	if got := h.callsOf("rename_session"); len(got) != 1 || got[0]["newName"] != "001-a" || got[0]["sessionId"] != "s1" {
		t.Fatalf("rename_session = %v", got)
	}
	if got := h.callsOf("set_session_model"); len(got) != 1 || got[0]["model"] != "claude-sonnet-5-5" {
		t.Fatalf("set_session_model = %v", got)
	}
	if got := h.callsOf("broadcast_session_setting"); len(got) != 1 || got[0]["value"] != "yolo" {
		t.Fatalf("broadcast_session_setting = %v", got)
	}
	waitFor(t, "send", func() bool { return h.sendCount() == 1 })
	req := h.sends[0]
	if req.SessionID != "s1" || req.WorktreeID != "w1" || req.Message != pinnedPlan ||
		req.ExecutionMode == nil || *req.ExecutionMode != "yolo" ||
		req.Backend == nil || *req.Backend != "claude" ||
		req.Model == nil || *req.Model != "claude-sonnet-5-5" ||
		req.DefaultMCPConfig || req.ParallelExecutionPrompt == nil || req.AILanguage != nil {
		t.Fatalf("send request = %+v", req)
	}
	index, err := store.LoadIndex(h.rt, "w1")
	if err != nil || !index.BranchNamingCompleted {
		t.Fatalf("branch naming not marked done: %v %+v", err, index)
	}
	if _, ok := ownedRunningPlans()[filepath.Join(h.plans, "running", "001-a.md")]; !ok {
		t.Fatal("run not owned")
	}

	h.set(func() { h.head = "h1" })
	h.tick()
	if !h.exists("done/001-a.md") || h.exists("running/001-a.md") || h.exists("running/001-a.md.sid.txt") {
		t.Fatal("plan not moved to done/")
	}
	s = h.sid("done/001-a.md")
	if s.sessionID != "s1" || s.head != "h1" || s.reason != "" || s.worktree != h.worktree {
		t.Fatalf("done sid = %+v", s)
	}
	if n := h.invalidationCount(); n != 2 {
		t.Fatalf("plan-queue invalidations = %d, want 2 (claim, done)", n)
	}
	if len(ownedRunningPlans()) != 0 {
		t.Fatal("run still owned")
	}
}

func TestFlowNoNewCommitFails(t *testing.T) {
	h := newRunnerHarness(t)
	h.startOne("# A\n")
	if len(h.callsOf("set_session_model")) != 0 {
		t.Fatal("no pin and no default: the session keeps its model")
	}
	h.tick()
	if !h.exists("failed/001-a.md") {
		t.Fatal("plan not in failed/")
	}
	if s := h.sid("failed/001-a.md"); s.reason != "no new commit on worktree HEAD" {
		t.Fatalf("reason = %q", s.reason)
	}
}

func TestFlowModelErrorsFailWithoutSend(t *testing.T) {
	cases := []struct {
		name, text, reason string
		failModel          bool
	}{
		{"set_session_model fails", pinnedPlan, "set_session_model claude-sonnet-5-5: boom", true},
		{"non-Claude pin", "<!-- model: gpt-5.5 -->\n# A\n", "model gpt-5.5 is not a Claude model", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newRunnerHarness(t)
			if c.failModel {
				h.handlers["set_session_model"] = func(map[string]any) (any, error) { return nil, errors.New("boom") }
			}
			h.write("001-a.md", c.text)
			h.tick()
			if !h.exists("failed/001-a.md") || h.exists("running/001-a.md") {
				t.Fatal("plan not in failed/")
			}
			if s := h.sid("failed/001-a.md"); s.reason != c.reason || s.sessionID != "s1" {
				t.Fatalf("sid = %+v", s)
			}
			if h.sendCount() != 0 {
				t.Fatal("plan was sent")
			}
		})
	}
}

func TestFlowClaimFailureClosesSession(t *testing.T) {
	h := newRunnerHarness(t)
	h.write("001-a.md", "# A\n")
	plan := filepath.Join(h.plans, "001-a.md")
	h.handlers["create_session"] = func(map[string]any) (any, error) {
		_ = os.Remove(plan) // another runner claimed it
		return map[string]any{"id": "s1"}, nil
	}
	h.tick()
	if got := h.callsOf("close_session"); len(got) != 1 || got[0]["sessionId"] != "s1" {
		t.Fatalf("close_session = %v", got)
	}
	if len(listBucket(filepath.Join(h.plans, "running"))) != 0 || h.sendCount() != 0 {
		t.Fatal("claim failure left a run")
	}
}

func TestFlowRecovery(t *testing.T) {
	writeRunning := func(h *runnerHarness, sid string) {
		h.write("running/001-a.md", "# A\n")
		if sid != "" {
			h.write("running/001-a.md.sid.txt", sid)
		}
	}
	const sid9 = "sessionId=s9\nat=2026-12-18T00:00:00.000Z\nhead=h0\n"

	t.Run("idle is reclaimed", func(t *testing.T) {
		h := newRunnerHarness(t)
		writeRunning(h, sid9)
		h.set(func() {
			h.head = "h1"
			h.states["s9"] = runView{status: model.RunStateIdle, runs: 1}
		})
		h.tick()
		if !h.exists("done/001-a.md") || h.sid("done/001-a.md").sessionID != "s9" {
			t.Fatal("reclaimed plan not in done/")
		}
	})

	t.Run("live is adopted, then ends by HEAD", func(t *testing.T) {
		h := newRunnerHarness(t)
		writeRunning(h, sid9)
		// A persisted running run that the startup scan has not resumed yet.
		h.set(func() { h.states["s9"] = runView{status: model.RunStateResumable, runs: 1} })
		h.tick()
		if got := ownedRunningPlans()[filepath.Join(h.plans, "running", "001-a.md")]; got != "s9" {
			t.Fatalf("adopted session = %q", got)
		}
		// The startup scan resumed it: still live.
		h.set(func() { h.states["s9"] = runView{status: model.RunStateRunning, runs: 1} })
		h.tick()
		if !h.exists("running/001-a.md") {
			t.Fatal("live adopted run ended")
		}
		h.set(func() {
			h.head = "h1"
			h.states["s9"] = runView{status: model.RunStateIdle, runs: 1}
		})
		h.tick()
		if !h.exists("done/001-a.md") {
			t.Fatal("adopted run not moved to done/")
		}
	})

	t.Run("adopted with queued prompts ends when idle", func(t *testing.T) {
		h := newRunnerHarness(t)
		writeRunning(h, sid9)
		h.set(func() { h.states["s9"] = runView{status: model.RunStateRunning, runs: 1} })
		h.tick()
		h.set(func() {
			h.head = "h1"
			h.states["s9"] = runView{status: model.RunStateIdle, runs: 1, pendingQueue: true}
		})
		h.tick()
		if !h.exists("done/001-a.md") {
			t.Fatal("adopted run with queued prompts did not end")
		}
	})

	t.Run("no sid stays orphan", func(t *testing.T) {
		h := newRunnerHarness(t)
		writeRunning(h, "")
		h.write("002-b.md", "# B\n")
		h.tick()
		h.tick()
		if !h.exists("running/001-a.md") || len(ownedRunningPlans()) != 0 {
			t.Fatal("orphan was touched")
		}
		if !h.exists("002-b.md") || len(h.callsOf("create_session")) != 0 {
			t.Fatal("next plan started next to an orphan")
		}
	})
}

func TestFlowQueuedPromptsKeepRunOpen(t *testing.T) {
	h := newRunnerHarness(t)
	h.startOne("# A\n")
	h.set(func() {
		h.head = "h1"
		h.states["s1"] = runView{status: model.RunStateIdle, runs: 1, pendingQueue: true}
	})
	h.tick()
	h.tick()
	if !h.exists("running/001-a.md") {
		t.Fatal("run with queued prompts ended")
	}
	h.set(func() { h.states["s1"] = runView{status: model.RunStateIdle, runs: 1} })
	h.tick() // first ended observation
	if !h.exists("running/001-a.md") {
		t.Fatal("ended after one observation")
	}
	h.tick()
	if !h.exists("done/001-a.md") {
		t.Fatal("run did not end after the queue drained")
	}
}

func TestFlowDrainRaceWaitsForStableRunCount(t *testing.T) {
	h := newRunnerHarness(t)
	h.startOne("# A\n") // the send goroutine saw runs=1
	// The drain took the queued prompt; its run is now on disk.
	h.set(func() {
		h.head = "h1"
		h.states["s1"] = runView{status: model.RunStateIdle, runs: 2}
	})
	h.tick()
	if !h.exists("running/001-a.md") {
		t.Fatal("ended although the run count changed")
	}
	h.tick()
	if !h.exists("done/001-a.md") {
		t.Fatal("did not end on a stable run count")
	}
}

func TestFlowSettleDelay(t *testing.T) {
	h := newRunnerHarness(t)
	settleDelay = time.Hour
	h.startOne("# A\n")
	h.set(func() { h.head = "h1" })
	h.tick()
	h.tick()
	if !h.exists("running/001-a.md") {
		t.Fatal("ended before settleDelay")
	}
}

func TestFlowSkips(t *testing.T) {
	cases := []struct {
		name    string
		prepare func(h *runnerHarness)
		starts  bool
	}{
		{"foreign live yolo", func(h *runnerHarness) { h.sessions = []sessionView{{"x", true, "yolo"}} }, false},
		{"foreign live auto", func(h *runnerHarness) { h.sessions = []sessionView{{"x", true, "auto"}} }, false},
		{"foreign live plan", func(h *runnerHarness) { h.sessions = []sessionView{{"x", true, "plan"}} }, true},
		{"foreign idle yolo", func(h *runnerHarness) { h.sessions = []sessionView{{"x", false, "yolo"}} }, true},
		{"paused", func(h *runnerHarness) { h.write(pausedMarker, "") }, false},
		{"blocked", func(h *runnerHarness) {
			if err := os.MkdirAll(blockedDirOf(h.worktree), 0o755); err != nil {
				h.t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(blockedDirOf(h.worktree), "B.md"), nil, 0o644); err != nil {
				h.t.Fatal(err)
			}
		}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newRunnerHarness(t)
			h.write("001-a.md", "# A\n")
			c.prepare(h)
			h.tick()
			if started := h.exists("running/001-a.md"); started != c.starts {
				t.Fatalf("started = %v, want %v", started, c.starts)
			}
		})
	}
}

func TestFlowOwnedRunBlocksNextPlan(t *testing.T) {
	h := newRunnerHarness(t)
	h.write("002-b.md", "# B\n")
	h.startOne("# A\n")
	h.set(func() { h.states["s1"] = runView{status: model.RunStateRunning, runs: 1} })
	h.tick()
	if len(h.callsOf("create_session")) != 1 || !h.exists("002-b.md") {
		t.Fatal("second plan started while the first runs")
	}
}

func TestFlowEventEndPollsOwnedRun(t *testing.T) {
	h := newRunnerHarness(t)
	release := make(chan struct{})
	defer close(release)
	off := h.rt.Subscribe(func(event string, payload json.RawMessage) { onEvent(h.rt, event, payload) })
	defer off()
	sendTurn = func(context.Context, *core.Runtime, backend.SendRequest) (model.ChatMessage, error) {
		<-release
		return model.ChatMessage{}, nil
	}
	h.write("001-a.md", "# A\n")
	h.set(func() { h.states["s1"] = runView{status: model.RunStateIdle, runs: 1} })
	tick(h.rt)
	h.set(func() { h.head = "h1" })
	// While the send is in flight, a chat:done ends the run after the settle
	// guard (the event's poll plus one more observation).
	_ = h.rt.Emit("chat:done", map[string]string{"session_id": "s1"})
	waitFor(t, "first observation", func() bool { return h.observed("s1") })
	tick(h.rt)
	waitFor(t, "done/ after chat:done", func() bool { return h.exists("done/001-a.md") })
}

// observed reports whether the owned run has a pending ended observation.
func (h *runnerHarness) observed(id string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	r := st.owned[id]
	return r != nil && r.observed
}

// chat:done arrives while the send is in flight; the send then drains a
// queued prompt whose run commits later. The outcome must wait for it.
func TestFlowDoneEventInFlightWaitsForTheDrain(t *testing.T) {
	h := newRunnerHarness(t)
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseSend := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseSend() // a failed check must not leave the send blocked
	off := h.rt.Subscribe(func(event string, payload json.RawMessage) { onEvent(h.rt, event, payload) })
	defer off()
	sendTurn = func(context.Context, *core.Runtime, backend.SendRequest) (model.ChatMessage, error) {
		<-release
		return model.ChatMessage{}, nil
	}
	h.write("001-a.md", "# A\n")
	h.set(func() { h.states["s1"] = runView{status: model.RunStateIdle, runs: 1} })
	tick(h.rt)
	_ = h.rt.Emit("chat:done", map[string]string{"session_id": "s1"})
	waitFor(t, "first observation", func() bool { return h.observed("s1") })
	if !h.exists("running/001-a.md") {
		t.Fatal("ended on one observation while the send was in flight")
	}
	// The send drains the queue: the queued prompt's run starts, then the send returns.
	h.set(func() { h.states["s1"] = runView{status: model.RunStateRunning, runs: 2} })
	releaseSend()
	runners.Wait()
	h.tick()
	if !h.exists("running/001-a.md") {
		t.Fatal("ended while the queued prompt runs")
	}
	// The follow-up commits and ends.
	h.set(func() {
		h.head = "h1"
		h.states["s1"] = runView{status: model.RunStateIdle, runs: 2}
	})
	h.tick()
	h.tick()
	if !h.exists("done/001-a.md") {
		t.Fatal("plan did not end done after the follow-up commit")
	}
}
