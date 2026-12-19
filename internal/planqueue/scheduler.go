package planqueue

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/coollabsio/jean/internal/chat/backend"
	"github.com/coollabsio/jean/internal/chat/model"
	"github.com/coollabsio/jean/internal/chat/registry"
	"github.com/coollabsio/jean/internal/chat/store"
	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/preferences"
	"github.com/coollabsio/jean/internal/projects"
)

// Background runner (port of the fork's scheduler.rs). Every tickInterval, for each worktree of each project with
// plan_queue_settings.enabled, it starts the next ready plan in a new Claude
// session in yolo mode, then moves the plan to done/, failed/ or back to
// pending when the run ends. With plan_queue_settings.fix_findings on, a
// plan that reports findings gets a triage session and maybe one fix session
// first (findings.go); the plan stays in running/ and owned meanwhile. Plans
// in running/ that the runner does not own
// (left by a restart or by jean-queue) are adopted, reclaimed or left as
// orphans the first time the runner sees the worktree.
//
// Locks: queueMu around a tick and every poll (never held by a send
// goroutine while the turn runs); st.mu only for short map reads and writes.
// No dispatch, send or Emit while st.mu is held.

const tickInterval = 10 * time.Second

// settleDelay: after the plan send returned, the outcome waits for a second
// ended observation with the same run count at least this long after the
// first. The queue drain can start a queued prompt between the two turns,
// and in that gap the session looks idle.
var settleDelay = tickInterval / 2

// Swappable effects; tests replace them.
var (
	dispatchCommand      = core.Dispatch
	sendTurn             = backend.Send
	loadRunState         = storeRunState
	loadWorktreeSessions = storeWorktreeSessions
)

// runners tracks every runner goroutine except the tick loop, so tests can
// wait for them before they restore the swapped effects.
var runners sync.WaitGroup

func goRun(fn func()) {
	runners.Add(1)
	go func() {
		defer runners.Done()
		fn()
	}()
}

var (
	lifeMu sync.Mutex
	stopFn func()
)

func start(rt *core.Runtime) {
	ctx, cancel := context.WithCancel(context.Background())
	unsubscribe := rt.Subscribe(func(event string, payload json.RawMessage) {
		onEvent(rt, event, payload)
	})
	go run(ctx, rt)
	lifeMu.Lock()
	stopFn = func() { unsubscribe(); cancel() }
	lifeMu.Unlock()
}

func stop(*core.Runtime) {
	lifeMu.Lock()
	defer lifeMu.Unlock()
	if stopFn != nil {
		stopFn()
		stopFn = nil
	}
}

func run(ctx context.Context, rt *core.Runtime) {
	for {
		tick(rt)
		select {
		case <-ctx.Done():
			return
		case <-time.After(tickInterval):
		}
	}
}

// onEvent records the end event of an owned session and polls. It runs
// inside Emit: it checks the event name before it locks and never blocks.
func onEvent(rt *core.Runtime, event string, payload json.RawMessage) {
	var end runEnd
	switch event {
	case "chat:done":
		end = runDone
	case "chat:error", "chat:cancelled":
		end = runError
	default:
		return
	}
	id := sessionIDOf(payload)
	if id == "" {
		return
	}
	st.mu.Lock()
	r := st.owned[id]
	if r != nil && (r.eventEnd == nil || *r.eventEnd != runError) {
		r.eventEnd = &end
	}
	st.mu.Unlock()
	if r == nil {
		return
	}
	goRun(func() {
		queueMu.Lock()
		defer queueMu.Unlock()
		pollOwned(rt)
	})
}

func sessionIDOf(payload json.RawMessage) string {
	var p struct {
		Snake *string `json:"session_id"`
		Camel *string `json:"sessionId"`
	}
	if json.Unmarshal(payload, &p) != nil {
		return ""
	}
	if p.Snake != nil {
		return *p.Snake
	}
	if p.Camel != nil {
		return *p.Camel
	}
	return ""
}

