package planqueue

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Ports the tests of jean-core/src/plan_queue/commands.rs. The unknown
// worktree id test is in commands_test.go (it needs a runtime).

type wt struct {
	t    *testing.T
	path string
}

func newWt(t *testing.T) *wt {
	w := &wt{t: t, path: t.TempDir()}
	if err := os.MkdirAll(w.plans(), 0o755); err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *wt) plans() string { return plansDirOf(w.path) }

func (w *wt) put(rel, text string) {
	w.t.Helper()
	writeFile(w.t, filepath.Join(w.plans(), rel), text)
}

func (w *wt) bucket(rel string) []string {
	return listBucket(filepath.Join(w.plans(), rel))
}

func (w *wt) wantBucket(rel string, want ...string) {
	w.t.Helper()
	got := w.bucket(rel)
	if len(want) == 0 {
		want = nil
	}
	if !reflect.DeepEqual(got, want) {
		w.t.Fatalf("bucket %q: got %v, want %v", rel, got, want)
	}
}

func (w *wt) act(action string, name *string) error {
	return applyAction(w.path, action, name)
}

func (w *wt) mustAct(action string, name *string) {
	w.t.Helper()
	if err := w.act(action, name); err != nil {
		w.t.Fatalf("%s: %v", action, err)
	}
}

func ptr(s string) *string { return &s }

var nameActions = []string{"retry", "skip", "unskip", "remove"}

func TestPauseAndResumeToggleTheMarker(t *testing.T) {
	w := newWt(t)
	// A paused/ folder of skipped plans is not the pause marker.
	w.put("paused/001-a.md", "a")
	if isPaused(w.plans()) {
		t.Fatal("paused/ folder counts as marker")
	}
	w.mustAct("pause", nil)
	if !isPaused(w.plans()) {
		t.Fatal("not paused")
	}
	w.mustAct("resume", nil)
	if isPaused(w.plans()) {
		t.Fatal("still paused")
	}
	// Resume without a marker is a no-op.
	w.mustAct("resume", nil)
}

func TestRetryMovesFailedToTheEndAndDropsTheSid(t *testing.T) {
	w := newWt(t)
	w.put("003-c.md", "c")
	w.put("failed/001-a.md", "a")
	w.put("failed/001-a.md.sid.txt", "sessionId=s\nat=t\nreason=r\n")
	w.mustAct("retry", ptr("001-a.md"))
	w.wantBucket("", "003-c.md", "004-a.md")
	w.wantBucket("failed")
	if exists(filepath.Join(w.plans(), "failed", "001-a.md.sid.txt")) {
		t.Fatal("sid file kept")
	}
}

func TestSkipAndUnskipMoveBetweenPendingAndPaused(t *testing.T) {
	w := newWt(t)
	w.put("001-a.md", "a")
	w.put("002-b.md", "b")
	w.mustAct("skip", ptr("001-a.md"))
	w.wantBucket("", "002-b.md")
	w.wantBucket("paused", "001-a.md")
	w.mustAct("unskip", ptr("001-a.md"))
	w.wantBucket("", "002-b.md", "003-a.md")
	w.wantBucket("paused")
}

func TestRemoveDeletesOnlyAPendingPlan(t *testing.T) {
	w := newWt(t)
	w.put("001-a.md", "a")
	w.put("done/002-b.md", "b")
	w.mustAct("remove", ptr("001-a.md"))
	w.wantBucket("")
	if err := w.act("remove", ptr("002-b.md")); err == nil || err.Error() != "plan not found: 002-b.md" {
		t.Fatalf("got %v", err)
	}
	w.wantBucket("done", "002-b.md")
}

func TestNameActionsNeedAName(t *testing.T) {
	w := newWt(t)
	for _, a := range nameActions {
		if err := w.act(a, nil); err == nil || err.Error() != "this action needs a plan name" {
			t.Fatalf("%s: got %v", a, err)
		}
	}
}

func TestRunningPlansAreRefused(t *testing.T) {
	w := newWt(t)
	w.put("running/001-a.md", "a")
	// Same name also in the source bucket: the running copy still wins.
	w.put("001-a.md", "a")
	w.put("failed/001-a.md", "a")
	for _, a := range []string{"retry", "skip", "remove"} {
		if err := w.act(a, ptr("001-a.md")); err == nil || err.Error() != "001-a.md is running; it cannot be changed" {
			t.Fatalf("%s: got %v", a, err)
		}
	}
	if err := reorderPlans(w.path, []string{"001-a.md"}); err == nil || err.Error() != "001-a.md is running; it cannot be reordered" {
		t.Fatalf("reorder: got %v", err)
	}
	w.wantBucket("running", "001-a.md")
	w.wantBucket("", "001-a.md")
}

