package planqueue

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/coollabsio/jean/internal/chat/model"
)

// Ports of the fork's scheduler.rs tests, plus rows for upstream-only rules.

func TestSkipReason(t *testing.T) {
	cases := []struct {
		facts worktreeFacts
		want  skip
	}{
		{worktreeFacts{}, skipNone},
		{worktreeFacts{ownedLive: true}, skipOwnedRun},
		{worktreeFacts{paused: true}, skipPaused},
		{worktreeFacts{blocked: true}, skipBlocked},
		{worktreeFacts{unownedRunning: true}, skipUnownedRunning},
		{worktreeFacts{foreignLive: true}, skipForeignSession},
		// The owned run wins over every other skip.
		{worktreeFacts{ownedLive: true, paused: true, blocked: true, unownedRunning: true, foreignLive: true}, skipOwnedRun},
	}
	for _, c := range cases {
		if got := skipReason(c.facts); got != c.want {
			t.Errorf("skipReason(%+v) = %v, want %v", c.facts, got, c.want)
		}
	}
	if skipPaused.reason() != "queue paused (QUEUE_PAUSED marker)" {
		t.Errorf("paused reason = %q", skipPaused.reason())
	}
}

func TestHasForeignLiveSession(t *testing.T) {
	owned := map[string]bool{"mine": true}
	cases := []struct {
		s    sessionView
		want bool
	}{
		{sessionView{"a", true, "build"}, true},
		{sessionView{"b", true, "YOLO"}, true},
		{sessionView{"c", true, "auto"}, true},
		{sessionView{"d", true, "supervised"}, true},
		{sessionView{"mine", true, "yolo"}, false},
		{sessionView{"a", false, "yolo"}, false},
		{sessionView{"a", true, "plan"}, false},
		{sessionView{"a", true, "PLAN"}, false},
		{sessionView{"a", true, ""}, false},
	}
	for _, c := range cases {
		if got := hasForeignLiveSession([]sessionView{c.s}, owned); got != c.want {
			t.Errorf("hasForeignLiveSession(%+v) = %v, want %v", c.s, got, c.want)
		}
	}
}

func met() gateResult { return gateResult{met: true} }

func TestPickPlan(t *testing.T) {
	pending := []planText{{"001-a.md", "A"}, {"002-b.md", "B"}, {"003-c.md", "C"}}
	got := pickPlan(pending, func(text string) gateResult {
		if text == "A" {
			return gateWait("slice x not in done/")
		}
		return met()
	})
	if got != (pick{ready: true, name: "002-b.md", text: "B"}) {
		t.Errorf("first met = %+v", got)
	}

	got = pickPlan(pending[:2], func(text string) gateResult { return gateWait("gate %s", text) })
	if got != (pick{wait: "2 pending, none ready (001-a.md: gate A)"}) {
		t.Errorf("wait = %+v", got)
	}

	if got := pickPlan(nil, func(string) gateResult { return met() }); got != (pick{}) {
		t.Errorf("empty = %+v", got)
	}
}

func TestRecoveryAction(t *testing.T) {
	cases := []struct {
		status model.RunStateStatus
		want   recovery
	}{
		{model.RunStateRunning, recovery{kind: recoverAdopt}},
		{model.RunStateResumable, recovery{kind: recoverAdopt}},
		{model.RunStateIdle, recovery{kind: recoverReclaim, end: runDone}},
		{model.RunStateError, recovery{kind: recoverReclaim, end: runError}},
		{model.RunStateCancelled, recovery{kind: recoverReclaim, end: runError}},
	}
	for _, c := range cases {
		if got := recoveryAction("s1", c.status, true); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.status, got, c.want)
		}
	}
	orphan := recovery{kind: recoverOrphan}
	if got := recoveryAction("", model.RunStateIdle, true); got != orphan {
		t.Errorf("no sid: %+v", got)
	}
	if got := recoveryAction("s1", "", false); got != orphan {
		t.Errorf("no metadata: %+v", got)
	}
}

func endPtr(e runEnd) *runEnd { return &e }

