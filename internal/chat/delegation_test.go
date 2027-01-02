package chat

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/coollabsio/jean/internal/chat/backend"
	"github.com/coollabsio/jean/internal/chat/model"
	"github.com/coollabsio/jean/internal/chat/queue"
	"github.com/coollabsio/jean/internal/chat/store"
	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/projects"
)

func (h *sendHarness) delegate(lead, child string, readOnly bool) {
	h.t.Helper()
	origin, err := store.LoadMetadata(h.rt, lead)
	if err != nil {
		h.t.Fatal(err)
	}
	if err := queue.Arm(h.rt, origin, child, readOnly); err != nil {
		h.t.Fatal(err)
	}
}

func TestCancelStopsChildrenUnlessAPromptIsQueued(t *testing.T) {
	h := newSendHarness(t)
	cancel := func(id string) {
		if _, err := h.dispatch("cancel_chat_message", map[string]any{"sessionId": id, "worktreeId": "wt-1"}); err != nil {
			t.Fatal(err)
		}
		childStops.Wait()
	}
	lead, child := h.createSession("").ID, h.createSession("").ID
	h.delegate(lead, child, false)
	setQueue := func(queued []model.Value) {
		if err := store.WithExistingMetadataMut(h.rt, lead, func(m *model.SessionMetadata) { m.QueuedMessages = queued }); err != nil {
			t.Fatal(err)
		}
	}

	setQueue([]model.Value{model.Value(`{"id":"q","message":"next"}`)})
	cancel(lead)
	if !isArmed(h.rt, child) {
		t.Fatal("send now stopped the child")
	}

	setQueue(nil)
	cancel(lead)
	if isArmed(h.rt, child) {
		t.Fatal("stop left the child working")
	}
}

func TestReadOnlyChildAnswerDoesNotWaitForPlanApproval(t *testing.T) {
	h := newSendHarness(t)
	setFakeRun(t, model.BackendClaude, func(context.Context, *core.Runtime, *backend.TurnRequest) (*backend.TurnResult, error) {
		return &backend.TurnResult{Content: "add() is wrong"}, nil
	})
	for _, readOnly := range []bool{true, false} {
		lead, child := h.createSession("claude").ID, h.createSession("claude").ID
		h.delegate(lead, child, readOnly)
		if _, err := h.send(child, "review", map[string]any{"executionMode": "plan"}); err != nil {
			t.Fatal(err)
		}
		if waiting := h.session(child).WaitingForInput; waiting == readOnly {
			t.Errorf("readOnly %t: waiting %t", readOnly, waiting)
		}
	}
}

func TestAStoppedChildStartsOnlyForTheUser(t *testing.T) {
	h := newSendHarness(t)
	runs := 0
	setFakeRun(t, model.BackendClaude, func(context.Context, *core.Runtime, *backend.TurnRequest) (*backend.TurnResult, error) {
		runs++
		return &backend.TurnResult{Content: "ok"}, nil
	})
	lead, child := h.createSession("claude").ID, h.createSession("claude").ID
	h.delegate(lead, child, false)
	if err := queue.CancelChildren(h.rt, lead); err != nil {
		t.Fatal(err)
	}
	if _, err := h.send(child, "task", map[string]any{"delegated": true}); err == nil || runs != 0 {
		t.Fatalf("a stopped child started: %v", err)
	}
	if _, err := h.send(child, "go on", nil); err != nil || runs != 1 {
		t.Fatalf("the user could not start the child: %v", err)
	}
	if store.IsStoppedChild(h.rt, child) {
		t.Fatal("still marked as stopped")
	}
}

func TestBackendDoneOfAReadOnlyChildDoesNotWait(t *testing.T) {
	h := newSendHarness(t)
	var waiting []bool
	h.rt.Subscribe(func(event string, payload json.RawMessage) {
		var done backend.DoneEvent
		if event == backend.EventDone && json.Unmarshal(payload, &done) == nil {
			waiting = append(waiting, done.WaitingForPlan)
		}
	})
	lead, readOnly, planner := h.createSession("claude").ID, h.createSession("claude").ID, h.createSession("claude").ID
	h.delegate(lead, readOnly, true)
	h.delegate(lead, planner, false)
	backend.NewEvents(h.rt, readOnly, "wt-1").Done(true)
	backend.NewEvents(h.rt, planner, "wt-1").Done(true)
	if !slices.Equal(waiting, []bool{false, true}) {
		t.Fatalf("waiting = %v", waiting)
	}
}

func isArmed(rt *core.Runtime, sessionID string) bool {
	m, err := store.LoadMetadata(rt, sessionID)
	return err == nil && m != nil && m.DelegatedBy != nil && m.DelegatedBy.Armed
}

// The link is disarmed right after the send returns, so the event must carry
// the answer.
func TestTurnOfAnArmedChildEmitsAQuietDone(t *testing.T) {
	h := newSendHarness(t)
	setFakeRun(t, model.BackendClaude, func(context.Context, *core.Runtime, *backend.TurnRequest) (*backend.TurnResult, error) {
		return &backend.TurnResult{Content: "all done here"}, nil
	})
	lead, child := h.createSession("claude").ID, h.createSession("claude").ID
	// wt-1 becomes a linked worktree, and the lead moves to the orchestrator.
	if err := projects.SaveProjectsData(h.rt, &projects.ProjectsData{
		Projects: []projects.Project{
			{ID: "o", Name: "Lead", Path: t.TempDir(), Orchestrator: true},
			{ID: "p", Name: "App", Path: h.wtPath},
		},
		Worktrees: []projects.Worktree{
			{ID: "wt-o", ProjectID: "o", Name: "orchestrator", Path: t.TempDir(), SessionType: projects.SessionBase},
			{ID: "wt-1", ProjectID: "p", Name: "main", Path: h.wtPath, SessionType: projects.SessionBase, OrchestratorID: core.Ptr("o")},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.MoveSession(h.rt, "wt-1", "wt-o", lead); err != nil {
		t.Fatal(err)
	}
	for _, armed := range []bool{true, false} {
		if armed {
			h.delegate(lead, child, false)
		} else if err := store.WithExistingMetadataMut(h.rt, child, func(m *model.SessionMetadata) { m.DelegatedBy.Armed = false }); err != nil {
			t.Fatal(err)
		}
		h.takeEvents()
		if _, err := h.send(child, "task", nil); err != nil {
			t.Fatal(err)
		}
		if done, ok := eventNamed(h.takeEvents(), "chat:done"); !ok || (done["quiet"] == true) != armed {
			t.Errorf("armed %t: chat:done %v", armed, done)
		}
	}
}