func tick(rt *core.Runtime) {
	queueMu.Lock()
	defer queueMu.Unlock()
	pollOwned(rt)
	data, err := projects.LoadProjectsData(rt)
	if err != nil {
		log.Printf("plan queue: failed to load projects data: %v", err)
		return
	}
	for i := range data.Projects {
		p := &data.Projects[i]
		if p.IsFolder || p.PlanQueueSettings == nil || !p.PlanQueueSettings.Enabled {
			continue
		}
		settings := *p.PlanQueueSettings
		for _, w := range data.WorktreesForProject(p.ID) {
			if w.ArchivedAt != nil {
				continue
			}
			st.mu.Lock()
			first := !st.recovered[w.ID]
			st.recovered[w.ID] = true
			st.mu.Unlock()
			if first {
				recoverWorktree(rt, settings, w)
			}
			maybeStart(rt, settings, w)
		}
	}
}

// ---------------------------------------------------------------- effects

func emitChanged(rt *core.Runtime) {
	rt.EmitCacheInvalidation(cacheKey)
}

func dispatch(rt *core.Runtime, command string, args map[string]any) (json.RawMessage, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	return dispatchCommand(context.Background(), rt, command, raw)
}

func gitHead(worktree string) string {
	out, ok := gitOutput(worktree, "rev-parse", "HEAD")
	if !ok {
		return ""
	}
	return strings.TrimSpace(out)
}

func storeRunState(rt *core.Runtime, sessionID string) (runView, bool) {
	m, err := store.LoadMetadata(rt, sessionID)
	if err != nil || m == nil {
		return runView{}, false
	}
	v := runView{
		status: m.RunState(registry.IsSessionActivelyManaged(sessionID)).Status,
		runs:   len(m.Runs),
	}
	// The queue drain stops on waiting-for-input and on a provider rejection.
	if len(m.QueuedMessages) > 0 && !m.WaitingForInput {
		v.pendingQueue = len(m.Runs) == 0 || !m.Runs[len(m.Runs)-1].ProviderRejected
	}
	return v, true
}

func storeWorktreeSessions(rt *core.Runtime, worktreeID string) []sessionView {
	index, err := store.LoadIndex(rt, worktreeID)
	if err != nil {
		return nil
	}
	var out []sessionView
	for _, entry := range index.Sessions {
		if entry.ArchivedAt != nil {
			continue
		}
		m, err := store.LoadMetadata(rt, entry.ID)
		if err != nil || m == nil {
			continue
		}
		state := m.RunState(registry.IsSessionActivelyManaged(entry.ID))
		mode := state.ExecutionMode
		if mode == nil {
			mode = m.SelectedExecutionMode
		}
		v := sessionView{id: entry.ID, live: state.Status.IsLive()}
		if mode != nil {
			v.mode = *mode
		}
		out = append(out, v)
	}
	return out
}

// resolveParallelPrompt: unset is the default, blank is off (copy of
// resolveStoredParallelExecutionPrompt in internal/mcpserver).
func resolveParallelPrompt(stored *string) *string {
	if stored == nil {
		def := preferences.DefaultParallelExecutionPrompt()
		return &def
	}
	if t := strings.TrimSpace(*stored); t != "" {
		return &t
	}
	return nil
}

// ---------------------------------------------------------------- start

func worktreeFactsOf(rt *core.Runtime, w *projects.Worktree, plansDir string) worktreeFacts {
	ownedIDs := map[string]bool{}
	ownedPlans := map[string]bool{}
	var f worktreeFacts
	st.mu.Lock()
	for id, r := range st.owned {
		ownedIDs[id] = true
		ownedPlans[r.planPath] = true
		f.ownedLive = f.ownedLive || r.worktreeID == w.ID
	}
	st.mu.Unlock()
	runningDir := filepath.Join(plansDir, "running")
	f.paused = isPaused(plansDir)
	f.blocked = hasBlockerMarker(w.Path)
	for _, n := range listBucket(runningDir) {
		if !ownedPlans[filepath.Join(runningDir, n)] {
			f.unownedRunning = true
		}
	}
	// The session scan reads every session's metadata: only when needed.
	if skipReason(f) == skipNone {
		f.foreignLive = hasForeignLiveSession(loadWorktreeSessions(rt, w.ID), ownedIDs)
	}
	return f
}

