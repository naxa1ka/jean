package chatops

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/projects"
)

type prAutolinkRefreshCall struct {
	id, path string
	number   uint32
	url      string
}

// stubPRAutolink swaps the seams for the test and records refresh calls.
func stubPRAutolink(t *testing.T, detect func(ctx context.Context, rt *core.Runtime, id, path string) (*detectPRResponse, error)) *[]prAutolinkRefreshCall {
	t.Helper()
	oldDetect, oldRefresh := prAutolinkDetect, prAutolinkRefresh
	t.Cleanup(func() { prAutolinkDetect, prAutolinkRefresh = oldDetect, oldRefresh })
	var mu sync.Mutex
	calls := &[]prAutolinkRefreshCall{}
	prAutolinkDetect = detect
	prAutolinkRefresh = func(_ *core.Runtime, id, path string, number uint32, url string) {
		mu.Lock()
		defer mu.Unlock()
		*calls = append(*calls, prAutolinkRefreshCall{id, path, number, url})
	}
	return calls
}

func TestPRAutolinkWorktreeIDFromPayload(t *testing.T) {
	cases := map[string]string{
		`{"worktree_id":"a","session_id":"s"}`: "a",
		`{"worktreeId":"b"}`:                   "b",
		`{"session_id":"s"}`:                   "",
		`{"worktree_id":""}`:                   "",
		`not json`:                             "",
	}
	for in, want := range cases {
		if got := prAutolinkWorktreeID(json.RawMessage(in)); got != want {
			t.Errorf("%s: got %q, want %q", in, got, want)
		}
	}
}

func TestPRAutolinkLinksAnUnlinkedWorktree(t *testing.T) {
	h := newHarness(t)
	path := t.TempDir()
	h.savePRWorktree(path, nil)
	url := "https://github.com/o/r/pull/7"
	calls := stubPRAutolink(t, func(_ context.Context, _ *core.Runtime, id, p string) (*detectPRResponse, error) {
		return &detectPRResponse{PRNumber: 7, PRURL: url}, nil
	})

	prAutolinkRun(context.Background(), h.rt, "wt1")

	if n := h.invalidations(); n != 1 {
		t.Fatalf("projects invalidations = %d, want 1; events %v", n, h.eventsSnapshot())
	}
	want := []prAutolinkRefreshCall{{"wt1", path, 7, url}}
	if len(*calls) != 1 || (*calls)[0] != want[0] {
		t.Fatalf("refresh calls = %v, want %v", *calls, want)
	}
}

func TestPRAutolinkSkipsBaseAndLinkedWorktrees(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*projects.Worktree)
		detect bool
	}{
		{"base session", func(w *projects.Worktree) { w.SessionType = projects.SessionBase }, false},
		{"full link", func(w *projects.Worktree) {
			w.PRNumber, w.PRURL = core.Ptr(uint32(3)), core.Ptr("https://github.com/o/r/pull/3")
		}, false},
		{"number without url", func(w *projects.Worktree) { w.PRNumber = core.Ptr(uint32(3)) }, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.savePRWorktree(t.TempDir(), tc.mutate)
			called := false
			stubPRAutolink(t, func(context.Context, *core.Runtime, string, string) (*detectPRResponse, error) {
				called = true
				return nil, nil
			})
			prAutolinkRun(context.Background(), h.rt, "wt1")
			if called != tc.detect {
				t.Fatalf("detect called = %v, want %v", called, tc.detect)
			}
		})
	}
}

func TestPRAutolinkDetectErrorOrNoPRDoesNothing(t *testing.T) {
	for name, result := range map[string]error{"error": errors.New("no remote"), "no PR": nil} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.savePRWorktree(t.TempDir(), nil)
			calls := stubPRAutolink(t, func(context.Context, *core.Runtime, string, string) (*detectPRResponse, error) {
				return nil, result
			})
			prAutolinkRun(context.Background(), h.rt, "wt1")
			if n := h.invalidations(); n != 0 {
				t.Fatalf("projects invalidations = %d, want 0", n)
			}
			if len(*calls) != 0 {
				t.Fatalf("refresh calls = %v, want none", *calls)
			}
		})
	}
}

