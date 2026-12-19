package chatops

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/coollabsio/jean/internal/chat/store"
	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/platform"
	"github.com/coollabsio/jean/internal/preferences"
	"github.com/coollabsio/jean/internal/projects"
)

// Port of purges_sessions_deleted_over_thirty_days_ago_and_keeps_recent_ones.
func TestLCCleanupDeletedItemsPurgesOldClosedSessions(t *testing.T) {
	h := newHarness(t)
	h.save(&projects.ProjectsData{Worktrees: []projects.Worktree{{
		ID: "wt-1", ProjectID: "project", Name: "base", Path: t.TempDir(), Branch: "main",
		CreatedAt: 1, SessionType: projects.SessionBase,
	}}})
	now := core.NowSecs()
	oldID := lcAddSession(t, h.rt, "wt-1", "old", 0, core.Ptr(now-31*86400))
	youngID := lcAddSession(t, h.rt, "wt-1", "young", 0, core.Ptr(now-86400))
	oldDir, youngDir := lcSessionDir(t, h.rt, oldID), lcSessionDir(t, h.rt, youngID)
	if !platform.Exists(filepath.Join(oldDir, "metadata.json")) {
		t.Fatal("fixture metadata missing")
	}

	result := decode[CleanupResult](t, h.mustCall("cleanup_deleted_items", `{}`))
	if result.DeletedSessions != 1 || result.DeletedWorktrees != 0 {
		t.Fatalf("result %+v", result)
	}
	index, err := store.LoadIndex(h.rt, "wt-1")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, s := range index.Sessions {
		ids = append(ids, s.ID)
	}
	if !reflect.DeepEqual(ids, []string{youngID}) {
		t.Fatalf("index sessions %v, want [%s]", ids, youngID)
	}
	if platform.Exists(oldDir) {
		t.Error("purged session data dir still exists")
	}
	if !platform.Exists(filepath.Join(youngDir, "metadata.json")) {
		t.Error("young session purged")
	}
}

// Worktrees an older Jean archived go once they pass the retention window:
// record, checkout, branch and sessions. Younger ones stay.
func TestLCCleanupDeletedItemsDrainsLegacyArchivedWorktrees(t *testing.T) {
	f := newLCFixture(t, func(w *projects.Worktree) { w.ArchivedAt = core.Ptr(core.NowSecs() - 40*86400) })
	recent := filepath.Join(filepath.Dir(f.checkout), "recent")
	if err := createWorktree(f.repo, recent, "recent", "main"); err != nil {
		t.Fatal(err)
	}
	data := f.h.load()
	data.AddWorktree(projects.Worktree{ID: "wt-recent", ProjectID: "p1", Name: "recent", Path: recent, Branch: "recent", ArchivedAt: core.Ptr(core.NowSecs() - 5*86400)})
	f.h.save(data)
	sessionDir := lcSessionDir(t, f.h.rt, lcAddSession(t, f.h.rt, "wt", "s", 0, nil))

	raw := f.h.mustCall("cleanup_deleted_items", `null`)
	result := decode[CleanupResult](t, raw)
	if result.DeletedWorktrees != 1 {
		t.Fatalf("result %s", raw)
	}
	if want := `{"deleted_worktrees":1,"deleted_sessions":0,"deleted_contexts":0,"deleted_orphan_indexes":0}`; raw != want {
		t.Fatalf("result %s, want %s", raw, want)
	}
	after := f.h.load()
	if after.FindWorktree("wt") != nil || after.FindWorktree("wt-recent") == nil {
		t.Fatal("wrong worktrees drained")
	}
	if platform.Exists(f.checkout) || f.branchExists("feature") {
		t.Error("expired checkout or branch kept")
	}
	if !platform.Exists(recent) || !f.branchExists("recent") {
		t.Error("recent archived worktree removed")
	}
	if platform.Exists(sessionDir) || platform.Exists(lcIndexPath(t, f.h.rt, "wt")) {
		t.Error("expired worktree's sessions kept")
	}
	if !platform.Exists(filepath.Join(f.repo, "README")) {
		t.Error("project checkout damaged")
	}
}

