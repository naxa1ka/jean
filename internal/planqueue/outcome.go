package planqueue

import "fmt"

// maxUnstartedTries: a session that never ran is sent again up to this many
// times in total, then the plan fails.
const maxUnstartedTries = 3

type bucket int

const (
	bucketDone bucket = iota
	bucketFailed
	bucketPending
)

type runEnd int

const (
	runDone runEnd = iota
	runError
)

// runFacts are the facts about one finished plan session.
type runFacts struct {
	status runEnd
	// blocked: .jean/blocked/ has a *.md file.
	blocked bool
	// head is the worktree HEAD now; startHead the HEAD when the plan was
	// claimed. "" = unknown.
	head, startHead string
	// seenRunning: false = the session was never seen running; nil = not
	// known (startup recovery), which keeps the old rule.
	seenRunning *bool
	// tries: earlier "never ran" tries of this plan.
	tries int
}

// decideOutcome returns the bucket and a reason (empty for done). Same branch
// order and reason texts as jean-queue outcome.mjs.
func decideOutcome(f runFacts) (bucket, string) {
	if f.status == runError {
		return bucketFailed, "session error"
	}
	if f.blocked {
		return bucketFailed, "blocker marker in .jean/blocked/"
	}
	if f.head == "" {
		return bucketFailed, "cannot read git HEAD"
	}
	if f.startHead != "" {
		if f.head != f.startHead {
			return bucketDone, ""
		}
		// The plan message was probably lost. Send it again, but do not let
		// the next plan start: it would run without this one.
		if f.seenRunning != nil && !*f.seenRunning {
			n := f.tries + 1
			if n < maxUnstartedTries {
				return bucketPending, fmt.Sprintf("session never ran (try %d); plan re-queued", n)
			}
			return bucketFailed, fmt.Sprintf("session never ran (%d tries)", n)
		}
	}
	return bucketFailed, "no new commit on worktree HEAD"
}