func TestPathTraversalNamesAreRejected(t *testing.T) {
	w := newWt(t)
	// A plan outside the bucket that a traversal name would reach.
	victim := filepath.Join(w.path, "victim.md")
	writeFile(t, victim, "x")
	for _, bad := range []string{"../../victim.md", `..\..\victim.md`, "/etc/x.md", "C:x.md"} {
		for _, a := range nameActions {
			if err := w.act(a, ptr(bad)); err == nil {
				t.Fatalf("%s %s: no error", a, bad)
			}
		}
		if err := reorderPlans(w.path, []string{bad}); err == nil {
			t.Fatalf("reorder %s: no error", bad)
		}
	}
	if !exists(victim) {
		t.Fatal("victim deleted")
	}
}

func TestClearBlockedDeletesOnlyMdFilesAndKeepsGitkeep(t *testing.T) {
	w := newWt(t)
	blocked := blockedDirOf(w.path)
	for _, f := range []string{"BLOCKED-03.md", "x.MD", ".gitkeep", "notes.txt", "sub/deep.md"} {
		writeFile(t, filepath.Join(blocked, f), "x")
	}
	w.mustAct("clear_blocked", nil)
	for f, want := range map[string]bool{
		"BLOCKED-03.md": false, "x.MD": false, ".gitkeep": true, "notes.txt": true, "sub/deep.md": true,
	} {
		if got := exists(filepath.Join(blocked, f)); got != want {
			t.Fatalf("%s exists=%v, want %v", f, got, want)
		}
	}
}

func TestReorderRenumbersAndRejectsAWrongSet(t *testing.T) {
	w := newWt(t)
	w.put("001-a.md", "a")
	w.put("002-b.md", "b")
	for _, names := range [][]string{{"001-a.md"}, {"001-a.md", "009-x.md"}} {
		if err := reorderPlans(w.path, names); err == nil || err.Error() != "plan order does not match the pending plans" {
			t.Fatalf("%v: got %v", names, err)
		}
	}
	w.wantBucket("", "001-a.md", "002-b.md")
	if err := reorderPlans(w.path, []string{"002-b.md", "001-a.md"}); err != nil {
		t.Fatal(err)
	}
	w.wantBucket("", "001-b.md", "002-a.md")
	if b, _ := os.ReadFile(filepath.Join(w.plans(), "001-b.md")); string(b) != "b" {
		t.Fatalf("content %q", b)
	}
}

// With no pending plan, a new plan must not take the name of the running one:
// that plan goes back to pending on a retry.
func TestAddSkipsThePrefixOfARunningPlan(t *testing.T) {
	w := newWt(t)
	w.put("running/001-a.md", "running")
	name, err := addPlan(w.path, "a", "new")
	if err != nil || name != "002-a.md" {
		t.Fatalf("got %q, %v", name, err)
	}
}

func TestAddSlugifiesAppendsAndCapsTheSize(t *testing.T) {
	w := newWt(t)
	w.put("004-x.md", "x")
	name, err := addPlan(w.path, "  007-My Plan: UI!.MD ", "# Title\nbody")
	if err != nil || name != "005-my-plan-ui.md" {
		t.Fatalf("got %q, %v", name, err)
	}
	if b, _ := os.ReadFile(filepath.Join(w.plans(), name)); string(b) != "# Title\nbody" {
		t.Fatalf("content %q", b)
	}
	// .. survives slugify, so the final name check rejects it.
	if _, err := addPlan(w.path, "../evil", "x"); err == nil {
		t.Fatal("../evil accepted")
	}
	if _, err := addPlan(w.path, "big", strings.Repeat("x", maxPlanBytes+1)); err == nil || err.Error() != "plan text is larger than 1 MB" {
		t.Fatalf("big: got %v", err)
	}
	if _, err := addPlan(w.path, "empty", "  \n"); err == nil || err.Error() != "plan text is empty" {
		t.Fatalf("empty: got %v", err)
	}
	if entries, _ := os.ReadDir(w.path); len(entries) != 1 { // only .jean
		t.Fatalf("%d entries", len(entries))
	}
}