func lcSaveArchiveRetention(t *testing.T, h *harness, days uint32) {
	t.Helper()
	p := preferences.Default()
	p.ArchiveRetentionDays = days
	if err := preferences.Save(context.Background(), h.rt, p); err != nil {
		t.Fatal(err)
	}
}

func TestLCCleanupDeletedItemsUsesArchiveRetentionDays(t *testing.T) {
	f := newLCFixture(t, func(w *projects.Worktree) { w.ArchivedAt = core.Ptr(core.NowSecs() - 5*86400) })
	lcSaveArchiveRetention(t, f.h, 3)

	result := decode[CleanupResult](t, f.h.mustCall("cleanup_deleted_items", `null`))
	if result.DeletedWorktrees != 1 || f.h.load().FindWorktree("wt") != nil {
		t.Fatalf("archived worktree older than the retention kept: %+v", result)
	}
}

func TestLCCleanupDeletedItemsKeepsArchivedWhenRetentionZero(t *testing.T) {
	f := newLCFixture(t, func(w *projects.Worktree) { w.ArchivedAt = core.Ptr(core.NowSecs() - 365*86400) })
	lcSaveArchiveRetention(t, f.h, 0)

	result := decode[CleanupResult](t, f.h.mustCall("cleanup_deleted_items", `null`))
	if result.DeletedWorktrees != 0 || f.h.load().FindWorktree("wt") == nil || !platform.Exists(f.checkout) {
		t.Fatalf("retention 0 must keep archived worktrees: %+v", result)
	}
}

// A worktree restored after the purge took its snapshot is kept: record,
// checkout and branch. Its runs are not cancelled.
func TestLCCleanupDeletedItemsSkipsWorktreeRestoredDuringPurge(t *testing.T) {
	f := newLCFixture(t, func(w *projects.Worktree) { w.ArchivedAt = core.Ptr(core.NowSecs() - 40*86400) })
	var cancelled []string
	projects.CancelWorktreeProcesses = func(_ *core.Runtime, id string) { cancelled = append(cancelled, id) }
	lcBeforePurgeLock = func(id string) {
		data := f.h.load()
		data.FindWorktree(id).ArchivedAt = nil
		f.h.save(data)
	}
	t.Cleanup(func() {
		projects.CancelWorktreeProcesses = nil
		lcBeforePurgeLock = func(string) {}
	})

	result := decode[CleanupResult](t, f.h.mustCall("cleanup_deleted_items", `null`))
	if result.DeletedWorktrees != 0 {
		t.Fatalf("result %+v", result)
	}
	if f.h.load().FindWorktree("wt") == nil || !platform.Exists(f.checkout) || !f.branchExists("feature") {
		t.Fatal("restored worktree purged")
	}
	if len(cancelled) != 0 {
		t.Fatalf("cancelled %v", cancelled)
	}
}

// A purge that deletes a worktree cancels its runs and tells clients to
// refresh the project and archived lists.
func TestLCCleanupDeletedItemsCancelsRunsAndInvalidates(t *testing.T) {
	f := newLCFixture(t, func(w *projects.Worktree) { w.ArchivedAt = core.Ptr(core.NowSecs() - 40*86400) })
	var cancelled []string
	projects.CancelWorktreeProcesses = func(_ *core.Runtime, id string) { cancelled = append(cancelled, id) }
	t.Cleanup(func() { projects.CancelWorktreeProcesses = nil })

	result := decode[CleanupResult](t, f.h.mustCall("cleanup_deleted_items", `null`))
	if result.DeletedWorktrees != 1 {
		t.Fatalf("result %+v", result)
	}
	if !reflect.DeepEqual(cancelled, []string{"wt"}) {
		t.Fatalf("cancelled %v, want [wt]", cancelled)
	}
	if ev := f.h.waitEvent("cache:invalidate"); !strings.Contains(ev, `"projects"`) {
		t.Fatalf("event %s", ev)
	}
}