// checkSkip logs a SKIP once per streak. True when the worktree is skipped.
func checkSkip(w *projects.Worktree, f worktreeFacts) bool {
	s := skipReason(f)
	st.mu.Lock()
	defer st.mu.Unlock()
	switch s {
	case skipNone:
		delete(st.skipLogged, w.ID)
		return false
	case skipOwnedRun:
		return true
	}
	if st.skipLogged[w.ID] != s {
		st.skipLogged[w.ID] = s
		log.Printf("plan queue: SKIP %s: %s", w.Name, s.reason())
	}
	return true
}

// setWait stores the WAIT reason ("" clears it). True when it changed.
func setWait(worktreeID, reason string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.wait[worktreeID] == reason {
		return false
	}
	if reason == "" {
		delete(st.wait, worktreeID)
	} else {
		st.wait[worktreeID] = reason
	}
	return true
}

func maybeStart(rt *core.Runtime, settings projects.ProjectPlanQueueSettings, w *projects.Worktree) {
	plansDir := plansDirOf(w.Path)
	pending := listBucket(plansDir)
	if len(pending) == 0 {
		if setWait(w.ID, "") {
			emitChanged(rt)
		}
		return
	}
	if checkSkip(w, worktreeFactsOf(rt, w, plansDir)) {
		return
	}
	texts := make([]planText, 0, len(pending))
	for _, name := range pending {
		b, err := os.ReadFile(filepath.Join(plansDir, name))
		if err != nil {
			log.Printf("plan queue: read %s failed: %v", name, err)
			continue
		}
		texts = append(texts, planText{name: name, text: string(b)})
	}
	p := pickPlan(texts, func(text string) gateResult {
		return needsMet(parseNeeds(text), plansDir, w.Path)
	})
	if !p.ready {
		if p.wait != "" && setWait(w.ID, p.wait) {
			log.Printf("plan queue: WAIT %s: %s", w.Name, p.wait)
			emitChanged(rt)
		}
		return
	}
	if setWait(w.ID, "") {
		emitChanged(rt)
	}
	startPlan(rt, settings, w, plansDir, p.name, p.text)
}

// startPlan: create session → rename → HEAD → atomic claim into running/ →
// sid → owned → emit → launch (the fork's order).
func startPlan(rt *core.Runtime, settings projects.ProjectPlanQueueSettings, w *projects.Worktree, plansDir, name, text string) {
	stem := planStem(name)
	raw, err := dispatch(rt, "create_session", map[string]any{
		"worktreeId": w.ID, "worktreePath": w.Path, "name": stem, "backend": "claude",
	})
	if err != nil {
		log.Printf("plan queue: create_session(%s) failed: %v", w.Name, err)
		return
	}
	var created struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(raw, &created) != nil || created.ID == "" {
		log.Printf("plan queue: create_session(%s) returned no session id", w.Name)
		return
	}
	sessionID := created.ID
	// A manual name is never replaced by automatic session naming.
	if _, err := dispatch(rt, "rename_session", map[string]any{
		"worktreeId": w.ID, "worktreePath": w.Path, "sessionId": sessionID, "newName": stem,
	}); err != nil {
		log.Printf("plan queue: rename session %s failed: %v", sessionID, err)
	}
	startHead := gitHead(w.Path)

	planPath, ok := claimOrDiscard(filepath.Join(plansDir, name), filepath.Join(plansDir, "running"), func(err error) {
		log.Printf("plan queue: SKIP %s: claim failed (%v); deleting session %s", name, err, sessionID)
		goRun(func() {
			if _, err := dispatch(rt, "close_session", map[string]any{
				"worktreeId": w.ID, "worktreePath": w.Path, "sessionId": sessionID,
			}); err != nil {
				log.Printf("plan queue: delete session after failed claim: %v", err)
			}
		})
	})
	if !ok {
		return
	}

	at := formatAt(time.Now())
	sid := sidFile{sessionID: sessionID, at: at, worktree: w.Path, head: startHead}
	if err := os.WriteFile(sidPath(planPath), []byte(sid.String()), 0o644); err != nil {
		log.Printf("plan queue: write %s.sid.txt failed: %v", name, err)
	}
	defaultModel := ""
	if settings.DefaultModel != nil {
		defaultModel = *settings.DefaultModel
	}
	r := &ownedRun{
		worktreeID:   w.ID,
		worktreePath: w.Path,
		plansDir:     plansDir,
		planPath:     planPath,
		startHead:    startHead,
		phase:        phasePlan,
		planSid:      sessionID,
		at:           at,
		planText:     text,
		fixFindings:  settings.FixFindings,
		send:         sendInFlight,
		model:        resolveModel(text, defaultModel),
	}
	st.mu.Lock()
	st.owned[sessionID] = r
	snapshot := *r
	st.mu.Unlock()
	log.Printf("plan queue: CLAIM %s -> running/ (session %s)", name, sessionID)
	emitChanged(rt)

	// A findings file or fix plan of an earlier run must not start a phase.
	_ = os.Remove(findingsPath(w.Path, name))
	_ = os.Remove(fixPlanPath(w.Path, name))
	message := text
	if settings.FixFindings {
		message = text + "\n\n" + reportInstruction(name)
	}
	launchPhase(rt, sessionID, &snapshot, message)
}

