package chatops

import (
	"context"
	"encoding/json"
	"log"
	"sync"
	"time"

	"github.com/coollabsio/jean/internal/background"
	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/projects"
)

// PR auto-link: after each run, link a PR the agent opened itself
// (gh pr create in Bash) when the worktree has no link yet. Backend-owned,
// so it works with no client open.
func init() {
	core.OnStart(prAutolinkStart)
	core.OnStop(prAutolinkStop)
}

// Test seams.
var (
	prAutolinkDetect  = prDetectAndLinkPRForWorktree
	prAutolinkRefresh = background.RefreshPRStatusAfterPush
)

var (
	prAutolinkMu       sync.Mutex
	prAutolinkInFlight = map[string]bool{}
	// prAutolinkRerun: a chat:done came while the worktree's check ran (the
	// check may have looked before that run opened its PR): check once more.
	prAutolinkRerun = map[string]bool{}
	prAutolinkUnsub func()
)

func prAutolinkStart(rt *core.Runtime) {
	unsub := rt.Subscribe(func(event string, payload json.RawMessage) {
		prAutolinkOnEvent(rt, event, payload)
	})
	prAutolinkMu.Lock()
	prAutolinkUnsub = unsub
	prAutolinkMu.Unlock()
}

func prAutolinkStop(*core.Runtime) {
	prAutolinkMu.Lock()
	unsub := prAutolinkUnsub
	prAutolinkUnsub = nil
	prAutolinkMu.Unlock()
	if unsub != nil {
		unsub()
	}
}

// prAutolinkWorktreeID reads worktree_id (or worktreeId) from an event payload.
func prAutolinkWorktreeID(payload json.RawMessage) string {
	var p struct {
		Snake string `json:"worktree_id"`
		Camel string `json:"worktreeId"`
	}
	if json.Unmarshal(payload, &p) != nil {
		return ""
	}
	if p.Snake != "" {
		return p.Snake
	}
	return p.Camel
}

// prAutolinkOnEvent runs inside Emit: it only starts the check in a
// goroutine, at most one per worktree at a time. Events during a check
// collapse into one more check after it.
func prAutolinkOnEvent(rt *core.Runtime, event string, payload json.RawMessage) {
	if event != "chat:done" {
		return
	}
	id := prAutolinkWorktreeID(payload)
	if id == "" {
		return
	}
	prAutolinkMu.Lock()
	if prAutolinkInFlight[id] {
		prAutolinkRerun[id] = true
		prAutolinkMu.Unlock()
		return
	}
	prAutolinkInFlight[id] = true
	prAutolinkMu.Unlock()

	go func() {
		for {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			prAutolinkRun(ctx, rt, id)
			cancel()
			prAutolinkMu.Lock()
			again := prAutolinkRerun[id]
			delete(prAutolinkRerun, id)
			if !again {
				delete(prAutolinkInFlight, id)
			}
			prAutolinkMu.Unlock()
			if !again {
				return
			}
		}
	}()
}

// prAutolinkNeedsLink: a base session is never a PR head. A number without a
// URL still runs: detection fills the URL.
func prAutolinkNeedsLink(w *projects.Worktree) bool {
	return w.SessionType != projects.SessionBase && !(w.PRNumber != nil && w.PRURL != nil)
}

func prAutolinkRun(ctx context.Context, rt *core.Runtime, id string) {
	data, err := projects.LoadProjectsData(rt)
	if err != nil {
		return
	}
	w := data.FindWorktree(id)
	if w == nil || !prAutolinkNeedsLink(w) {
		return
	}
	path := w.Path
	link, err := prAutolinkDetect(ctx, rt, id, path)
	if err != nil {
		// No forge remote, gh not signed in, offline: not an error for the run.
		log.Printf("PR auto-link skipped for %s: %v", id, err)
		return
	}
	if link == nil {
		return
	}
	log.Printf("Auto-linked PR #%d to worktree %s", link.PRNumber, id)
	rt.EmitCacheInvalidation("projects")
	prAutolinkRefresh(rt, id, path, link.PRNumber, link.PRURL)
}
