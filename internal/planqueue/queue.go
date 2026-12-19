package planqueue

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Queue file logic of the commands (port of plan_queue/commands.rs). Every
// function takes the worktree path that Jean resolved from its own project
// data, never a path from the client. Rules for every mutation:
//   - a plan name must pass validatePlanName and be a file in the bucket that
//     the action reads from;
//   - a plan in running/ is never touched;
//   - only paths inside <worktree>/.jean/ are read or written.

const (
	// maxPlanBytes is the largest plan text that plan_queue_add accepts.
	maxPlanBytes = 1024 * 1024
	// headerBytes are read from a plan to find its title, model pin and gates.
	headerBytes = 8 * 1024
)

type queuePlan struct {
	Name string `json:"name"`
	// Title is the first "# " heading, else the file name without .md.
	Title    string `json:"title"`
	ModelPin string `json:"modelPin,omitempty"`
	// Gate: pending plans only, why the gate is not met yet.
	Gate string `json:"gate,omitempty"`
}

type runningPlan struct {
	queuePlan
	SessionID string `json:"sessionId"`
	// StartedAt is "at" from .sid.txt, when the file has one.
	StartedAt string `json:"startedAt,omitempty"`
}

type donePlan struct {
	queuePlan
	SessionID string `json:"sessionId,omitempty"`
}

type failedPlan struct {
	queuePlan
	// Reason is from .sid.txt, "" when the file has none.
	Reason    string `json:"reason"`
	SessionID string `json:"sessionId,omitempty"`
}

type planQueue struct {
	Paused bool `json:"paused"`
	// Blocked: file names in .jean/blocked/ (only *.md counts).
	Blocked    []string    `json:"blocked"`
	WaitReason string      `json:"waitReason,omitempty"`
	Pending    []queuePlan `json:"pending"`
	// Running: plans in running/ that the runner owns.
	Running []runningPlan `json:"running"`
	Done    []donePlan    `json:"done"`
	Failed  []failedPlan  `json:"failed"`
	// Skipped: plans in paused/, out of the queue.
	Skipped []queuePlan `json:"skipped"`
	// Orphans: plans in running/ that the runner does not own.
	Orphans []queuePlan `json:"orphans"`
}

type planQueueSummary struct {
	WorktreeID  string `json:"worktreeId"`
	Pending     int    `json:"pending"`
	DoneCount   int    `json:"doneCount"`
	FailedCount int    `json:"failedCount"`
	// Total = pending + running + done + failed.
	Total int `json:"total"`
	// RunningPlan: the first plan in running/ that this runner owns.
	RunningPlan  string `json:"runningPlan,omitempty"`
	RunningSince string `json:"runningSince,omitempty"`
	Paused       bool   `json:"paused"`
	Blocked      bool   `json:"blocked"`
	// Orphaned: a plan in running/ that the runner does not own; the queue is stuck.
	Orphaned   bool   `json:"orphaned"`
	WaitReason string `json:"waitReason,omitempty"`
}

// ---------------------------------------------------------------- paths

func plansDirOf(worktree string) string {
	return filepath.Join(worktree, ".jean", "plans")
}

func blockedDirOf(worktree string) string {
	return filepath.Join(worktree, ".jean", "blocked")
}

// ---------------------------------------------------------------- read

func readHeader(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, headerBytes))
	return strings.ToValidUTF8(string(b), "\uFFFD")
}

// readSid returns the parsed .sid.txt of plan, ok false when missing or bad.
func readSid(plan string) (sidFile, bool) {
	b, err := os.ReadFile(sidPath(plan))
	if err != nil {
		return sidFile{}, false
	}
	s, err := parseSidFile(string(b))
	return s, err == nil
}

// readPlan reads the title, the model pin and (when gateFor is set) the
// unmet gate of one plan.
func readPlan(dir, name, gateFor string) queuePlan {
	header := readHeader(filepath.Join(dir, name))
	title := ""
	// Like Rust lines().find_map(strip_prefix("# ")): the first heading wins,
	// even when it is blank.
	for _, l := range strings.Split(header, "\n") {
		if t, ok := strings.CutPrefix(strings.TrimSuffix(l, "\r"), "# "); ok {
			title = strings.TrimSpace(t)
			break
		}
	}
	if title == "" {
		// Rust trim_end_matches(".md"): case-sensitive, repeated.
		title = name
		for strings.HasSuffix(title, ".md") {
			title = strings.TrimSuffix(title, ".md")
		}
	}
	p := queuePlan{Name: name, Title: title, ModelPin: resolveModel(header, "")}
	if gateFor != "" {
		if r := needsMet(parseNeeds(header), dir, gateFor); !r.met {
			p.Gate = r.reason
		}
	}
	return p
}