// startPhase starts the triage or fix session of a plan that stays in
// running/ and owned. Caller holds queueMu.
func startPhase(rt *core.Runtime, oldSid string, r *ownedRun, p phase) {
	name := filepath.Base(r.planPath)
	prefix := p.reasonPrefix()
	fixFile := fixPlanPath(r.worktreePath, name)
	var message string
	if p == phaseFix {
		b, err := os.ReadFile(fixFile)
		if err != nil || strings.TrimSpace(string(b)) == "" {
			finishPlan(rt, oldSid, r, bucketFailed, prefix+"fix plan file is empty", false)
			return
		}
		message = string(b)
	} else {
		// A fix plan left by an earlier try must not start a fix run.
		_ = os.Remove(fixFile)
		message = triagePrompt(r.planText, name, r.startHead)
	}

	sessionName := planStem(name) + "-" + p.String()
	raw, err := dispatch(rt, "create_session", map[string]any{
		"worktreeId": r.worktreeID, "worktreePath": r.worktreePath, "name": sessionName, "backend": "claude",
	})
	var created struct {
		ID string `json:"id"`
	}
	if err == nil && (json.Unmarshal(raw, &created) != nil || created.ID == "") {
		err = fmt.Errorf("no session id returned")
	}
	if err != nil {
		finishPlan(rt, oldSid, r, bucketFailed, fmt.Sprintf("%screate_session: %v", prefix, err), false)
		return
	}
	newSid := created.ID
	// Keep the name stable: automatic session naming must not replace it.
	if _, err := dispatch(rt, "rename_session", map[string]any{
		"worktreeId": r.worktreeID, "worktreePath": r.worktreePath, "sessionId": newSid, "newName": sessionName,
	}); err != nil {
		log.Printf("plan queue: rename session %s failed: %v", newSid, err)
	}

	newRun := &ownedRun{
		worktreeID:   r.worktreeID,
		worktreePath: r.worktreePath,
		plansDir:     r.plansDir,
		planPath:     r.planPath,
		startHead:    r.startHead,
		phase:        p,
		planSid:      r.planSid,
		at:           r.at,
		planText:     r.planText,
		fixFindings:  r.fixFindings,
		send:         sendInFlight,
		model:        r.model,
	}
	sid := sidFile{
		sessionID: r.planSid,
		at:        r.at,
		worktree:  r.worktreePath,
		head:      r.startHead,
		phase:     p.String(),
		phaseSid:  newSid,
	}
	if p == phaseFix {
		newRun.startHead = gitHead(r.worktreePath)
		sid.phaseHead = newRun.startHead
	}
	if err := os.WriteFile(sidPath(r.planPath), []byte(sid.String()), 0o644); err != nil {
		log.Printf("plan queue: write %s.sid.txt failed: %v", name, err)
	}
	// One lock scope: the plan is never seen without an owner.
	st.mu.Lock()
	delete(st.owned, oldSid)
	st.owned[newSid] = newRun
	snapshot := *newRun
	st.mu.Unlock()
	log.Printf("plan queue: PHASE %s -> %s (session %s)", name, p, newSid)
	emitChanged(rt)
	launchPhase(rt, newSid, &snapshot, message)
}

