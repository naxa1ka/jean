package planqueue

import (
	"fmt"
	"testing"
)

func boolPtr(b bool) *bool { return &b }

// Ports the tests of jean-core/src/plan_queue/outcome.rs.
func TestDecideOutcome(t *testing.T) {
	base := func(edit func(*runFacts)) runFacts {
		f := runFacts{status: runDone, head: "b", startHead: "a", seenRunning: boolPtr(true)}
		if edit != nil {
			edit(&f)
		}
		return f
	}
	tests := []struct {
		name       string
		facts      runFacts
		wantBucket bucket
		wantReason string
		anyReason  bool
	}{
		{"new_commit_means_done", base(nil), bucketDone, "", false},
		{"session_error_fails_even_with_new_commit", base(func(f *runFacts) { f.status = runError }),
			bucketFailed, "session error", false},
		{"blocker_marker_fails_the_plan", base(func(f *runFacts) {
			f.blocked = true
			f.seenRunning = boolPtr(false)
			f.head = "a"
		}), bucketFailed, "blocker marker in .jean/blocked/", false},
		{"missing_head_fails", base(func(f *runFacts) { f.head = "" }),
			bucketFailed, "cannot read git HEAD", false},
		{"ran_without_commit_fails", base(func(f *runFacts) { f.head = "a" }),
			bucketFailed, "no new commit on worktree HEAD", false},
		{"never_ran_goes_back_to_pending", base(func(f *runFacts) {
			f.head = "a"
			f.seenRunning = boolPtr(false)
		}), bucketPending, "session never ran (try 1); plan re-queued", false},
		{"never_ran_fails_after_last_try", base(func(f *runFacts) {
			f.head = "a"
			f.seenRunning = boolPtr(false)
			f.tries = maxUnstartedTries - 1
		}), bucketFailed, fmt.Sprintf("session never ran (%d tries)", maxUnstartedTries), false},
		{"unknown_run_state_keeps_old_rule", base(func(f *runFacts) {
			f.head = "a"
			f.seenRunning = nil
		}), bucketFailed, "", true},
		{"no_start_head_keeps_old_rule", base(func(f *runFacts) {
			f.startHead = ""
			f.seenRunning = boolPtr(false)
		}), bucketFailed, "no new commit on worktree HEAD", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, reason := decideOutcome(tt.facts)
			if b != tt.wantBucket || (!tt.anyReason && reason != tt.wantReason) {
				t.Fatalf("got (%v, %q), want (%v, %q)", b, reason, tt.wantBucket, tt.wantReason)
			}
		})
	}
}
