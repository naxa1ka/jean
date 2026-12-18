package planqueue

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/coollabsio/jean/internal/platform"
)

// Dependency gates in the plan header (port of jean-queue parseNeeds /
// needsMet). Gate lines are read only from the first gateHeaderLines lines:
//   - <!-- needs-slice: <slug> -->: the slug (NNN- prefix optional) is in done/.
//   - <!-- needs-file: <repo> <ref> <file> <text> -->: git show <ref>:<file> in
//     <repo> (resolved against the worktree) contains <text>.
//
// A malformed line goes to bad and the gate fails closed.

const (
	gateHeaderLines = 5
	gitTimeout      = 10 * time.Second
)

var (
	needsLineRe     = regexp.MustCompile(`^<!--\s*needs-(slice|file):\s*(.*?)\s*-->\s*$`)
	needsFileArgsRe = regexp.MustCompile(`^(\S+)\s+(\S+)\s+(\S+)\s+(.+)$`)
	quotedRe        = regexp.MustCompile(`^"(.*)"$`)
	numPrefixRe     = regexp.MustCompile(`^\d+-`)
)

// gitOutput runs git in dir. ok is true only when git started, did not time
// out and exited with 0. A package var so tests can swap it.
var gitOutput = func(dir string, args ...string) (string, bool) {
	cmd := platform.SilentCommand("git", append([]string{"-C", dir}, args...)...)
	out, err := platform.OutputWithTimeout(cmd, gitTimeout)
	if err != nil || out.TimedOut || !cmd.ProcessState.Success() {
		return "", false
	}
	return string(out.Stdout), true
}

type needsFile struct {
	repo, ref, path, text string
}

type needs struct {
	slices []string
	files  []needsFile
	// bad: malformed gate lines (trimmed). Any entry fails the gate closed.
	bad []string
}

type gateResult struct {
	met bool
	// reason is stable text (no timestamps), so a WAIT log can dedupe on it.
	// Empty when met.
	reason string
}

func gateWait(format string, args ...any) gateResult {
	return gateResult{reason: fmt.Sprintf(format, args...)}
}

// stripNumPrefix strips a leading NNN- prefix, as jean-queue does for slice names.
func stripNumPrefix(name string) string {
	if loc := numPrefixRe.FindStringIndex(name); loc != nil {
		return name[loc[1]:]
	}
	return name
}

// headLines returns up to n lines of text, split on \n with a trailing \r
// dropped (like Rust str::lines).
func headLines(text string, n int) []string {
	lines := strings.SplitN(text, "\n", n+1)
	if len(lines) > n {
		lines = lines[:n]
	}
	for i, l := range lines {
		lines[i] = strings.TrimSuffix(l, "\r")
	}
	return lines
}

func parseNeeds(text string) needs {
	var n needs
	for _, line := range headLines(text, gateHeaderLines) {
		line = strings.TrimSpace(line)
		caps := needsLineRe.FindStringSubmatch(line)
		if caps == nil {
			continue
		}
		value := caps[2]
		if caps[1] == "slice" {
			if value == "" {
				n.bad = append(n.bad, line)
			} else {
				n.slices = append(n.slices, value)
			}
			continue
		}
		f := needsFileArgsRe.FindStringSubmatch(value)
		if f == nil {
			n.bad = append(n.bad, line)
			continue
		}
		text := f[4]
		if q := quotedRe.FindStringSubmatch(text); q != nil {
			text = q[1]
		}
		n.files = append(n.files, needsFile{repo: f[1], ref: f[2], path: f[3], text: text})
	}
	return n
}

func needsMet(n needs, plansDir, worktreePath string) gateResult {
	if len(n.bad) > 0 {
		return gateWait("bad gate line: %s", n.bad[0])
	}
	doneNames := listBucket(filepath.Join(plansDir, "done"))
	for _, slug := range n.slices {
		want := stripNumPrefix(slug) + ".md"
		found := false
		for _, name := range doneNames {
			if stripNumPrefix(name) == want {
				found = true
				break
			}
		}
		if !found {
			return gateWait("slice %s not in done/", slug)
		}
	}
	for _, f := range n.files {
		// A ref that starts with - would reach git as an option (for example
		// --output=...). Refuse it before git starts.
		if strings.HasPrefix(f.ref, "-") {
			return gateWait("bad gate ref: %s", f.ref)
		}
		// Like path.resolve: an absolute repo path replaces the worktree path.
		repo := f.repo
		if !filepath.IsAbs(repo) {
			repo = filepath.Join(worktreePath, repo)
		}
		spec := f.ref + ":" + f.path
		out, ok := gitOutput(repo, "show", spec)
		if !ok {
			return gateWait("git show %s failed in %s", spec, f.repo)
		}
		if !strings.Contains(out, f.text) {
			return gateWait("\"%s\" not in %s", f.text, spec)
		}
	}
	return gateResult{met: true}
}