// launchPhase sets the model and yolo mode of the session, then sends the
// plan in a goroutine (the send blocks for the whole turn). The run is
// already in owned. Caller holds queueMu.
func launchPhase(rt *core.Runtime, sessionID string, r *ownedRun, message string) {
	name := filepath.Base(r.planPath)
	session := map[string]any{"worktreeId": r.worktreeID, "worktreePath": r.worktreePath, "sessionId": sessionID}
	if r.model != "" {
		// Never send a plan on another model or backend than its pin.
		prefix := r.phase.reasonPrefix()
		if isNonClaudeModel(r.model) {
			finishPlan(rt, sessionID, r, bucketFailed, fmt.Sprintf("%smodel %s is not a Claude model", prefix, r.model), false)
			return
		}
		args := map[string]any{"model": r.model}
		for k, v := range session {
			args[k] = v
		}
		if _, err := dispatch(rt, "set_session_model", args); err != nil {
			finishPlan(rt, sessionID, r, bucketFailed, fmt.Sprintf("%sset_session_model %s: %v", prefix, r.model, err), false)
			return
		}
		log.Printf("plan queue: MODEL %s -> %s (session %s)", name, r.model, sessionID)
	}

	if err := enterYolo(rt, r.worktreeID, sessionID); err != nil {
		log.Printf("plan queue: set yolo mode on %s failed: %v", sessionID, err)
	}
	_, _ = dispatch(rt, "broadcast_session_setting", map[string]any{
		"sessionId": sessionID, "key": "executionMode", "value": "yolo",
	})
	log.Printf("plan queue: START %s %s (session %s, yolo)", name, r.phase, sessionID)

	mode, claude := "yolo", "claude"
	req := backend.SendRequest{
		SessionID:     sessionID,
		WorktreeID:    r.worktreeID,
		WorktreePath:  r.worktreePath,
		Message:       message,
		ExecutionMode: &mode,
		Backend:       &claude,
	}
	if r.model != "" {
		m := r.model
		req.Model = &m
	}
	if prefs, err := preferences.Load(rt); err == nil {
		projects.ApplyEffectiveMagic(rt, &prefs, r.worktreeID, "")
		req.ParallelExecutionPrompt = resolveParallelPrompt(prefs.MagicPrompts.ParallelExecution)
		if lang := strings.TrimSpace(prefs.AILanguage); lang != "" {
			req.AILanguage = &lang
		}
	} else {
		req.ParallelExecutionPrompt = resolveParallelPrompt(nil)
	}

	goRun(func() {
		_, err := sendTurn(context.Background(), rt, req)
		if err != nil {
			log.Printf("plan queue: send_chat_message(%s) failed: %v", sessionID, err)
		}
		st.mu.Lock()
		if run := st.owned[sessionID]; run != nil {
			run.send = sendReturnedOK
			if err != nil {
				run.send = sendReturnedErr
			}
		}
		st.mu.Unlock()
		queueMu.Lock()
		defer queueMu.Unlock()
		pollOwned(rt)
	})
}

// enterYolo selects yolo on the session. It also marks branch naming done for
// the worktree, so the first plan message never renames the branch under a
// running queue.
func enterYolo(rt *core.Runtime, worktreeID, sessionID string) error {
	err := store.WithSessionsMut(rt, worktreeID, func(s *model.WorktreeSessions) error {
		s.BranchNamingCompleted = true
		if session := s.FindSession(sessionID); session != nil {
			mode := "yolo"
			session.SetExecutionPolicy(&mode)
		}
		return nil
	})
	if err != nil {
		return err
	}
	store.EmitSessionsCacheInvalidation(rt)
	return nil
}

// ---------------------------------------------------------------- end

