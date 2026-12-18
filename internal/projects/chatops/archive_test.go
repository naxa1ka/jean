package chatops

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/projects"
)

// arSave stores project p1 with a worktree wt and a base session base.
func arSave(t *testing.T, h *harness) {
	t.Helper()
	h.save(&projects.ProjectsData{
		Projects: []projects.Project{{ID: "p1", Name: "proj", Path: t.TempDir(), DefaultBranch: "main"}},
		Worktrees: []projects.Worktree{
			{ID: "wt", ProjectID: "p1", Name: "feature", Path: t.TempDir(), Branch: "feature", CreatedAt: 1},
			{ID: "base", ProjectID: "p1", Name: "main", Path: t.TempDir(), Branch: "main", CreatedAt: 1,
				SessionType: projects.SessionBase},
		},
	})
}

// arHasEvent reports whether an event starts with prefix and contains part.
func arHasEvent(h *harness, prefix string, part ...string) bool {
	for _, e := range h.eventsSnapshot() {
		if strings.HasPrefix(e, prefix) && (len(part) == 0 || strings.Contains(e, part[0])) {
			return true
		}
	}
	return false
}

func TestARArchiveAndUnarchive(t *testing.T) {
	h := newHarness(t)
	arSave(t, h)
	var cancelled []string
	old := projects.CancelWorktreeProcesses
	projects.CancelWorktreeProcesses = func(_ *core.Runtime, id string) { cancelled = append(cancelled, id) }
	t.Cleanup(func() { projects.CancelWorktreeProcesses = old })

	if out := h.mustCall("archive_worktree", `{"worktreeId":"wt"}`); out != "null" {
		t.Fatalf("archive result = %s", out)
	}
	if w := h.load().FindWorktree("wt"); w == nil || w.ArchivedAt == nil {
		t.Fatalf("stored = %+v", w)
	}
	if len(cancelled) != 1 || cancelled[0] != "wt" {
		t.Fatalf("cancelled = %v", cancelled)
	}
	if !arHasEvent(h, `worktree:archived {"id":"wt","project_id":"p1"}`) {
		t.Fatalf("no worktree:archived event: %v", h.eventsSnapshot())
	}
	if !arHasEvent(h, "cache:invalidate", "projects") {
		t.Fatalf("no projects cache invalidation: %v", h.eventsSnapshot())
	}
	list := decode[[]projects.Worktree](t, h.mustCall("list_archived_worktrees", `null`))
	if len(list) != 1 || list[0].ID != "wt" {
		t.Fatalf("archived list = %+v", list)
	}

	restored := decode[projects.Worktree](t, h.mustCall("unarchive_worktree", `{"worktreeId":"wt"}`))
	if restored.ID != "wt" || restored.ArchivedAt != nil {
		t.Fatalf("restored = %+v", restored)
	}
	if !arHasEvent(h, "worktree:unarchived ") {
		t.Fatalf("no worktree:unarchived event: %v", h.eventsSnapshot())
	}
	if out := h.mustCall("list_archived_worktrees", `null`); out != "[]" {
		t.Fatalf("archived list after restore = %s", out)
	}
}

func TestARArchiveErrors(t *testing.T) {
	h := newHarness(t)
	arSave(t, h)
	h.mustCall("archive_worktree", `{"worktreeId":"wt"}`)
	cases := []struct{ cmd, args, want string }{
		{"archive_worktree", `{"worktreeId":"wt"}`, "Worktree is already archived"},
		{"archive_worktree", `{"worktreeId":"base"}`, "Base sessions cannot be archived."},
		{"archive_worktree", `{"worktreeId":"nope"}`, "Worktree not found: nope"},
		{"unarchive_worktree", `{"worktreeId":"base"}`, "Worktree is not archived"},
		{"archive_worktree", `{}`, "worktree_id"},
	}
	for _, c := range cases {
		_, err := h.call(c.cmd, c.args)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %s: err = %v, want %q", c.cmd, c.args, err, c.want)
		}
	}
}

func TestARUnarchiveRefusesMissingFolder(t *testing.T) {
	h := newHarness(t)
	h.save(&projects.ProjectsData{
		Projects: []projects.Project{{ID: "p1", Name: "proj", Path: t.TempDir(), DefaultBranch: "main"}},
		Worktrees: []projects.Worktree{{ID: "wt", ProjectID: "p1", Name: "feature",
			Path: filepath.Join(t.TempDir(), "gone"), Branch: "feature", CreatedAt: core.NowSecs(),
			ArchivedAt: core.Ptr(uint64(1))}},
	})
	_, err := h.call("unarchive_worktree", `{"worktreeId":"wt"}`)
	if err == nil || !strings.HasPrefix(err.Error(), "Git worktree directory no longer exists") {
		t.Fatalf("err = %v", err)
	}
	if w := h.load().FindWorktree("wt"); w == nil || w.ArchivedAt == nil {
		t.Fatalf("record must stay archived: %+v", w)
	}
}
