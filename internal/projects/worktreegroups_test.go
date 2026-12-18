package projects

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/coollabsio/jean/internal/core"
)

// groupFixture saves projects "p" and "other"; worktrees "a", "b" and
// "robot" (auto_fix) in "p", "x" in "other", and folder "f". Real dirs, so the
// loader keeps them and adds a base session to "p" and "other".
func groupFixture(t *testing.T, groups []WorktreeGroup) *harness {
	t.Helper()
	h := newHarness(t)
	root := t.TempDir()
	dir := func(name string) string {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	wt := func(id, projectID string, order uint32) Worktree {
		return Worktree{ID: id, ProjectID: projectID, Name: id, Path: dir("wt-" + id), Branch: id, CreatedAt: 1, Order: order}
	}
	robot := wt("robot", "p", 4)
	robot.Origin = core.Ptr(OriginAutoFix)
	h.save(&ProjectsData{
		Projects: []Project{
			{ID: "p", Name: "p", Path: dir("repo-p"), DefaultBranch: "main", AddedAt: 1, WorktreeGroups: groups},
			{ID: "other", Name: "other", Path: dir("repo-other"), DefaultBranch: "main", AddedAt: 1},
			{ID: "f", Name: "f", IsFolder: true, AddedAt: 1},
		},
		Worktrees: []Worktree{wt("a", "p", 1), wt("b", "p", 2), wt("x", "other", 7), robot},
	})
	h.load() // adds the base sessions
	h.takeEvents()
	return h
}

func (h *harness) groups() []WorktreeGroup {
	h.t.Helper()
	groups := slices.Clone(h.load().FindProject("p").WorktreeGroups)
	slices.SortFunc(groups, func(x, y WorktreeGroup) int { return int(x.Order) - int(y.Order) })
	return groups
}

func (h *harness) worktree(id string) Worktree {
	h.t.Helper()
	w := h.load().FindWorktree(id)
	if w == nil {
		h.t.Fatalf("worktree %s not found", id)
	}
	return *w
}

func (h *harness) baseID(projectID string) string {
	h.t.Helper()
	w := h.load().FindBaseSession(projectID)
	if w == nil {
		h.t.Fatalf("no base session for %s", projectID)
	}
	return w.ID
}

func (h *harness) mustFail(cmd, args, wantErr string) {
	h.t.Helper()
	_, err := h.call(cmd, args)
	if err == nil || !strings.Contains(err.Error(), wantErr) {
		h.t.Fatalf("%s %s: err = %v, want %q", cmd, args, err, wantErr)
	}
}

func groupID(w Worktree) string {
	if w.GroupID == nil {
		return ""
	}
	return *w.GroupID
}

func decodeGroup(t *testing.T, out string) WorktreeGroup {
	t.Helper()
	var g WorktreeGroup
	if err := json.Unmarshal([]byte(out), &g); err != nil {
		t.Fatal(err)
	}
	return g
}

func TestWorktreeGroupNameRules(t *testing.T) {
	cases := []struct {
		in, want, err string
	}{
		{in: "  Bugs ", want: "Bugs"},
		{in: "   ", err: "Group name cannot be empty"},
		{in: "", err: "Group name cannot be empty"},
		{in: strings.Repeat("é", 60), want: strings.Repeat("é", 60)},
		{in: strings.Repeat("é", 61), err: "Group name cannot be longer than 60 characters"},
		{in: strings.Repeat("x", 61), err: "Group name cannot be longer than 60 characters"},
	}
	for _, c := range cases {
		got, err := normalizeWorktreeGroupName(c.in)
		if c.err != "" {
			if err == nil || err.Error() != c.err {
				t.Errorf("%q: err = %v, want %q", c.in, err, c.err)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%q: got %q, %v; want %q", c.in, got, err, c.want)
		}
	}
}

func TestWorktreeGroupCreateDedupesNamesAndSetsOrder(t *testing.T) {
	h := groupFixture(t, nil)
	first := decodeGroup(t, h.mustCall("create_worktree_group", `{"projectId":"p","name":"  Bugs "}`))
	second := decodeGroup(t, h.mustCall("create_worktree_group", `{"projectId":"p","name":"bugs"}`))
	third := decodeGroup(t, h.mustCall("create_worktree_group", `{"projectId":"p","name":"Bugs"}`))
	if first.Name != "Bugs" || first.Order != 0 || second.Name != "bugs (2)" || second.Order != 1 || third.Name != "Bugs (3)" || third.Order != 2 {
		t.Fatalf("groups = %+v %+v %+v", first, second, third)
	}
	if first.ID == "" || first.ID == second.ID {
		t.Fatalf("ids = %q %q", first.ID, second.ID)
	}
	if got := h.groups(); !reflect.DeepEqual(got, []WorktreeGroup{first, second, third}) {
		t.Fatalf("saved groups = %+v", got)
	}

	h.mustFail("create_worktree_group", `{"projectId":"p","name":"   "}`, "Group name cannot be empty")
	h.mustFail("create_worktree_group", argsJSON(t, map[string]string{"projectId": "p", "name": strings.Repeat("x", 61)}), "longer than 60")
	h.mustCall("create_worktree_group", argsJSON(t, map[string]string{"projectId": "p", "name": strings.Repeat("é", 60)}))
	h.mustFail("create_worktree_group", `{"projectId":"missing","name":"G"}`, "Project not found: missing")
	h.mustFail("create_worktree_group", `{"projectId":"f","name":"G"}`, "Folders cannot have worktree groups")
}

func TestWorktreeGroupRenameDedupesAgainstOtherGroups(t *testing.T) {
	h := groupFixture(t, []WorktreeGroup{{ID: "g1", Name: "Bugs", Order: 0}, {ID: "g2", Name: "Features", Order: 1}})
	if got := decodeGroup(t, h.mustCall("rename_worktree_group", `{"projectId":"p","groupId":"g1","name":"BUGS"}`)); got != (WorktreeGroup{ID: "g1", Name: "BUGS", Order: 0}) {
		t.Fatalf("rename itself = %+v", got)
	}
	renamed := decodeGroup(t, h.mustCall("rename_worktree_group", `{"projectId":"p","groupId":"g2","name":" bugs "}`))
	if renamed != (WorktreeGroup{ID: "g2", Name: "bugs (2)", Order: 1}) {
		t.Fatalf("rename dedupe = %+v", renamed)
	}
	if got := h.groups(); !reflect.DeepEqual(got, []WorktreeGroup{{ID: "g1", Name: "BUGS", Order: 0}, renamed}) {
		t.Fatalf("saved groups = %+v", got)
	}
	h.mustFail("rename_worktree_group", `{"projectId":"p","groupId":"nope","name":"X"}`, "Worktree group not found: nope")
}

func TestWorktreeGroupDeleteClearsMembersAndMissingIsOK(t *testing.T) {
	h := groupFixture(t, []WorktreeGroup{{ID: "g1", Name: "Bugs", Order: 0}, {ID: "g2", Name: "Features", Order: 1}})
	data := h.load()
	data.FindWorktree("a").GroupID = core.Ptr("g1")
	data.FindWorktree("b").GroupID = core.Ptr("g2")
	data.FindWorktree("x").GroupID = core.Ptr("g1") // stale id in another project
	h.save(data)

	h.mustCall("delete_worktree_group", `{"projectId":"p","groupId":"g1"}`)
	if got := h.groups(); !reflect.DeepEqual(got, []WorktreeGroup{{ID: "g2", Name: "Features", Order: 1}}) {
		t.Fatalf("groups = %+v", got)
	}
	if groupID(h.worktree("a")) != "" || groupID(h.worktree("b")) != "g2" || groupID(h.worktree("x")) != "g1" {
		t.Fatalf("group ids a=%q b=%q x=%q", groupID(h.worktree("a")), groupID(h.worktree("b")), groupID(h.worktree("x")))
	}
	h.mustCall("delete_worktree_group", `{"projectId":"p","groupId":"g1"}`)
	h.mustFail("delete_worktree_group", `{"projectId":"missing","groupId":"g1"}`, "Project not found")
}

func TestWorktreeGroupReorderWithDuplicatesAndUnlistedGroups(t *testing.T) {
	h := groupFixture(t, []WorktreeGroup{
		{ID: "g1", Name: "One", Order: 0}, {ID: "g2", Name: "Two", Order: 1},
		{ID: "g3", Name: "Three", Order: 2}, {ID: "g4", Name: "Four", Order: 3},
	})
	h.mustCall("reorder_worktree_groups", `{"projectId":"p","groupIds":["g3","g1","g3"]}`)
	var got []string
	for _, g := range h.groups() {
		got = append(got, g.ID)
	}
	if !slices.Equal(got, []string{"g3", "g1", "g2", "g4"}) {
		t.Fatalf("order = %v", got)
	}
	for i, g := range h.groups() {
		if g.Order != uint32(i) {
			t.Fatalf("group %s order %d, want %d", g.ID, g.Order, i)
		}
	}

	before := h.groups()
	h.mustFail("reorder_worktree_groups", `{"projectId":"p","groupIds":["g2","zz"]}`, "Worktree group not found: zz")
	if !reflect.DeepEqual(h.groups(), before) {
		t.Fatal("failed reorder changed the groups")
	}
}

func TestWorktreeGroupMoveWithAndWithoutOrder(t *testing.T) {
	h := groupFixture(t, []WorktreeGroup{{ID: "g1", Name: "Bugs", Order: 0}})
	base := h.baseID("p")

	h.mustCall("move_worktree_to_group", `{"projectId":"p","worktreeId":"b","groupId":"g1"}`)
	if groupID(h.worktree("b")) != "g1" || h.worktree("a").Order != 1 || h.worktree("b").Order != 2 {
		t.Fatalf("move without order: b=%+v a=%+v", h.worktree("b"), h.worktree("a"))
	}

	h.mustCall("move_worktree_to_group", argsJSON(t, map[string]any{
		"projectId": "p", "worktreeId": "a", "groupId": "g1",
		"worktreeIds": []string{base, "b", "a", "x"},
	}))
	if groupID(h.worktree("a")) != "g1" {
		t.Fatal("a not moved")
	}
	if h.worktree(base).Order != 0 || h.worktree("b").Order != 1 || h.worktree("a").Order != 2 {
		t.Fatalf("order base=%d b=%d a=%d", h.worktree(base).Order, h.worktree("b").Order, h.worktree("a").Order)
	}
	// Another project's worktree in worktreeIds is skipped.
	if x := h.worktree("x"); x.Order != 7 || x.GroupID != nil {
		t.Fatalf("x = %+v", x)
	}

	h.mustCall("move_worktree_to_group", `{"projectId":"p","worktreeId":"a","groupId":null}`)
	if h.worktree("a").GroupID != nil {
		t.Fatal("a not ungrouped")
	}
}

func TestWorktreeGroupMoveRejectsInvalidTargets(t *testing.T) {
	h := groupFixture(t, []WorktreeGroup{{ID: "g1", Name: "Bugs", Order: 0}})
	base := h.baseID("p")
	move := func(projectID, worktreeID, groupID, wantErr string) {
		h.t.Helper()
		h.mustFail("move_worktree_to_group", argsJSON(t, map[string]string{"projectId": projectID, "worktreeId": worktreeID, "groupId": groupID}), wantErr)
	}
	move("p", "x", "g1", "Worktree not found in project: x")
	move("p", base, "g1", "The base session cannot be put in a group")
	move("p", "robot", "g1", "Auto-fix worktrees cannot be put in a group")
	move("p", "a", "zz", "Worktree group not found: zz")
	move("other", "x", "g1", "Worktree group not found: g1")
	move("f", "a", "g1", "Folders cannot have worktree groups")
	for _, id := range []string{"x", "a", "robot"} {
		if w := h.worktree(id); w.GroupID != nil {
			t.Fatalf("%s group = %q", id, *w.GroupID)
		}
	}
}

func TestWorktreeGroupCommandsInvalidateProjects(t *testing.T) {
	h := groupFixture(t, []WorktreeGroup{{ID: "g1", Name: "Bugs", Order: 0}})
	for _, c := range []struct{ cmd, args string }{
		{"create_worktree_group", `{"projectId":"p","name":"New"}`},
		{"rename_worktree_group", `{"projectId":"p","groupId":"g1","name":"Renamed"}`},
		{"reorder_worktree_groups", `{"projectId":"p","groupIds":["g1"]}`},
		{"move_worktree_to_group", `{"projectId":"p","worktreeId":"a","groupId":"g1","worktreeIds":["a"]}`},
		{"delete_worktree_group", `{"projectId":"p","groupId":"g1"}`},
	} {
		h.mustCall(c.cmd, c.args)
		if events := h.takeEvents(); !slices.Contains(events, projectsInvalidated) {
			t.Errorf("%s events = %v", c.cmd, events)
		}
	}
}