func TestPRAutolinkOneCheckPerWorktree(t *testing.T) {
	h := newHarness(t)
	h.savePRWorktree(t.TempDir(), nil)
	var count atomic.Int32
	release := make(chan struct{})
	stubPRAutolink(t, func(context.Context, *core.Runtime, string, string) (*detectPRResponse, error) {
		count.Add(1)
		<-release
		return nil, nil
	})
	done := json.RawMessage(`{"session_id":"s1","worktree_id":"wt1"}`)
	inFlight := func() bool {
		prAutolinkMu.Lock()
		defer prAutolinkMu.Unlock()
		return prAutolinkInFlight["wt1"]
	}
	waitFor := func(cond func() bool, what string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for !cond() {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s", what)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	prAutolinkOnEvent(h.rt, "chat:done", done)
	waitFor(func() bool { return count.Load() == 1 }, "first detect")
	// Another session ends during the check (it may have opened the PR after
	// the check looked): both events collapse into one more check.
	prAutolinkOnEvent(h.rt, "chat:done", done)
	prAutolinkOnEvent(h.rt, "chat:done", done)
	prAutolinkOnEvent(h.rt, "chat:error", done)
	if n := count.Load(); n != 1 {
		t.Fatalf("detect calls while in flight = %d, want 1", n)
	}
	close(release)
	waitFor(func() bool { return !inFlight() }, "in-flight entry to clear")
	if n := count.Load(); n != 2 {
		t.Fatalf("detect calls after events during a check = %d, want 2", n)
	}

	prAutolinkOnEvent(h.rt, "chat:done", done)
	waitFor(func() bool { return count.Load() == 3 }, "third detect")
	waitFor(func() bool { return !inFlight() }, "in-flight entry to clear")

	prAutolinkOnEvent(h.rt, "chat:error", done)
	time.Sleep(50 * time.Millisecond)
	if n := count.Load(); n != 3 {
		t.Fatalf("detect calls after chat:error = %d, want 3", n)
	}
}

func TestPRAutolinkSkipsTheUnlinkedPR(t *testing.T) {
	h := newHarness(t)
	path := t.TempDir()
	h.savePRWorktree(path, func(w *projects.Worktree) {
		w.PRNumber, w.PRURL = core.Ptr(uint32(7)), core.Ptr("https://github.com/o/r/pull/7")
	})
	open := &detectPRResponse{PRNumber: 7, PRURL: "https://github.com/o/r/pull/7"}
	oldFind := prFindOpenPR
	t.Cleanup(func() { prFindOpenPR = oldFind })
	prFindOpenPR = func(context.Context, *core.Runtime, string) (*detectPRResponse, error) { return open, nil }
	stored := func() *projects.Worktree {
		t.Helper()
		data, err := projects.LoadProjectsData(h.rt)
		if err != nil {
			t.Fatal(err)
		}
		return data.FindWorktree("wt1")
	}
	detect := func() *detectPRResponse {
		t.Helper()
		link, err := prDetectAndLinkPRForWorktree(context.Background(), h.rt, "wt1", path)
		if err != nil {
			t.Fatal(err)
		}
		return link
	}

	// The user unlinks #7 (UI or MCP unlink_worktree_pr): the open #7 stays unlinked.
	h.mustCall("clear_worktree_pr", `{"worktreeId":"wt1"}`)
	if link := detect(); link != nil {
		t.Fatalf("detect after unlink = %+v, want nil", link)
	}
	if w := stored(); w.PRNumber != nil || w.PRAutolinkIgnoredNumber == nil || *w.PRAutolinkIgnoredNumber != 7 {
		t.Fatalf("stored after unlink: pr=%v ignored=%v", w.PRNumber, w.PRAutolinkIgnoredNumber)
	}

	// A different PR on the branch still links, and clears the marker.
	open = &detectPRResponse{PRNumber: 8, PRURL: "https://github.com/o/r/pull/8"}
	if link := detect(); link == nil || link.PRNumber != 8 {
		t.Fatalf("detect of a new PR = %+v, want #8", link)
	}
	if w := stored(); w.PRNumber == nil || *w.PRNumber != 8 || w.PRAutolinkIgnoredNumber != nil {
		t.Fatalf("stored after new PR: pr=%v ignored=%v", w.PRNumber, w.PRAutolinkIgnoredNumber)
	}

	// A manual link clears the marker.
	h.mustCall("clear_worktree_pr", `{"worktreeId":"wt1"}`)
	h.mustCall("save_worktree_pr", `{"worktreeId":"wt1","prNumber":8,"prUrl":"https://github.com/o/r/pull/8"}`)
	if w := stored(); w.PRNumber == nil || *w.PRNumber != 8 || w.PRAutolinkIgnoredNumber != nil {
		t.Fatalf("stored after manual link: pr=%v ignored=%v", w.PRNumber, w.PRAutolinkIgnoredNumber)
	}
}
