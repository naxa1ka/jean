package planqueue

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// Ports the tests of jean-core/src/plan_queue/files.rs and
// the model pin / sid path tests of scheduler.rs.

func touch(t *testing.T, path string) {
	t.Helper()
	writeFile(t, path, "x")
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestPlanNamesAreValidated(t *testing.T) {
	for _, ok := range []string{"001-core.md", "plan.MD", "a b.md", "x.y.md"} {
		if err := validatePlanName(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "core", "core.txt", "a/b.md", `a\b.md`, "../x.md", "a..b.md", "C:x.md", ".hidden.md", ".md"} {
		if validatePlanName(bad) == nil {
			t.Errorf("%q: want error", bad)
		}
	}
	for name, want := range map[string]string{
		"":     "plan name is empty",
		"a/b":  "invalid plan name: a/b",
		"core": "plan name must end in .md: core",
	} {
		if err := validatePlanName(name); err == nil || err.Error() != want {
			t.Errorf("%q: got %v, want %q", name, err, want)
		}
	}
}

func TestListBucketReturnsSortedMdFilesOnly(t *testing.T) {
	dir := t.TempDir()
	if got := listBucket(filepath.Join(dir, "missing")); len(got) != 0 {
		t.Fatalf("missing: %v", got)
	}
	for _, n := range []string{"002-b.md", "001-a.MD", "001-a.md.sid.txt", ".gitkeep"} {
		touch(t, filepath.Join(dir, n))
	}
	if err := os.MkdirAll(filepath.Join(dir, "done.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, want := listBucket(dir), []string{"001-a.MD", "002-b.md"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestOnlyMdFilesAreBlockerMarkers(t *testing.T) {
	dir := t.TempDir()
	if hasBlockerMarker(dir) {
		t.Fatal("empty dir blocks")
	}
	blocked := filepath.Join(dir, ".jean", "blocked")
	touch(t, filepath.Join(blocked, ".gitkeep"))
	touch(t, filepath.Join(blocked, "notes.txt"))
	if hasBlockerMarker(dir) {
		t.Fatal("non-md file blocks")
	}
	touch(t, filepath.Join(blocked, "BLOCKED-01.md"))
	if !hasBlockerMarker(dir) {
		t.Fatal("md file does not block")
	}
}

func TestMoveIntoCreatesTheFolder(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "001-a.md")
	touch(t, src)
	dest, err := moveInto(src, filepath.Join(dir, "done"))
	if err != nil {
		t.Fatal(err)
	}
	if dest != filepath.Join(dir, "done", "001-a.md") || !exists(dest) || exists(src) {
		t.Fatalf("dest=%s exists=%v srcExists=%v", dest, exists(dest), exists(src))
	}
}

// The source is gone but a plan is already at the destination: the move
// fails and the plan at the destination stays.
func TestMoveIntoKeepsDestWhenSourceIsGone(t *testing.T) {
	dir := t.TempDir()
	done := filepath.Join(dir, "done")
	dest := filepath.Join(done, "001-a.md")
	writeFile(t, dest, "kept")
	if _, err := moveInto(filepath.Join(dir, "001-a.md"), done); err == nil {
		t.Fatal("move of a missing source succeeded")
	}
	b, err := os.ReadFile(dest)
	if err != nil || string(b) != "kept" {
		t.Fatalf("dest lost: %q %v", b, err)
	}
}

// copyFile never overwrites a file it did not create.
func TestCopyFileDoesNotOverwrite(t *testing.T) {
	dir := t.TempDir()
	src, dest := filepath.Join(dir, "a.md"), filepath.Join(dir, "b.md")
	writeFile(t, src, "new")
	writeFile(t, dest, "kept")
	created, err := copyFile(src, dest)
	if err == nil || created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	if b, _ := os.ReadFile(dest); string(b) != "kept" {
		t.Fatalf("dest overwritten: %q", b)
	}
}

// A move never replaces a plan already at the destination.
func TestMoveIntoRefusesAnExistingDest(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "running", "001-a.md")
	writeFile(t, src, "new")
	dest := filepath.Join(dir, "001-a.md")
	writeFile(t, dest, "kept")
	if _, err := moveInto(src, dir); err == nil {
		t.Fatal("move over an existing plan succeeded")
	}
	if b, _ := os.ReadFile(dest); string(b) != "kept" {
		t.Fatalf("dest overwritten: %q", b)
	}
	if b, _ := os.ReadFile(src); string(b) != "new" {
		t.Fatalf("source lost: %q", b)
	}
}

func TestClaimAtomicFailsWhenSourceIsGone(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "001-a.md")
	touch(t, src)
	running := filepath.Join(dir, "running")
	dest, err := claimAtomic(src, running)
	if err != nil || !exists(dest) {
		t.Fatalf("first claim: %v", err)
	}
	// A second runner tries to claim the same file.
	if _, err := claimAtomic(src, running); err == nil {
		t.Fatal("second claim succeeded")
	}
	if !exists(dest) {
		t.Fatal("claimed file is gone")
	}
}

func TestNextPrefixIsMaxPlusOne(t *testing.T) {
	dir := t.TempDir()
	if got := nextPrefix(filepath.Join(dir, "missing")); got != "001" {
		t.Fatalf("missing: %s", got)
	}
	// Quirk kept from jean-queue: a name without digits counts as -1.
	notesOnly := filepath.Join(dir, "notes-only")
	touch(t, filepath.Join(notesOnly, "notes.md"))
	if got := nextPrefix(notesOnly); got != "000" {
		t.Fatalf("notes only: %s", got)
	}
	touch(t, filepath.Join(dir, "003-c.md"))
	touch(t, filepath.Join(dir, "010-d.md"))
	touch(t, filepath.Join(dir, "notes.md"))
	// Plans in other buckets do not count.
	touch(t, filepath.Join(dir, "done", "050-x.md"))
	if got := nextPrefix(dir); got != "011" {
		t.Fatalf("got %s", got)
	}
	// Running plans count.
	touch(t, filepath.Join(dir, "running", "020-r.md"))
	if got := nextPrefix(dir); got != "021" {
		t.Fatalf("with running: got %s", got)
	}
}

func TestSlugifyMatchesJeanQueue(t *testing.T) {
	for in, want := range map[string]string{
		"  My Plan: UI/Check!  ": "my-plan-ui-check",
		"core_v2.1":              "core_v2.1",
		"--a--":                  "a",
		"Plän":                   "pl-n",
		"":                       "plan",
		"!!!":                    "plan",
	} {
		if got := slugify(in); got != want {
			t.Errorf("slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSidFileParsesNodeRunnerClaim(t *testing.T) {
	text := "sessionId=abc-123\nat=2026-11-15T10:00:00.000Z\nworktree=C:\\jean\\p\\wt=1\nhead=deadbeef\n"
	sid, err := parseSidFile(text)
	if err != nil {
		t.Fatal(err)
	}
	want := sidFile{sessionID: "abc-123", at: "2026-11-15T10:00:00.000Z", worktree: `C:\jean\p\wt=1`, head: "deadbeef"}
	if sid != want {
		t.Fatalf("got %+v, want %+v", sid, want)
	}
	if sid.String() != text {
		t.Fatalf("round trip: %q", sid.String())
	}
}

func TestSidFileParsesNodeRunnerFailure(t *testing.T) {
	sid, err := parseSidFile("sessionId=s1\r\nat=2026-11-15T10:00:00.000Z\r\nreason=no new commit on worktree HEAD\r\n")
	if err != nil {
		t.Fatal(err)
	}
	if sid.reason != "no new commit on worktree HEAD" || sid.worktree != "" {
		t.Fatalf("got %+v", sid)
	}
	if want := "sessionId=s1\nat=2026-11-15T10:00:00.000Z\nreason=no new commit on worktree HEAD\n"; sid.String() != want {
		t.Fatalf("got %q", sid.String())
	}
}

func TestSidFileRoundTripsThePhaseKeys(t *testing.T) {
	text := "sessionId=plan-s\nat=t\nhead=h0\nphase=fix\nphaseSid=fix-s\nphaseHead=h1\n"
	sid, err := parseSidFile(text)
	if err != nil {
		t.Fatal(err)
	}
	if sid.phase != "fix" || sid.phaseSid != "fix-s" || sid.phaseHead != "h1" {
		t.Fatalf("got %+v", sid)
	}
	if sid.String() != text {
		t.Fatalf("round trip: %q", sid.String())
	}
}

func TestSidFileWithPhaseKeysKeepsSessionAndHead(t *testing.T) {
	// What an older reader looks at: sessionId and head keep their meaning.
	sid, err := parseSidFile("sessionId=plan-s\nat=t\nhead=h0\nphase=triage\nphaseSid=t-s\n")
	if err != nil {
		t.Fatal(err)
	}
	if sid.sessionID != "plan-s" || sid.head != "h0" {
		t.Fatalf("got %+v", sid)
	}
	// A Node runner file has none of the new keys.
	node, err := parseSidFile("sessionId=s\nat=t\nhead=h\n")
	if err != nil {
		t.Fatal(err)
	}
	if node.phase != "" || node.phaseSid != "" || node.phaseHead != "" {
		t.Fatalf("got %+v", node)
	}
}

func TestSidFileTreatsNullHeadAsNone(t *testing.T) {
	// Node writes head=null when it could not read HEAD.
	sid, err := parseSidFile("sessionId=s1\nat=t\nhead=null\nphaseHead=null\n")
	if err != nil {
		t.Fatal(err)
	}
	if sid.head != "" || sid.phaseHead != "" {
		t.Fatalf("got %+v", sid)
	}
}

func TestSidFileNeedsASessionId(t *testing.T) {
	for _, text := range []string{"at=t\n", "sessionId=\n"} {
		if _, err := parseSidFile(text); err == nil || err.Error() != "sid file has no sessionId" {
			t.Errorf("%q: got %v", text, err)
		}
	}
}

func TestModelPinWinsThenDefaultThenNone(t *testing.T) {
	tests := []struct{ text, def, want string }{
		{"<!-- model: claude-sonnet-5-5 -->\n# Plan\n", "claude-opus-5-5", "claude-sonnet-5-5"},
		{"# Plan\n", "claude-opus-5-5", "claude-opus-5-5"},
		{"# Plan\n", "", ""},
		{"# Plan\n", "  ", ""},
		// Only line 1 counts.
		{"# Plan\n<!-- model: x -->\n", "", ""},
	}
	for _, tt := range tests {
		if got := resolveModel(tt.text, tt.def); got != tt.want {
			t.Errorf("resolveModel(%q, %q) = %q, want %q", tt.text, tt.def, got, tt.want)
		}
	}
}

func TestSidPathAppendsTheSuffix(t *testing.T) {
	in := filepath.Join("plans", "running", "001-a.md")
	if got := sidPath(in); got != filepath.Join("plans", "running", "001-a.md.sid.txt") {
		t.Fatalf("got %s", got)
	}
}

func TestIsPausedNeedsAMarkerFile(t *testing.T) {
	dir := t.TempDir()
	if isPaused(dir) {
		t.Fatal("paused without marker")
	}
	if err := os.MkdirAll(filepath.Join(dir, pausedMarker), 0o755); err != nil {
		t.Fatal(err)
	}
	if isPaused(dir) {
		t.Fatal("a folder is not a marker")
	}
	other := t.TempDir()
	touch(t, filepath.Join(other, pausedMarker))
	if !isPaused(other) {
		t.Fatal("marker file not seen")
	}
}

func TestFormatAt(t *testing.T) {
	if got := formatAt(time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC)); got != "2026-11-15T10:00:00.000Z" {
		t.Fatalf("got %s", got)
	}
}

func TestReorderRejectsADifferentSet(t *testing.T) {
	cur := []string{"001-a.md", "002-b.md"}
	for _, wanted := range [][]string{
		{"001-a.md"},
		{"001-a.md", "003-c.md"},
		{"001-a.md", "001-a.md"},
	} {
		if _, err := reorderRenames(cur, wanted); err == nil {
			t.Fatalf("%v: no error", wanted)
		}
	}
}

func TestReorderRenumbersAndIsSafeWithOverlappingNames(t *testing.T) {
	dir := t.TempDir()
	// Swap 001-a and 002-b: the new names overlap the old ones.
	cur := []string{"001-a.md", "002-b.md", "003-c.md", "d.md"}
	for _, n := range cur {
		writeFile(t, filepath.Join(dir, n), n)
	}
	renames, err := reorderRenames(cur, []string{"002-b.md", "001-a.md", "003-c.md", "d.md"})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range renames {
		to := filepath.Join(dir, r[1])
		if exists(to) {
			t.Fatalf("rename target %s already exists", to)
		}
		if err := os.Rename(filepath.Join(dir, r[0]), to); err != nil {
			t.Fatal(err)
		}
	}
	if got := listBucket(dir); !reflect.DeepEqual(got, []string{"001-b.md", "002-a.md", "003-c.md", "004-d.md"}) {
		t.Fatalf("got %v", got)
	}
	// The content follows the plan.
	if b, _ := os.ReadFile(filepath.Join(dir, "001-b.md")); string(b) != "002-b.md" {
		t.Fatalf("content %q", b)
	}
	// No temp file is left behind.
	if entries, _ := os.ReadDir(dir); len(entries) != 4 {
		t.Fatalf("%d entries", len(entries))
	}
}

func TestReorderSkipsUnchangedNames(t *testing.T) {
	cur := []string{"001-a.md", "002-b.md"}
	renames, err := reorderRenames(cur, cur)
	if err != nil || len(renames) != 0 {
		t.Fatalf("got %v, %v", renames, err)
	}
}