// pollOwned finishes every owned run that has ended. Caller holds queueMu.
func pollOwned(rt *core.Runtime) {
	st.mu.Lock()
	ids := make([]string, 0, len(st.owned))
	for id := range st.owned {
		ids = append(ids, id)
	}
	st.mu.Unlock()
	for _, id := range ids {
		view, ok := loadRunState(rt, id)
		var vp *runView
		if ok {
			vp = &view
		}
		now := time.Now()
		st.mu.Lock()
		r := st.owned[id]
		if r == nil {
			st.mu.Unlock()
			continue
		}
		if ok && (view.status.IsLive() || view.runs > 0) {
			r.seenRunning = true
		}
		end, ended := ownedRunEnd(r.send, r.eventEnd, vp)
		if !ended {
			r.observed = false
		} else if needsSettle(r, end) && !settled(r, vp, now) {
			ended = false
		}
		snapshot := *r
		st.mu.Unlock()
		if ended {
			advanceRun(rt, id, &snapshot, end, false)
		}
	}
}

// needsSettle: the end of a run the runner started waits for settled. That
// covers a chat:done that arrives while the send is still in flight: the
// send drains the message queue after it, before the queued prompt's run is
// registered. Adopted runs ignore queued prompts (the resume path never
// drains), and an error end while in flight is final.
func needsSettle(r *ownedRun, end runEnd) bool {
	return r.send == sendReturnedOK || (r.send == sendInFlight && end != runError)
}

// settled records one ended observation. True when an earlier one, at least
// settleDelay ago, saw the same run count. Caller holds st.mu.
func settled(r *ownedRun, view *runView, now time.Time) bool {
	runs := -1
	if view != nil {
		runs = view.runs
	}
	if !r.observed || r.observedRuns != runs {
		r.observed, r.observedRuns, r.observedAt = true, runs, now
		return false
	}
	return now.Sub(r.observedAt) >= settleDelay
}

// phaseOutcome is the outcome of the phase that just ended. reclaim =
// startup recovery of a run that ended while the runner was away
// (seenRunning unknown).
func phaseOutcome(r *ownedRun, end runEnd, reclaim bool) (bucket, string) {
	var seen *bool
	if !reclaim {
		s := r.seenRunning
		seen = &s
	}
	blocked := hasBlockerMarker(r.worktreePath)
	if r.phase == phaseTriage {
		return triageOutcome(end, blocked, seen)
	}
	tries := 0
	if r.phase == phasePlan {
		key := filepath.Join(r.plansDir, filepath.Base(r.planPath))
		st.mu.Lock()
		tries = st.tries[key]
		st.mu.Unlock()
	}
	return decideOutcome(runFacts{
		status:      end,
		blocked:     blocked,
		head:        gitHead(r.worktreePath),
		startHead:   r.startHead,
		seenRunning: seen,
		tries:       tries,
	})
}

