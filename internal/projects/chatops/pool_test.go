package chatops

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/projects"
)

// poolNoSchedule records reconcile requests instead of running them, so no
// goroutine outlives the test.
func poolNoSchedule(t *testing.T) func() []string {
	t.Helper()
	var mu sync.Mutex
	var got []string
	old := poolScheduleReconcile
	poolScheduleReconcile = func(_ *core.Runtime, id string) {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, id)
	}
	t.Cleanup(func() { poolScheduleReconcile = old })
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), got...)
	}
}

func poolEntry(projectID, path string, createdAt uint64) projects.PoolEntry {
	return projects.PoolEntry{
		ID: core.NewUUID(), ProjectID: projectID, ProjectPath: filepath.Dir(path),
		Name: filepath.Base(path), Path: path, Branch: filepath.Base(path), BaseBranch: "main", CreatedAt: createdAt,
	}
}

func poolWrite(t *testing.T, rt *core.Runtime, entries ...projects.PoolEntry) {
	t.Helper()
	if err := projects.UpdateWorktreePool(rt, func(d *projects.WorktreePoolData) error {
		d.Entries = append(d.Entries, entries...)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func poolRead(t *testing.T, rt *core.Runtime) []projects.PoolEntry {
	t.Helper()
	data, err := projects.LoadWorktreePool(rt)
	if err != nil {
		t.Fatal(err)
	}
	return data.Entries
}

func poolMkdir(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// Port of request_during_reconcile_makes_it_run_again.
func TestPoolRequestDuringReconcileMakesItRunAgain(t *testing.T) {
	h := newHarness(t)
	k := poolKey{h.rt, "p1"}
	if !poolAcquire(k) {
		t.Fatal("first acquire failed")
	}
	if poolIsDirty(k) {
		t.Fatal("dirty after acquire")
	}
	if poolAcquire(k) {
		t.Fatal("second acquire succeeded")
	}
	if !poolIsDirty(k) {
		t.Fatal("second acquire did not mark dirty")
	}
	if poolAcquire(poolKey{h.rt, "p2"}) != true {
		t.Fatal("other project blocked")
	}
	poolClearFill(poolKey{h.rt, "p2"})

	if !poolFinishOrRerun(k) || poolIsDirty(k) {
		t.Fatal("dirty run must rerun with a clean state")
	}
	if poolFinishOrRerun(k) {
		t.Fatal("clean run must finish")
	}
	if !poolAcquire(k) {
		t.Fatal("mark not cleared")
	}
	poolClearFill(k)
}

// Port of cleanup_stale_entries_removes_busy_entries_only, plus a busy entry
// that a new worktree already claimed (only forgotten).
func TestPoolCleanupStaleEntriesRemovesBusyEntriesOnly(t *testing.T) {
	h := newHarness(t)
	root := t.TempDir()
	idle := poolEntry("p1", poolMkdir(t, filepath.Join(root, "idle")), 1)
	busy := poolEntry("p1", poolMkdir(t, filepath.Join(root, "busy")), 2)
	busy.Busy = true
	claimed := poolEntry("p1", poolMkdir(t, filepath.Join(root, "claimed")), 3)
	claimed.Busy = true
	h.save(&projects.ProjectsData{Worktrees: []projects.Worktree{{ID: "w1", ProjectID: "p1", Path: claimed.Path}}})
	poolWrite(t, h.rt, idle, busy, claimed)

	poolCleanupStaleEntries(h.rt)

	if got := poolRead(t, h.rt); !reflect.DeepEqual(got, []projects.PoolEntry{idle}) {
		t.Fatalf("entries: %+v", got)
	}
	if _, err := os.Stat(busy.Path); !os.IsNotExist(err) {
		t.Fatalf("busy checkout not removed: %v", err)
	}
	if _, err := os.Stat(claimed.Path); err != nil {
		t.Fatalf("claimed worktree removed: %v", err)
	}
}

// The stale cleanup runs before the first take, never after: an entry taken
// by a claim at startup (busy, not registered yet) must survive the
// maintainer's cleanup call.
func TestPoolCleanupRunsBeforeFirstTakeOnly(t *testing.T) {
	h := newHarness(t)
	root := t.TempDir()
	stale := poolEntry("p1", poolMkdir(t, filepath.Join(root, "stale")), 1)
	stale.Busy = true
	idle := poolEntry("p1", poolMkdir(t, filepath.Join(root, "idle")), 2)
	poolWrite(t, h.rt, stale, idle)

	taken, err := poolTakeEntries(h.rt, "p1", -1, nil)
	if err != nil || len(taken) != 1 || taken[0].ID != idle.ID {
		t.Fatalf("take: %+v, %v", taken, err)
	}
	poolCleanupOnce(h.rt) // the maintainer, starting late

	got := poolRead(t, h.rt)
	if len(got) != 1 || got[0].ID != idle.ID || !got[0].Busy {
		t.Fatalf("entries: %+v", got)
	}
	if _, err := os.Stat(idle.Path); err != nil {
		t.Fatalf("taken checkout removed: %v", err)
	}
	if _, err := os.Stat(stale.Path); !os.IsNotExist(err) {
		t.Fatalf("stale checkout not removed: %v", err)
	}
}

func TestPoolDropMissingEntries(t *testing.T) {
	h := newHarness(t)
	root := t.TempDir()
	kept := poolEntry("p1", poolMkdir(t, filepath.Join(root, "kept")), 1)
	gone := poolEntry("p1", filepath.Join(root, "gone"), 2)
	poolWrite(t, h.rt, kept, gone)

	if err := poolDropMissingEntries(h.rt); err != nil {
		t.Fatal(err)
	}
	if got := poolRead(t, h.rt); !reflect.DeepEqual(got, []projects.PoolEntry{kept}) {
		t.Fatalf("entries: %+v", got)
	}
}

func TestPoolTakeEntriesAndForget(t *testing.T) {
	h := newHarness(t)
	newer := poolEntry("p1", "/wt/newer", 20)
	other := poolEntry("p2", "/wt/other", 1)
	older := poolEntry("p1", "/wt/older", 10)
	poolWrite(t, h.rt, newer, other, older)

	taken, err := poolTakeEntries(h.rt, "p1", 1, nil)
	if err != nil || len(taken) != 1 || taken[0].ID != older.ID || !taken[0].Busy {
		t.Fatalf("first take: %+v %v", taken, err)
	}
	taken, err = poolTakeEntries(h.rt, "p1", -1, nil)
	if err != nil || len(taken) != 1 || taken[0].ID != newer.ID {
		t.Fatalf("second take: %+v %v", taken, err)
	}
	if taken, _ = poolTakeEntries(h.rt, "p1", -1, nil); len(taken) != 0 {
		t.Fatalf("busy entries taken again: %+v", taken)
	}
	if got := poolRead(t, h.rt); len(got) != 3 || got[1].Busy {
		t.Fatalf("taken entries must stay as busy, others idle: %+v", got)
	}

	poolForget(h.rt, newer)
	got := poolRead(t, h.rt)
	if len(got) != 2 || got[0].ID != other.ID || got[1].ID != older.ID {
		t.Fatalf("after forget: %+v", got)
	}
}

func poolSetSettings(t *testing.T, p *cwProject, s *projects.ProjectWorktreePoolSettings) {
	t.Helper()
	data := p.h.load()
	data.FindProject("p1").WorktreePoolSettings = s
	p.h.save(data)
}

// Port of worktree_pool_reconcile_fills_and_trims.
func TestPoolReconcileFillsAndTrims(t *testing.T) {
	poolNoSchedule(t)
	p := newCWProject(t, false)
	writeFile(t, filepath.Join(p.repo, "jean.json"), `{"scripts":{"setup":"echo ready"}}`)
	gitT(t, p.repo, "add", "jean.json")
	gitT(t, p.repo, "commit", "-m", "jean.json")

	poolSetSettings(t, p, &projects.ProjectWorktreePoolSettings{Enabled: true, MinIdle: 1, MaxIdle: 2})
	poolReconcileProject(p.h.rt, "p1")
	entries := poolRead(t, p.h.rt)
	if len(entries) != 2 {
		t.Fatalf("want 2 entries, got %+v", entries)
	}
	for _, e := range entries {
		if e.Busy || filepath.Dir(e.Path) != p.worktreesDir || e.Branch != e.Name || e.BaseBranch != "main" {
			t.Fatalf("bad entry %+v", e)
		}
		if _, err := os.Stat(filepath.Join(e.Path, ".git")); err != nil {
			t.Fatalf("%s is not a checkout: %v", e.Path, err)
		}
		if e.SetupScript == nil || e.SetupSuccess == nil || !*e.SetupSuccess {
			t.Fatalf("setup not recorded: %+v", e)
		}
	}
	if got := decode[projects.WorktreePoolStatus](t, p.h.mustCall("get_worktree_pool_status", `{"projectId":"p1"}`)); got != (projects.WorktreePoolStatus{Idle: 2}) {
		t.Fatalf("status: %+v", got)
	}

	poolSetSettings(t, p, &projects.ProjectWorktreePoolSettings{Enabled: false, MinIdle: 1, MaxIdle: 2})
	poolReconcileProject(p.h.rt, "p1")
	if got := poolRead(t, p.h.rt); len(got) != 0 {
		t.Fatalf("disabled pool kept %+v", got)
	}
	for _, e := range entries {
		if _, err := os.Stat(e.Path); !os.IsNotExist(err) {
			t.Fatalf("%s not removed: %v", e.Path, err)
		}
		if branchExists(p.repo, e.Branch) {
			t.Fatalf("branch %s not deleted", e.Branch)
		}
	}
}

func TestPoolReconcileReplacesEntryOutsideWorktreesDir(t *testing.T) {
	poolNoSchedule(t)
	p := newCWProject(t, false)
	old := poolEntry("p1", poolMkdir(t, filepath.Join(t.TempDir(), "old-dir", "calm-otter")), 1)
	old.ProjectPath = p.repo
	poolWrite(t, p.h.rt, old)
	poolSetSettings(t, p, &projects.ProjectWorktreePoolSettings{Enabled: true, MinIdle: 1, MaxIdle: 1})

	poolReconcileProject(p.h.rt, "p1")

	got := poolRead(t, p.h.rt)
	if len(got) != 1 || got[0].ID == old.ID || filepath.Dir(got[0].Path) != p.worktreesDir {
		t.Fatalf("entries: %+v", got)
	}
	if _, err := os.Stat(old.Path); !os.IsNotExist(err) {
		t.Fatalf("old entry folder not removed: %v", err)
	}
}

func TestGetWorktreePoolStatus(t *testing.T) {
	h := newHarness(t)
	h.save(&projects.ProjectsData{Projects: []projects.Project{{ID: "p1", Name: "P", Path: "/repo"}}})
	busy := poolEntry("p1", "/wt/c", 3)
	busy.Busy = true
	poolWrite(t, h.rt, poolEntry("p1", "/wt/a", 1), poolEntry("p1", "/wt/b", 2), busy, poolEntry("p2", "/wt/d", 4))
	k := poolKey{h.rt, "p1"}
	poolAcquire(k)
	poolSetFilling(k, 3)
	t.Cleanup(func() { poolClearFill(k) })

	got := decode[projects.WorktreePoolStatus](t, h.mustCall("get_worktree_pool_status", `{"projectId":"p1"}`))
	if got != (projects.WorktreePoolStatus{Idle: 2, Filling: 3}) {
		t.Fatalf("status: %+v", got)
	}
	if _, err := h.call("get_worktree_pool_status", `{"projectId":"zz"}`); err == nil || err.Error() != "Project not found: zz" {
		t.Fatalf("unknown project: %v", err)
	}
	if _, err := h.call("get_worktree_pool_status", `{}`); err == nil || err.Error() != "Missing field: project_id" {
		t.Fatalf("missing id: %v", err)
	}
}

func TestRemoveProjectRequestsPoolReconcile(t *testing.T) {
	requests := poolNoSchedule(t)
	h := newHarness(t)
	h.save(&projects.ProjectsData{Projects: []projects.Project{{ID: "p1", Name: "P", Path: t.TempDir()}}})

	h.mustCall("remove_project", `{"projectId":"p1"}`)

	if got := requests(); !reflect.DeepEqual(got, []string{"p1"}) {
		t.Fatalf("requests: %v", got)
	}
}

// update_project_settings reaches the chatops maintainer through the hook.
func TestUpdateProjectSettingsRequestsPoolReconcile(t *testing.T) {
	requests := poolNoSchedule(t)
	h := newHarness(t)
	h.save(&projects.ProjectsData{Projects: []projects.Project{{ID: "p1", Name: "P", Path: t.TempDir()}}})

	h.mustCall("update_project_settings", `{"projectId":"p1","worktreePoolSettings":{"enabled":true,"min_idle":1,"max_idle":2}}`)

	if got := requests(); !reflect.DeepEqual(got, []string{"p1"}) {
		t.Fatalf("requests: %v", got)
	}
}

// Port of take_marks_entry_busy_and_second_take_gets_next,
// entry_outside_worktrees_dir_is_not_usable and release_makes_busy_entry_idle_again.
func TestPoolTakeAndRelease(t *testing.T) {
	poolNoSchedule(t)
	h := newHarness(t)
	dir := filepath.Join(t.TempDir(), "proj")
	newer := poolEntry("p1", poolMkdir(t, filepath.Join(dir, "newer")), 20)
	older := poolEntry("p1", poolMkdir(t, filepath.Join(dir, "older")), 10)
	outside := poolEntry("p1", poolMkdir(t, filepath.Join(t.TempDir(), "old-dir", "outside")), 1)
	other := poolEntry("p2", poolMkdir(t, filepath.Join(dir, "other")), 1)
	poolWrite(t, h.rt, newer, other, outside, older)

	if got := poolTake(h.rt, "p1", dir); got == nil || got.ID != older.ID || !got.Busy {
		t.Fatalf("first take: %+v", got)
	}
	second := poolTake(h.rt, "p1", dir)
	if second == nil || second.ID != newer.ID {
		t.Fatalf("second take: %+v", second)
	}
	if got := poolTake(h.rt, "p1", dir); got != nil {
		t.Fatalf("empty pool returned %+v", got)
	}
	// The outside entry is discarded in the background.
	deadline := time.Now().Add(10 * time.Second)
	for slices.ContainsFunc(poolRead(t, h.rt), func(e projects.PoolEntry) bool { return e.ID == outside.ID }) {
		if time.Now().After(deadline) {
			t.Fatal("entry outside the worktrees dir was not discarded")
		}
		time.Sleep(20 * time.Millisecond)
	}

	poolRelease(h.rt, *second)
	for _, e := range poolRead(t, h.rt) {
		if e.Busy != (e.ID == older.ID) {
			t.Fatalf("after release: %+v", e)
		}
	}
	if poolInWorktreesDir(poolEntry("p1", poolMkdir(t, filepath.Join(dir, "a", "b")), 1), dir) {
		t.Fatal("poolInWorktreesDir")
	}
}

// poolRepoWithEntry is a repo with two commits and a pool-like worktree
// calm-otter at the first one. It returns the entry and the second commit.
func poolRepoWithEntry(t *testing.T) (projects.PoolEntry, string) {
	t.Helper()
	repo := initRepo(t, filepath.Join(t.TempDir(), "repo"))
	first := gitT(t, repo, "rev-parse", "HEAD")
	commitFile(t, repo, "a.txt", "two")
	second := gitT(t, repo, "rev-parse", "HEAD")
	wt := filepath.Join(t.TempDir(), "calm-otter")
	gitT(t, repo, "worktree", "add", "-b", "calm-otter", wt, first)
	e := poolEntry("p1", wt, 1)
	e.ProjectPath = repo
	return e, second
}

// Port of prepare_taken_resets_to_start_point_and_renames and
// prepare_taken_keeps_branch_when_name_matches.
func TestPoolPrepareTaken(t *testing.T) {
	for _, name := range []string{"my-feature", "calm-otter"} {
		e, second := poolRepoWithEntry(t)
		got, err := poolPrepareTaken(e, name, second)
		if err != nil || got != name {
			t.Fatalf("%s: got %q, %v", name, got, err)
		}
		if head := gitT(t, e.Path, "rev-parse", "HEAD"); head != second {
			t.Fatalf("%s: HEAD %s, want %s", name, head, second)
		}
		if b := gitT(t, e.Path, "branch", "--show-current"); b != name {
			t.Fatalf("%s: branch %s", name, b)
		}
	}
}

// poolFilledProject is a project with the pool on and one ready entry.
func poolFilledProject(t *testing.T, jeanJSON string) (*cwProject, projects.PoolEntry, func() []string) {
	t.Helper()
	requests := poolNoSchedule(t)
	p := newCWProject(t, false)
	if jeanJSON != "" {
		commitFile(t, p.repo, "jean.json", jeanJSON)
	}
	poolSetSettings(t, p, &projects.ProjectWorktreePoolSettings{Enabled: true, MinIdle: 1, MaxIdle: 1})
	poolReconcileProject(p.h.rt, "p1")
	entries := poolRead(t, p.h.rt)
	if len(entries) != 1 {
		t.Fatalf("fill: %+v", entries)
	}
	return p, entries[0], requests
}

func TestCWCreateWorktreeTakesFromPool(t *testing.T) {
	p, entry, requests := poolFilledProject(t, "")
	pending := p.create(map[string]any{"customName": "feat-a"})
	wt := p.created()
	if wt.ID != pending.ID || wt.Path != entry.Path || wt.Branch != "feat-a" || wt.Name != "feat-a" {
		t.Fatalf("created = %+v (entry %s)", wt, entry.Path)
	}
	if b := gitT(t, entry.Path, "branch", "--show-current"); b != "feat-a" {
		t.Fatalf("branch = %s", b)
	}
	if got := poolRead(t, p.h.rt); len(got) != 0 {
		t.Fatalf("taken entry still in pool: %+v", got)
	}
	if !slices.Contains(requests(), "p1") {
		t.Fatal("no reconcile requested after create")
	}
}

func TestCWCreateWorktreeFromPoolRunsClaim(t *testing.T) {
	p, _, _ := poolFilledProject(t, `{"scripts":{"setup":"echo setup-ran","claim":"echo claim-ran"}}`)
	pending := p.create(map[string]any{"customName": "feat-b"})
	if wt := p.created(); deref(wt.SetupScript) != "echo claim-ran" || wt.SetupOutput != nil {
		t.Fatalf("created must announce a pending claim: %+v", wt)
	}
	done := decode[projects.WorktreeSetupCompleteEvent](t, p.h.waitEvent("worktree:setup_complete"))
	if !done.SetupSuccess || !strings.Contains(done.SetupOutput, "claim-ran") || done.SetupScript != "echo claim-ran" {
		t.Fatalf("setup_complete = %+v", done)
	}
	if got := p.stored(pending.ID); deref(got.SetupScript) != "echo claim-ran" || !strings.Contains(deref(got.SetupOutput), "claim-ran") {
		t.Fatalf("stored = %+v", got)
	}
}

func TestCWCreateWorktreeFromPoolKeepsSetupResult(t *testing.T) {
	p, entry, _ := poolFilledProject(t, `{"scripts":{"setup":"echo setup-ran"}}`)
	if !strings.Contains(deref(entry.SetupOutput), "setup-ran") {
		t.Fatalf("pool setup output: %+v", entry)
	}
	p.create(map[string]any{"customName": "feat-c"})
	wt := p.created()
	if deref(wt.SetupScript) != "echo setup-ran" || deref(wt.SetupOutput) != deref(entry.SetupOutput) || !deref(wt.SetupSuccess) {
		t.Fatalf("created must carry the pool's setup result: %+v", wt)
	}
	done := decode[projects.WorktreeSetupCompleteEvent](t, p.h.waitEvent("worktree:setup_complete"))
	if done.SetupOutput != deref(entry.SetupOutput) || !done.SetupSuccess {
		t.Fatalf("setup_complete = %+v", done)
	}
	time.Sleep(300 * time.Millisecond)
	if n := len(cwWaitEvents(p.h, "worktree:setup_complete", 1)); n != 1 {
		t.Fatalf("setup ran again: %d setup_complete events", n)
	}
}

func TestCWCreateWorktreeFromPoolBranchConflictReleases(t *testing.T) {
	p, entry, _ := poolFilledProject(t, "")
	gitT(t, p.repo, "branch", "taken")
	p.create(map[string]any{"customName": "taken"})
	exists := decode[projects.WorktreeBranchExistsEvent](t, p.h.waitEvent("worktree:branch_exists"))
	if exists.Branch != "taken" {
		t.Fatalf("branch_exists = %+v", exists)
	}
	if got := poolRead(t, p.h.rt); len(got) != 1 || got[0].ID != entry.ID || got[0].Busy {
		t.Fatalf("entry not idle again: %+v", got)
	}
}

func TestCWCreateWorktreeFromPoolPrepareFailureCreatesFresh(t *testing.T) {
	p, entry, _ := poolFilledProject(t, "")
	if err := os.RemoveAll(entry.Path); err != nil {
		t.Fatal(err)
	}
	p.create(map[string]any{"customName": "feat-d"})
	wt := p.created()
	if want := filepath.Join(p.worktreesDir, "feat-d"); wt.Path != want || wt.Branch != "feat-d" {
		t.Fatalf("created = %+v", wt)
	}
	if got := poolRead(t, p.h.rt); len(got) != 0 {
		t.Fatalf("broken entry not discarded: %+v", got)
	}
}

// A claim whose record cannot be saved is discarded: the discard must delete
// the renamed branch, not the pool's old one.
func TestCWCreateWorktreeFromPoolSaveFailureDeletesRenamedBranch(t *testing.T) {
	p, entry, _ := poolFilledProject(t, "")
	// Hold the records lock so the job waits in saveRecord, then make
	// projects.json (and its backups) unreadable.
	recordsMu.Lock()
	p.create(map[string]any{"customName": "feat-e"})
	files, err := filepath.Glob(filepath.Join(p.h.rt.DataDir, "projects.json*"))
	if err != nil || len(files) == 0 {
		recordsMu.Unlock()
		t.Fatalf("projects files: %v %v", files, err)
	}
	for _, f := range files {
		if err := os.WriteFile(f, []byte("{"), 0o644); err != nil {
			recordsMu.Unlock()
			t.Fatal(err)
		}
	}
	recordsMu.Unlock()
	p.createError()

	deadline := time.Now().Add(30 * time.Second)
	for len(poolRead(t, p.h.rt)) != 0 {
		if time.Now().After(deadline) {
			t.Fatalf("entry not discarded: %+v", poolRead(t, p.h.rt))
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := gitT(t, p.repo, "branch", "--list", "feat-e", entry.Branch); got != "" {
		t.Fatalf("branches left behind: %q", got)
	}
	if _, err := os.Stat(entry.Path); !os.IsNotExist(err) {
		t.Fatalf("checkout not removed: %v", err)
	}
}

// When the pooled worktree cannot be prepared, the fresh worktree gets the
// same conflict checks as a create without the pool.
func TestCWCreateWorktreeFromPoolPrepareFailureChecksConflicts(t *testing.T) {
	t.Run("path exists", func(t *testing.T) {
		p, entry, _ := poolFilledProject(t, "")
		if err := os.RemoveAll(entry.Path); err != nil {
			t.Fatal(err)
		}
		taken := filepath.Join(p.worktreesDir, "feat-f")
		writeFile(t, filepath.Join(taken, "keep.txt"), "x")
		p.create(map[string]any{"customName": "feat-f"})
		exists := decode[projects.WorktreePathExistsEvent](t, p.h.waitEvent("worktree:path_exists"))
		if exists.Path != taken {
			t.Fatalf("path_exists = %+v", exists)
		}
	})
	t.Run("auto-fix renames", func(t *testing.T) {
		p, entry, _ := poolFilledProject(t, "")
		if err := os.RemoveAll(entry.Path); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(p.worktreesDir, "feat-g", "keep.txt"), "x")
		p.create(map[string]any{"customName": "feat-g", "origin": "auto_fix"})
		wt := p.created()
		if !strings.HasPrefix(wt.Name, "feat-g-") || wt.Branch != wt.Name || wt.Path != filepath.Join(p.worktreesDir, wt.Name) {
			t.Fatalf("created = %+v", wt)
		}
	})
}