func TestOwnedRunEnd(t *testing.T) {
	view := func(s model.RunStateStatus, pending bool) *runView {
		return &runView{status: s, pendingQueue: pending}
	}
	idle := view(model.RunStateIdle, false)
	type want struct {
		end   runEnd
		ended bool
	}
	cases := []struct {
		name  string
		send  sendState
		event *runEnd
		view  *runView
		want  want
	}{
		// A live run never ends.
		{"live adopted", sendAdopted, endPtr(runError), view(model.RunStateRunning, false), want{}},
		{"live in flight", sendInFlight, endPtr(runError), view(model.RunStateRunning, false), want{}},
		{"live send failed", sendReturnedErr, endPtr(runError), view(model.RunStateRunning, false), want{}},
		// An in-flight send waits for an end event.
		{"in flight no event", sendInFlight, nil, idle, want{}},
		{"in flight done event", sendInFlight, endPtr(runDone), idle, want{runDone, true}},
		{"in flight error event", sendInFlight, endPtr(runError), idle, want{runError, true}},
		// A returned send ends by the run state.
		{"returned idle", sendReturnedOK, nil, idle, want{runDone, true}},
		{"returned error", sendReturnedOK, nil, view(model.RunStateError, false), want{runError, true}},
		{"returned cancelled", sendReturnedOK, nil, view(model.RunStateCancelled, false), want{runError, true}},
		{"returned no metadata", sendReturnedOK, nil, nil, want{runError, true}},
		{"send failed idle", sendReturnedErr, nil, idle, want{runError, true}},
		// An adopted run ends by the run state; no metadata waits.
		{"adopted idle", sendAdopted, nil, idle, want{runDone, true}},
		{"adopted no metadata", sendAdopted, nil, nil, want{}},
		// Queued prompts keep a run that the runner started open.
		{"returned queued", sendReturnedOK, nil, view(model.RunStateIdle, true), want{}},
		{"in flight queued done event", sendInFlight, endPtr(runDone), view(model.RunStateIdle, true), want{}},
		{"send failed queued", sendReturnedErr, nil, view(model.RunStateIdle, true), want{}},
		// The resume path never drains: an adopted run ends.
		{"adopted queued idle", sendAdopted, nil, view(model.RunStateIdle, true), want{runDone, true}},
	}
	for _, c := range cases {
		end, ended := ownedRunEnd(c.send, c.event, c.view)
		if ended != c.want.ended || (ended && end != c.want.end) {
			t.Errorf("%s: got (%v, %v), want (%v, %v)", c.name, end, ended, c.want.end, c.want.ended)
		}
	}
}

func TestClaimOrDiscard(t *testing.T) {
	dir := t.TempDir()
	running := filepath.Join(dir, "running")
	plan := filepath.Join(dir, "001-a.md")
	if err := os.WriteFile(plan, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	discarded := 0
	discard := func(error) { discarded++ }
	got, ok := claimOrDiscard(plan, running, discard)
	if !ok || got != filepath.Join(running, "001-a.md") || discarded != 0 {
		t.Fatalf("claim = %q %v, discarded %d", got, ok, discarded)
	}
	// Another runner already took the file.
	if _, ok := claimOrDiscard(plan, running, discard); ok || discarded != 1 {
		t.Fatalf("second claim ok=%v, discarded %d", ok, discarded)
	}
	if !pathExists(filepath.Join(running, "001-a.md")) {
		t.Fatal("claimed plan is gone")
	}
}

func TestPlanStem(t *testing.T) {
	for in, want := range map[string]string{"001-a.md": "001-a", "x.MD": "x", "md": "md", "": ""} {
		if got := planStem(in); got != want {
			t.Errorf("planStem(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIsNonClaudeModel(t *testing.T) {
	for m, want := range map[string]bool{
		"claude-opus-5-5":   false,
		"claude-fable-5-2":  false,
		"opus":              false,
		"sonnet[1m]":        false,
		"gpt-5.5":           true,
		"gpt-5-codex":       true,
		"cursor/auto":       true,
		"opencode/x":        true,
		"pi/y":              true,
		"commandcode/z":     true,
		"kimi/k2":           true,
		"copilot/gpt-5":     true,
		"antigravity/model": true,
	} {
		if got := isNonClaudeModel(m); got != want {
			t.Errorf("isNonClaudeModel(%q) = %v, want %v", m, got, want)
		}
	}
}