// advanceRun applies the end of a run: it moves the plan, or starts the next
// findings phase. The ended run stays owned until then, so the plan never
// looks orphaned. A reclaimed run never starts a phase.
func advanceRun(rt *core.Runtime, sessionID string, r *ownedRun, end runEnd, reclaim bool) {
	b, reason := phaseOutcome(r, end, reclaim)
	name := filepath.Base(r.planPath)
	n := afterPhase(r.phase, b, reason, r.fixFindings,
		isFile(findingsPath(r.worktreePath, name)), isFile(fixPlanPath(r.worktreePath, name)))
	switch {
	case n.start && !reclaim:
		startPhase(rt, sessionID, r, n.phase)
	case n.start:
		// A reclaimed run ended while Jean was closed: finish it, start nothing.
		finishPlan(rt, sessionID, r, bucketDone, "", true)
	default:
		finishPlan(rt, sessionID, r, n.bucket, n.reason, reclaim)
	}
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func finishPlan(rt *core.Runtime, sessionID string, r *ownedRun, b bucket, reason string, reclaim bool) {
	verb := "FAILED"
	switch {
	case reclaim:
		verb = "RECLAIM"
	case b == bucketPending:
		verb = "REQUEUE"
	case b == bucketDone:
		verb = "DONE"
	}
	movePlan(r, sessionID, b, reason, verb)
	st.mu.Lock()
	delete(st.owned, sessionID)
	st.mu.Unlock()
	emitChanged(rt)
}

// movePlan moves a finished plan to its bucket and writes .sid.txt for
// done/failed. The running/ .sid.txt is deleted first.
func movePlan(r *ownedRun, sessionID string, b bucket, reason, verb string) {
	name := filepath.Base(r.planPath)
	key := filepath.Join(r.plansDir, name)
	_ = os.Remove(sidPath(r.planPath))
	if b == bucketPending {
		st.mu.Lock()
		st.tries[key]++
		st.mu.Unlock()
		if _, err := moveInto(r.planPath, r.plansDir); err != nil {
			log.Printf("plan queue: move %s -> pending failed: %v", name, err)
			return
		}
		log.Printf("plan queue: %s %s (session %s) -> pending (%s)", verb, name, sessionID, reason)
		return
	}
	st.mu.Lock()
	delete(st.tries, key)
	st.mu.Unlock()
	folder := "failed"
	if b == bucketDone {
		folder = "done"
	}
	dest, err := moveInto(r.planPath, filepath.Join(r.plansDir, folder))
	if err != nil {
		log.Printf("plan queue: move %s -> %s/ failed: %v", name, folder, err)
		return
	}
	sid := sidFile{
		sessionID: sessionID,
		at:        formatAt(time.Now()),
		worktree:  r.worktreePath,
		head:      gitHead(r.worktreePath),
		reason:    reason,
	}
	// After a later phase sessionId stays the plan session, and phase /
	// phaseSid name the session of the last phase.
	if r.phase != phasePlan {
		sid.sessionID, sid.phase, sid.phaseSid = r.planSid, r.phase.String(), sessionID
	}
	if err := os.WriteFile(sidPath(dest), []byte(sid.String()), 0o644); err != nil {
		log.Printf("plan queue: write %s.sid.txt failed: %v", name, err)
	}
	suffix := ""
	if reason != "" {
		suffix = " (" + reason + ")"
	}
	log.Printf("plan queue: %s %s (session %s) -> %s/%s", verb, name, sessionID, folder, suffix)
}

// ---------------------------------------------------------------- recovery

// recoverWorktree adopts, reclaims or leaves the running/ plans that this
// runner does not own. Caller holds queueMu.
func recoverWorktree(rt *core.Runtime, settings projects.ProjectPlanQueueSettings, w *projects.Worktree) {
	plansDir := plansDirOf(w.Path)
	runningDir := filepath.Join(plansDir, "running")
	owned := ownedRunningPlans()
	defaultModel := ""
	if settings.DefaultModel != nil {
		defaultModel = *settings.DefaultModel
	}
	for _, name := range listBucket(runningDir) {
		planPath := filepath.Join(runningDir, name)
		if _, ok := owned[planPath]; ok {
			continue
		}
		sid, _ := readSid(planPath)
		// The session to check is the one of the current phase.
		id, p := recoveryTarget(sid)
		var view runView
		statusOK := false
		if id != "" {
			view, statusOK = loadRunState(rt, id)
		}
		text, _ := os.ReadFile(planPath)
		startHead := sid.head
		if p == phaseFix {
			startHead = sid.phaseHead
		}
		r := &ownedRun{
			worktreeID:   w.ID,
			worktreePath: w.Path,
			plansDir:     plansDir,
			planPath:     planPath,
			startHead:    startHead,
			phase:        p,
			planSid:      sid.sessionID,
			at:           sid.at,
			planText:     string(text),
			fixFindings:  settings.FixFindings,
			seenRunning:  true,
			send:         sendAdopted,
			model:        resolveModel(string(text), defaultModel),
		}
		switch rec := recoveryAction(id, view.status, statusOK); rec.kind {
		case recoverAdopt:
			log.Printf("plan queue: ADOPT %s (session %s) still running", name, id)
			st.mu.Lock()
			st.owned[id] = r
			st.mu.Unlock()
			emitChanged(rt)
		case recoverReclaim:
			advanceRun(rt, id, r, rec.end, true)
		default:
			if id == "" {
				id = "no-sid"
			}
			status := "none"
			if statusOK {
				status = string(view.status)
			}
			log.Printf("plan queue: ORPHAN %s (session %s, status %s) left in running/ for manual triage", name, id, status)
		}
	}
}