func TestReadQueueSortsPlansIntoBuckets(t *testing.T) {
	w := newWt(t)
	w.put("001-a.md", "<!-- model: claude-x -->\n# Alpha\n")
	w.put("002-b.md", "<!-- needs-slice: zzz -->\nbody")
	w.put("running/003-c.md", "c")
	w.put("running/003-c.md.sid.txt", "sessionId=s3\nat=t3\n")
	w.put("running/004-d.md", "d")
	w.put("done/000-e.md", "e")
	w.put("done/000-e.md.sid.txt", "sessionId=s0\nat=t\n")
	w.put("failed/005-f.md", "f")
	w.put("failed/005-f.md.sid.txt", "sessionId=s5\nat=t\nreason=no new commit\n")
	w.put("paused/006-g.md", "g")
	w.put(pausedMarker, "")
	writeFile(t, filepath.Join(blockedDirOf(w.path), "B.md"), "x")

	owned := map[string]string{filepath.Join(w.plans(), "running", "003-c.md"): "s3"}
	q := readQueue(w.path, owned, "wait")
	switch {
	case !q.Paused:
		t.Fatal("not paused")
	case !reflect.DeepEqual(q.Blocked, []string{"B.md"}):
		t.Fatalf("blocked %v", q.Blocked)
	case q.WaitReason != "wait":
		t.Fatalf("wait %q", q.WaitReason)
	case q.Pending[0].Title != "Alpha" || q.Pending[0].ModelPin != "claude-x" || q.Pending[0].Gate != "":
		t.Fatalf("pending[0] %+v", q.Pending[0])
	case q.Pending[1].Title != "002-b" || q.Pending[1].Gate != "slice zzz not in done/":
		t.Fatalf("pending[1] %+v", q.Pending[1])
	case len(q.Running) != 1 || q.Running[0].SessionID != "s3" || q.Running[0].StartedAt != "t3":
		t.Fatalf("running %+v", q.Running)
	case q.Orphans[0].Name != "004-d.md":
		t.Fatalf("orphans %+v", q.Orphans)
	case q.Done[0].SessionID != "s0":
		t.Fatalf("done %+v", q.Done)
	case q.Failed[0].Reason != "no new commit" || q.Failed[0].SessionID != "s5":
		t.Fatalf("failed %+v", q.Failed)
	case q.Skipped[0].Name != "006-g.md":
		t.Fatalf("skipped %+v", q.Skipped)
	}

	var j map[string]any
	b, _ := json.Marshal(q)
	if err := json.Unmarshal(b, &j); err != nil {
		t.Fatal(err)
	}
	pending0 := j["pending"].([]any)[0].(map[string]any)
	running0 := j["running"].([]any)[0].(map[string]any)
	if pending0["modelPin"] != "claude-x" || running0["sessionId"] != "s3" || running0["name"] != "003-c.md" || j["waitReason"] != "wait" {
		t.Fatalf("json %s", b)
	}
	if _, ok := pending0["gate"]; ok {
		t.Fatalf("met gate must be omitted: %s", b)
	}
}

func TestReadQueueFailedPlanOpensThePhaseSession(t *testing.T) {
	w := newWt(t)
	w.put("failed/001-a.md", "a")
	w.put("failed/001-a.md.sid.txt", "sessionId=s1\nat=t\nphase=fix\nphaseSid=s2\n")
	if got := readQueue(w.path, nil, "").Failed[0].SessionID; got != "s2" {
		t.Fatalf("got %q", got)
	}
}

func TestReadQueueEmptyListsEncodeAsArrays(t *testing.T) {
	b, err := json.Marshal(readQueue(t.TempDir(), nil, ""))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"paused":false,"blocked":[],"pending":[],"running":[],"done":[],"failed":[],"skipped":[],"orphans":[]}`
	if string(b) != want {
		t.Fatalf("got %s", b)
	}
}

func TestTitleFallback(t *testing.T) {
	dir := t.TempDir()
	for name, tc := range map[string]struct{ text, want string }{
		"001-a.md.md": {"body", "001-a"},
		"001-b.MD":    {"body", "001-b.MD"},
		"001-c.md":    {"# \n# Later", "001-c"}, // the first heading wins, even blank
		"001-d.md":    {"text\r\n#  Dee \r\n", "Dee"},
	} {
		writeFile(t, filepath.Join(dir, name), tc.text)
		if got := readPlan(dir, name, "").Title; got != tc.want {
			t.Fatalf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}

func TestSummaryCountsTheBuckets(t *testing.T) {
	w := newWt(t)
	w.put("001-a.md", "a")
	w.put("002-b.md", "b")
	w.put("running/003-c.md", "c")
	w.put("running/003-c.md.sid.txt", "sessionId=s\nat=t3\n")
	w.put("done/000-d.md", "d")
	w.put("failed/004-e.md", "e")
	w.put("paused/005-f.md", "f")
	owned := map[string]string{filepath.Join(w.plans(), "running", "003-c.md"): "s"}
	s, ok := summarize("w1", w.path, owned, "")
	want := planQueueSummary{
		WorktreeID: "w1", Pending: 2, DoneCount: 1, FailedCount: 1, Total: 5,
		RunningPlan: "003-c.md", RunningSince: "t3",
	}
	if !ok || s != want {
		t.Fatalf("got %+v, %v", s, ok)
	}
	b, _ := json.Marshal(s)
	if !strings.Contains(string(b), `"failedCount":1`) || !strings.Contains(string(b), `"orphaned":false`) {
		t.Fatalf("json %s", b)
	}
	if _, ok := summarize("w2", t.TempDir(), owned, ""); ok {
		t.Fatal("summary without a plans folder")
	}
}

func TestSummaryReportsAnUnownedRunningPlanAsOrphaned(t *testing.T) {
	w := newWt(t)
	w.put("001-a.md", "a")
	w.put("running/003-c.md", "c")
	w.put("running/003-c.md.sid.txt", "sessionId=s\nat=t3\n")
	s, _ := summarize("w1", w.path, nil, "")
	if !s.Orphaned || s.RunningPlan != "" || s.RunningSince != "" || s.Total != 2 {
		t.Fatalf("got %+v", s)
	}
}

func TestActionsUseSnakeCaseNames(t *testing.T) {
	w := newWt(t)
	w.mustAct("clear_blocked", nil)
	if err := w.act("delete_all", nil); err == nil {
		t.Fatal("unknown action accepted")
	}
}