// readQueue reads the whole queue of one worktree. owned maps owned running/
// plan paths to their session ids. Pending gates may run git show.
func readQueue(worktree string, owned map[string]string, wait string) planQueue {
	plans := plansDirOf(worktree)
	runningDir := filepath.Join(plans, "running")
	doneDir := filepath.Join(plans, "done")
	failedDir := filepath.Join(plans, "failed")
	pausedDir := filepath.Join(plans, "paused")

	q := planQueue{
		Paused:     isPaused(plans),
		Blocked:    append([]string{}, listBucket(blockedDirOf(worktree))...),
		WaitReason: wait,
		Pending:    []queuePlan{},
		Running:    []runningPlan{},
		Done:       []donePlan{},
		Failed:     []failedPlan{},
		Skipped:    []queuePlan{},
		Orphans:    []queuePlan{},
	}
	for _, n := range listBucket(plans) {
		q.Pending = append(q.Pending, readPlan(plans, n, worktree))
	}
	for _, n := range listBucket(pausedDir) {
		q.Skipped = append(q.Skipped, readPlan(pausedDir, n, ""))
	}
	for _, n := range listBucket(runningDir) {
		path := filepath.Join(runningDir, n)
		p := readPlan(runningDir, n, "")
		sessionID, ok := owned[path]
		if !ok {
			q.Orphans = append(q.Orphans, p)
			continue
		}
		r := runningPlan{queuePlan: p, SessionID: sessionID}
		if s, ok := readSid(path); ok {
			r.StartedAt = s.at
		}
		q.Running = append(q.Running, r)
	}
	for _, n := range listBucket(doneDir) {
		d := donePlan{queuePlan: readPlan(doneDir, n, "")}
		if s, ok := readSid(filepath.Join(doneDir, n)); ok {
			d.SessionID = s.sessionID
		}
		q.Done = append(q.Done, d)
	}
	for _, n := range listBucket(failedDir) {
		f := failedPlan{queuePlan: readPlan(failedDir, n, "")}
		if s, ok := readSid(filepath.Join(failedDir, n)); ok {
			f.Reason = s.reason
			// After a findings phase failed, open the session that failed.
			f.SessionID = s.sessionID
			if s.phaseSid != "" {
				f.SessionID = s.phaseSid
			}
		}
		q.Failed = append(q.Failed, f)
	}
	return q
}

// summarize counts the buckets for the progress line. ok is false when the
// worktree has no plans folder. Only plans in owned count as running.
func summarize(worktreeID, worktree string, owned map[string]string, wait string) (planQueueSummary, bool) {
	plans := plansDirOf(worktree)
	if info, err := os.Stat(plans); err != nil || !info.IsDir() {
		return planQueueSummary{}, false
	}
	runningDir := filepath.Join(plans, "running")
	pending := len(listBucket(plans))
	running := listBucket(runningDir)
	doneCount := len(listBucket(filepath.Join(plans, "done")))
	failedCount := len(listBucket(filepath.Join(plans, "failed")))
	s := planQueueSummary{
		WorktreeID:  worktreeID,
		Pending:     pending,
		DoneCount:   doneCount,
		FailedCount: failedCount,
		Total:       pending + len(running) + doneCount + failedCount,
		Paused:      isPaused(plans),
		Blocked:     hasBlockerMarker(worktree),
		WaitReason:  wait,
	}
	for _, n := range running {
		path := filepath.Join(runningDir, n)
		if _, ok := owned[path]; !ok {
			s.Orphaned = true
			continue
		}
		if s.RunningPlan == "" {
			s.RunningPlan = n
			if sid, ok := readSid(path); ok {
				s.RunningSince = sid.at
			}
		}
	}
	return s, true
}

// ---------------------------------------------------------------- mutate

// planIn checks name and that it is a plan file in dir, never one in running/.
func planIn(worktree, dir, name string) (string, error) {
	if err := validatePlanName(name); err != nil {
		return "", err
	}
	if pathExists(filepath.Join(plansDirOf(worktree), "running", name)) {
		return "", fmt.Errorf("%s is running; it cannot be changed", name)
	}
	for _, n := range listBucket(dir) {
		if n == name {
			return filepath.Join(dir, name), nil
		}
	}
	return "", fmt.Errorf("plan not found: %s", name)
}

func pathExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// moveFile moves src to dest and never overwrites dest.
func moveFile(src, dest string) error {
	if pathExists(dest) {
		return fmt.Errorf("%s already exists", dest)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	return moveTo(src, dest)
}

// requeue moves a plan back to the end of the pending queue with the next prefix.
func requeue(worktree, src, name string) error {
	plans := plansDirOf(worktree)
	newName := nextPrefix(plans) + "-" + stripNumPrefix(name)
	if err := validatePlanName(newName); err != nil {
		return err
	}
	return moveFile(src, filepath.Join(plans, newName))
}

// addPlan writes NNN-<slug>.md at the end of the queue and returns the file name.
func addPlan(worktree, name, content string) (string, error) {
	if len(content) > maxPlanBytes {
		return "", errors.New("plan text is larger than 1 MB")
	}
	if strings.TrimSpace(content) == "" {
		return "", errors.New("plan text is empty")
	}
	base := strings.TrimSpace(name)
	if hasMDSuffix(base) {
		base = base[:len(base)-3]
	}
	plans := plansDirOf(worktree)
	fileName := nextPrefix(plans) + "-" + slugify(stripNumPrefix(strings.TrimSpace(base))) + ".md"
	if err := validatePlanName(fileName); err != nil {
		return "", err
	}
	if err := os.MkdirAll(plans, 0o755); err != nil {
		return "", err
	}
	f, err := os.OpenFile(filepath.Join(plans, fileName), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return "", fmt.Errorf("cannot write %s: %v", fileName, err)
	}
	if _, err := f.WriteString(content); err != nil {
		_ = f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	return fileName, nil
}

// reorderPlans renames the pending plans to 001… in names order. The set must
// equal the current pending set. On an IO error the renames done so far are undone.
func reorderPlans(worktree string, names []string) error {
	plans := plansDirOf(worktree)
	for _, n := range names {
		if err := validatePlanName(n); err != nil {
			return err
		}
		if pathExists(filepath.Join(plans, "running", n)) {
			return fmt.Errorf("%s is running; it cannot be reordered", n)
		}
	}
	renames, err := reorderRenames(listBucket(plans), names)
	if err != nil {
		return err
	}
	for i, r := range renames {
		if err := renameRetry(filepath.Join(plans, r[0]), filepath.Join(plans, r[1])); err != nil {
			for j := i - 1; j >= 0; j-- {
				_ = renameRetry(filepath.Join(plans, renames[j][1]), filepath.Join(plans, renames[j][0]))
			}
			return fmt.Errorf("reorder failed at %s: %v", r[0], err)
		}
	}
	return nil
}

// applyAction runs one queue action: pause, resume, retry (failed/ → end of
// pending), skip (pending → paused/), unskip (paused/ → end of pending),
// remove (deletes a pending plan) or clear_blocked (deletes the *.md files
// directly inside .jean/blocked/).
func applyAction(worktree, action string, name *string) error {
	plans := plansDirOf(worktree)
	needName := func() (string, error) {
		if name == nil {
			return "", errors.New("this action needs a plan name")
		}
		return *name, nil
	}
	switch action {
	case "pause":
		if err := os.MkdirAll(plans, 0o755); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(plans, pausedMarker), nil, 0o644)
	case "resume":
		if err := os.Remove(filepath.Join(plans, pausedMarker)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	case "retry":
		n, err := needName()
		if err != nil {
			return err
		}
		src, err := planIn(worktree, filepath.Join(plans, "failed"), n)
		if err != nil {
			return err
		}
		if err := requeue(worktree, src, n); err != nil {
			return err
		}
		_ = os.Remove(sidPath(src))
		return nil
	case "skip":
		n, err := needName()
		if err != nil {
			return err
		}
		src, err := planIn(worktree, plans, n)
		if err != nil {
			return err
		}
		return moveFile(src, filepath.Join(plans, "paused", n))
	case "unskip":
		n, err := needName()
		if err != nil {
			return err
		}
		src, err := planIn(worktree, filepath.Join(plans, "paused"), n)
		if err != nil {
			return err
		}
		return requeue(worktree, src, n)
	case "remove":
		n, err := needName()
		if err != nil {
			return err
		}
		src, err := planIn(worktree, plans, n)
		if err != nil {
			return err
		}
		return os.Remove(src)
	case "clear_blocked":
		blocked := blockedDirOf(worktree)
		// listBucket returns only regular *.md files directly inside.
		for _, f := range listBucket(blocked) {
			if err := os.Remove(filepath.Join(blocked, f)); err != nil {
				return fmt.Errorf("cannot delete %s: %v", f, err)
			}
		}
		return nil
	default:
		return fmt.Errorf("unknown plan queue action: %s", action)
	}
}
