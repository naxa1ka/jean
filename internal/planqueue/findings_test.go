package planqueue

import (
	"fmt"
	"path/filepath"
	"testing"
)

func TestPhaseRoundTrips(t *testing.T) {
	for _, p := range []phase{phasePlan, phaseTriage, phaseFix} {
		if got, ok := parsePhase(p.String()); !ok || got != p {
			t.Fatalf("parsePhase(%q) = %v, %v", p, got, ok)
		}
	}
	if _, ok := parsePhase("loop"); ok {
		t.Fatal(`parsePhase("loop") ok`)
	}
}

func TestPathsUseThePlanFileNameAndStem(t *testing.T) {
	if got, want := findingsPath("wt", "003-fix-login.md"), filepath.Join("wt", ".jean", "findings", "003-fix-login.md"); got != want {
		t.Fatalf("findingsPath = %q, want %q", got, want)
	}
	if got, want := fixPlanPath("wt", "003-fix-login.MD"), filepath.Join("wt", ".jean", "findings", "003-fix-login.fix.md"); got != want {
		t.Fatalf("fixPlanPath = %q, want %q", got, want)
	}
}

func TestTriageOutcomeRules(t *testing.T) {
	yes, no := true, false
	cases := []struct {
		end     runEnd
		blocked bool
		seen    *bool
		bucket  bucket
		reason  string
	}{
		{runError, true, &no, bucketFailed, "session error"},
		{runDone, true, &no, bucketFailed, "blocker marker in .jean/blocked/"},
		{runDone, false, &no, bucketFailed, "session never ran"},
		{runDone, false, &yes, bucketDone, ""},
		{runDone, false, nil, bucketDone, ""},
	}
	for i, c := range cases {
		b, r := triageOutcome(c.end, c.blocked, c.seen)
		if b != c.bucket || r != c.reason {
			t.Fatalf("case %d: got (%v, %q), want (%v, %q)", i, b, r, c.bucket, c.reason)
		}
	}
}

type afterCase struct {
	name                   string
	phase                  phase
	bucket                 bucket
	reason                 string
	fix, findings, fixPlan bool
	want                   next
}

func runAfterCases(t *testing.T, cases []afterCase) {
	t.Helper()
	for _, c := range cases {
		if got := afterPhase(c.phase, c.bucket, c.reason, c.fix, c.findings, c.fixPlan); got != c.want {
			t.Fatalf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestPlanDoneWithFindingsStartsTriage(t *testing.T) {
	runAfterCases(t, []afterCase{{"plan done", phasePlan, bucketDone, "", true, true, false, startNext(phaseTriage)}})
}

func TestPlanWithoutFindingsFileFinishes(t *testing.T) {
	runAfterCases(t, []afterCase{{"no findings", phasePlan, bucketDone, "", true, false, false, finishNext(bucketDone, "")}})
}

func TestPlanNotDoneFinishesUnchanged(t *testing.T) {
	runAfterCases(t, []afterCase{
		{"failed", phasePlan, bucketFailed, "no new commit on worktree HEAD", true, true, true,
			finishNext(bucketFailed, "no new commit on worktree HEAD")},
		{"pending", phasePlan, bucketPending, "session never ran (try 1)", true, true, true,
			finishNext(bucketPending, "session never ran (try 1)")},
	})
}

func TestPlanWithSwitchOffNeverStartsTriage(t *testing.T) {
	runAfterCases(t, []afterCase{{"switch off", phasePlan, bucketDone, "", false, true, true, finishNext(bucketDone, "")}})
}

func TestTriageFailureIsPrefixed(t *testing.T) {
	runAfterCases(t, []afterCase{{"triage failed", phaseTriage, bucketFailed, "session error", true, true, true,
		finishNext(bucketFailed, "findings triage: session error")}})
}

func TestTriageWithFixPlanStartsFix(t *testing.T) {
	runAfterCases(t, []afterCase{{"fix plan", phaseTriage, bucketDone, "", true, true, true, startNext(phaseFix)}})
}

func TestTriageWithoutFixPlanIsDone(t *testing.T) {
	runAfterCases(t, []afterCase{{"no fix plan", phaseTriage, bucketDone, "", true, true, false, finishNext(bucketDone, "")}})
}

func TestFixOutcomes(t *testing.T) {
	runAfterCases(t, []afterCase{
		{"done", phaseFix, bucketDone, "", true, true, true, finishNext(bucketDone, "")},
		{"pending", phaseFix, bucketPending, "x", true, true, true,
			finishNext(bucketFailed, "findings fix: session never ran")},
		{"failed", phaseFix, bucketFailed, "no new commit on worktree HEAD", true, true, true,
			finishNext(bucketFailed, "findings fix: no new commit on worktree HEAD")},
	})
}

func TestFixNeverStartsAPhase(t *testing.T) {
	outcomes := []struct {
		b bucket
		r string
	}{{bucketDone, ""}, {bucketFailed, "r"}, {bucketPending, "r"}}
	for _, o := range outcomes {
		for bits := 0; bits < 8; bits++ {
			n := afterPhase(phaseFix, o.b, o.r, bits&1 != 0, bits&2 != 0, bits&4 != 0)
			if n.start {
				t.Fatalf("%v %d: %+v", o, bits, n)
			}
		}
	}
}

func TestRecoveryTargetRules(t *testing.T) {
	sid := func(p, phaseSid string) sidFile {
		return sidFile{sessionID: "plan-sid", phase: p, phaseSid: phaseSid}
	}
	cases := []struct {
		sid   sidFile
		id    string
		phase phase
	}{
		{sid("", ""), "plan-sid", phasePlan},
		// A phase without phaseSid is ignored: the plan session is the target.
		{sid("fix", ""), "plan-sid", phasePlan},
		{sid("triage", "t-sid"), "t-sid", phaseTriage},
		{sid("fix", "f-sid"), "f-sid", phaseFix},
		{sid("", "x-sid"), "x-sid", phaseFix},
		{sid("bogus", "x-sid"), "x-sid", phaseFix},
	}
	for _, c := range cases {
		id, p := recoveryTarget(c.sid)
		if id != c.id || p != c.phase {
			t.Fatalf("%s: got (%q, %v), want (%q, %v)", fmt.Sprintf("%+v", c.sid), id, p, c.id, c.phase)
		}
	}
}
