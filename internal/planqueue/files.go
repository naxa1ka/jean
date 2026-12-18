package planqueue

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Queue files: buckets, moves, .sid.txt, next prefix, name checks (port of
// the file helpers in jean-queue.mjs).

// pausedMarker is the marker file in .jean/plans/: the queue of this worktree
// is paused. Not PAUSED: on a case-insensitive file system that name is the
// paused/ folder of skipped plans.
const pausedMarker = "QUEUE_PAUSED"

// atLayout is the .sid.txt "at" format: UTC, milliseconds, Z.
const atLayout = "2006-01-02T15:04:05.000Z"

var (
	// JS \w is ASCII only, so the class is spelled out.
	nonSlugRe  = regexp.MustCompile(`[^A-Za-z0-9_.-]+`)
	modelPinRe = regexp.MustCompile(`^<!-- model: (\S+) -->`)
)

// renameRetries and renameRetryDelay: Go opens files without
// FILE_SHARE_DELETE on Windows, so a rename fails while a reader has the file
// open. Retry a few times before the fallback.
const (
	renameRetries    = 5
	renameRetryDelay = 50 * time.Millisecond
)

// hasMDSuffix reports whether name ends in .md (ASCII case-insensitive).
func hasMDSuffix(name string) bool {
	if len(name) < 3 {
		return false
	}
	s := name[len(name)-3:]
	return s[0] == '.' && (s[1]|0x20) == 'm' && (s[2]|0x20) == 'd'
}

// validatePlanName: a plan name must be a plain file name that ends in .md (any case).
func validatePlanName(name string) error {
	if name == "" {
		return errors.New("plan name is empty")
	}
	if strings.ContainsAny(name, `/\:`) || strings.Contains(name, "..") || strings.HasPrefix(name, ".") {
		return fmt.Errorf("invalid plan name: %s", name)
	}
	if !hasMDSuffix(name) {
		return fmt.Errorf("plan name must end in .md: %s", name)
	}
	return nil
}

// listBucket returns the sorted names of the regular *.md files in dir.
// Empty when the folder is missing.
func listBucket(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.Type().IsRegular() && hasMDSuffix(e.Name()) {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names
}

// hasBlockerMarker: only .jean/blocked/*.md counts, so a .gitkeep does not
// block the queue.
func hasBlockerMarker(worktree string) bool {
	return len(listBucket(filepath.Join(worktree, ".jean", "blocked"))) > 0
}

func destPath(file, destDir string) (string, error) {
	name := filepath.Base(file)
	if name == "." || name == string(filepath.Separator) {
		return "", fmt.Errorf("path has no file name: %s", file)
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", err
	}
	return filepath.Join(destDir, name), nil
}

// renameRetry renames, and retries on errors that a reader holding the file
// open causes on Windows (isRetryableRename).
func renameRetry(from, to string) error {
	err := os.Rename(from, to)
	for i := 1; i < renameRetries && err != nil && isRetryableRename(err); i++ {
		time.Sleep(renameRetryDelay)
		err = os.Rename(from, to)
	}
	return err
}

// copyFile copies from to a new file to. It never overwrites to: created
// reports whether this call made to, so the caller removes only its own copy.
func copyFile(from, to string) (created bool, err error) {
	src, err := os.Open(from)
	if err != nil {
		return false, err
	}
	defer src.Close()
	dst, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return false, err
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		return true, err
	}
	return true, dst.Close()
}

// moveInto moves file into destDir (created if missing). Rename, else copy +
// delete. The plan is never left in two buckets: when the delete fails, the
// copy is removed and the error returned.
func moveInto(file, destDir string) (string, error) {
	dest, err := destPath(file, destDir)
	if err != nil {
		return "", err
	}
	if err := moveTo(file, dest); err != nil {
		return "", err
	}
	return dest, nil
}

// moveTo moves file to dest (the parent must exist) and never overwrites
// dest: rename, else copy + delete. When the delete fails, the copy is
// removed and the error returned.
// A missing source is an error at once: the copy fallback must not touch a
// file already at dest.
func moveTo(file, dest string) error {
	// os.Rename replaces dest: never overwrite a plan.
	if _, err := os.Lstat(dest); err == nil {
		return fmt.Errorf("%s already exists", dest)
	}
	err := renameRetry(file, dest)
	if err == nil {
		return nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return err
	}
	created, err := copyFile(file, dest)
	if err != nil {
		if created {
			_ = os.Remove(dest)
		}
		return err
	}
	if err := os.Remove(file); err != nil {
		_ = os.Remove(dest)
		return err
	}
	return nil
}

// claimAtomic claims file by one rename into destDir, with no copy fallback.
// Returns an error when the source is gone, e.g. another runner claimed it first.
func claimAtomic(file, destDir string) (string, error) {
	dest, err := destPath(file, destDir)
	if err != nil {
		return "", err
	}
	if err := renameRetry(file, dest); err != nil {
		return "", err
	}
	return dest, nil
}

// nextPrefix is the next 3-digit prefix: max numeric prefix over the pending
// and running plans, plus 1. A name without leading digits counts as -1.
// Running plans count so a new plan never takes the name of a running one
// (it goes back to pending on a retry).
func nextPrefix(plansDir string) string {
	names := append(listBucket(plansDir), listBucket(filepath.Join(plansDir, "running"))...)
	maxN := int64(0)
	for i, n := range names {
		end := 0
		for end < len(n) && n[end] >= '0' && n[end] <= '9' {
			end++
		}
		v, err := strconv.ParseInt(n[:end], 10, 64)
		if err != nil {
			v = -1
		}
		if i == 0 || v > maxN {
			maxN = v
		}
	}
	return fmt.Sprintf("%03d", maxN+1)
}

func slugify(name string) string {
	slug := nonSlugRe.ReplaceAllString(strings.TrimSpace(name), "-")
	slug = strings.ToLower(strings.Trim(slug, "-"))
	if slug == "" {
		return "plan"
	}
	return slug
}

// sidFile is <plan>.sid.txt: key=value lines written by jean-queue or Jean.
// "" = unset for the optional fields.
type sidFile struct {
	sessionID string
	at        string
	worktree  string
	head      string
	reason    string
	// phase of the current findings-review run (triage or fix). head stays
	// the start head of the plan phase, so older readers see no change.
	phase string
	// phaseSid: session id of the current phase (sessionID stays the plan session).
	phaseSid string
	// phaseHead: HEAD at the start of the fix run.
	phaseHead string
}

// parseSidFile parses key=value lines. Unknown keys are ignored.
func parseSidFile(text string) (sidFile, error) {
	var s sidFile
	for _, line := range strings.Split(text, "\n") {
		key, value, ok := strings.Cut(strings.TrimSuffix(line, "\r"), "=")
		if !ok {
			continue
		}
		switch key {
		case "sessionId":
			s.sessionID = value
		case "at":
			s.at = value
		case "worktree":
			s.worktree = value
		case "head":
			// jean-queue writes head=null when it could not read HEAD.
			s.head = nullToEmpty(value)
		case "reason":
			s.reason = value
		case "phase":
			s.phase = value
		case "phaseSid":
			s.phaseSid = value
		case "phaseHead":
			s.phaseHead = nullToEmpty(value)
		}
	}
	if s.sessionID == "" {
		return sidFile{}, errors.New("sid file has no sessionId")
	}
	return s, nil
}

func nullToEmpty(v string) string {
	if v == "null" {
		return ""
	}
	return v
}

// String writes sessionId, at, then only the set optional keys, each line
// ending in \n. The key is phaseSid: the Node runner greps sessionId=(\S+).
func (s sidFile) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "sessionId=%s\n", s.sessionID)
	fmt.Fprintf(&b, "at=%s\n", s.at)
	for _, kv := range [][2]string{
		{"worktree", s.worktree},
		{"head", s.head},
		{"reason", s.reason},
		{"phase", s.phase},
		{"phaseSid", s.phaseSid},
		{"phaseHead", s.phaseHead},
	} {
		if kv[1] != "" {
			fmt.Fprintf(&b, "%s=%s\n", kv[0], kv[1])
		}
	}
	return b.String()
}

