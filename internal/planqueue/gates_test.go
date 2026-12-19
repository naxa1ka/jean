package planqueue

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/coollabsio/jean/internal/platform"
)

// Ports the tests of jean-core/src/plan_queue/gates.rs.

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestParsesSliceAndFileGates(t *testing.T) {
	text := "<!-- model: claude-opus-5-5 -->\n<!-- needs-slice: 001-core -->\r\n  <!-- needs-file: ../other main src/a.rs \"fn main\" -->\n# Title\n"
	got := parseNeeds(text)
	want := needs{
		slices: []string{"001-core"},
		files:  []needsFile{{repo: "../other", ref: "main", path: "src/a.rs", text: "fn main"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestGateOnLineSixIsIgnored(t *testing.T) {
	if got := parseNeeds("1\n2\n3\n4\n5\n<!-- needs-slice: core -->\n"); !reflect.DeepEqual(got, needs{}) {
		t.Fatalf("line 6: got %+v", got)
	}
	got := parseNeeds("1\n2\n3\n4\n<!-- needs-slice: core -->\n")
	if !reflect.DeepEqual(got.slices, []string{"core"}) {
		t.Fatalf("line 5: got %+v", got)
	}
}

func TestBadNeedsFileLineFailsClosed(t *testing.T) {
	n := parseNeeds("<!-- needs-file: repo main -->\n")
	if !reflect.DeepEqual(n.bad, []string{"<!-- needs-file: repo main -->"}) {
		t.Fatalf("bad = %v", n.bad)
	}
	dir := t.TempDir()
	got := needsMet(n, filepath.Join(dir, "plans"), dir)
	want := gateResult{met: false, reason: "bad gate line: <!-- needs-file: repo main -->"}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestEmptyNeedsSliceIsBad(t *testing.T) {
	n := parseNeeds("<!-- needs-slice: -->\n")
	if len(n.slices) != 0 || len(n.bad) != 1 {
		t.Fatalf("got %+v", n)
	}
}

func TestNeedsSlicePrefixIsOptional(t *testing.T) {
	dir := t.TempDir()
	plans := filepath.Join(dir, "plans")
	writeFile(t, filepath.Join(plans, "done", "001-core.md"), "x")
	// A .sid.txt next to a done plan is not a plan.
	writeFile(t, filepath.Join(plans, "done", "002-ui.md.sid.txt"), "x")

	for _, slug := range []string{"core", "001-core", "007-core"} {
		if !needsMet(parseNeeds("<!-- needs-slice: "+slug+" -->"), plans, dir).met {
			t.Errorf("%s: not met", slug)
		}
	}
	got := needsMet(parseNeeds("<!-- needs-slice: 002-ui -->"), plans, dir)
	want := gateResult{met: false, reason: "slice 002-ui not in done/"}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestNeedsFileRefStartingWithDashIsRefusedBeforeGit(t *testing.T) {
	orig := gitOutput
	t.Cleanup(func() { gitOutput = orig })
	gitOutput = func(string, ...string) (string, bool) {
		t.Fatal("git must not run for a ref that starts with -")
		return "", false
	}
	dir := t.TempDir()
	n := parseNeeds("<!-- needs-file: ../repo --output=x src/a.rs ok -->")
	got := needsMet(n, filepath.Join(dir, "plans"), dir)
	want := gateResult{met: false, reason: "bad gate ref: --output=x"}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestNoGatesAreMet(t *testing.T) {
	dir := t.TempDir()
	if got := needsMet(needs{}, filepath.Join(dir, "plans"), dir); got != (gateResult{met: true}) {
		t.Fatalf("got %+v", got)
	}
}

func runGit(t *testing.T, repo string, args ...string) {
	t.Helper()
	full := append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)
	out, err := platform.SilentCommand("git", full...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestNeedsFileReadsGitShowInATempRepo(t *testing.T) {
	dir := t.TempDir()
	worktree := filepath.Join(dir, "wt")
	repo := filepath.Join(dir, "repo")
	for _, d := range []string{worktree, repo} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, repo, "init", "-q", "-b", "main")
	writeFile(t, filepath.Join(repo, "src", "a.rs"), "pub fn ready() {}\n")
	runGit(t, repo, "add", ".")
	runGit(t, repo, "commit", "-q", "-m", "init")
	plans := filepath.Join(worktree, ".jean", "plans")

	if r := needsMet(parseNeeds(`<!-- needs-file: ../repo main src/a.rs "pub fn ready" -->`), plans, worktree); !r.met {
		t.Fatalf("met: got %+v", r)
	}
	if r := needsMet(parseNeeds("<!-- needs-file: ../repo main src/a.rs not_here -->"), plans, worktree); r.reason != `"not_here" not in main:src/a.rs` {
		t.Fatalf("missing text: got %q", r.reason)
	}
	if r := needsMet(parseNeeds("<!-- needs-file: ../repo main src/b.rs x -->"), plans, worktree); r.reason != "git show main:src/b.rs failed in ../repo" {
		t.Fatalf("missing file: got %q", r.reason)
	}
	// An absolute repo path replaces the worktree path (a gate arg cannot hold a space).
	if strings.ContainsRune(repo, ' ') {
		return
	}
	if r := needsMet(parseNeeds("<!-- needs-file: "+filepath.ToSlash(repo)+" main src/a.rs ready -->"), plans, worktree); !r.met {
		t.Fatalf("absolute repo: got %+v", r)
	}
}