// isPaused: the queue of plansDir is paused (the marker is a regular file).
func isPaused(plansDir string) bool {
	info, err := os.Stat(filepath.Join(plansDir, pausedMarker))
	return err == nil && info.Mode().IsRegular()
}

func sidPath(plan string) string {
	return plan + ".sid.txt"
}

// resolveModel returns the pin on line 1 (<!-- model: <id> -->), else the
// trimmed default, else "".
func resolveModel(text, defaultModel string) string {
	if m := modelPinRe.FindStringSubmatch(headLines(text, 1)[0]); m != nil {
		return m[1]
	}
	return strings.TrimSpace(defaultModel)
}

func formatAt(t time.Time) string {
	return t.UTC().Format(atLayout)
}

// reorderRenames returns the renames that number the pending plans 001… in
// wanted order. wanted must hold the same set as currentPending. The renames
// go through .reorder-<new>.tmp names first, so a new name never overwrites
// an old one. Unchanged names are skipped.
func reorderRenames(currentPending, wanted []string) ([][2]string, error) {
	current := make(map[string]bool, len(currentPending))
	for _, n := range currentPending {
		current[n] = true
	}
	wantedSet := make(map[string]bool, len(wanted))
	for _, n := range wanted {
		wantedSet[n] = true
	}
	same := len(current) == len(wantedSet)
	for n := range wantedSet {
		same = same && current[n]
	}
	if len(wantedSet) != len(wanted) || len(current) != len(currentPending) || !same {
		return nil, errors.New("plan order does not match the pending plans")
	}

	type change struct{ old, new string }
	var changed []change
	for i, old := range wanted {
		n := fmt.Sprintf("%03d-%s", i+1, stripNumPrefix(old))
		if n != old {
			changed = append(changed, change{old, n})
		}
	}
	renames := make([][2]string, 0, len(changed)*2)
	for _, c := range changed {
		renames = append(renames, [2]string{c.old, ".reorder-" + c.new + ".tmp"})
	}
	for _, c := range changed {
		renames = append(renames, [2]string{".reorder-" + c.new + ".tmp", c.new})
	}
	return renames, nil
}
