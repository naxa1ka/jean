package planqueue

import (
	"fmt"
	"path/filepath"
)

// Findings review: phases after a plan run (plan → triage → fix). Pure, no
// IO. Port of the fork's findings.rs. The loop guard is structural:
// afterPhase(phaseFix, ...) returns only a finish, and an unknown phase on
// disk maps to phaseFix.

type phase int

const (
	phasePlan phase = iota
	phaseTriage
	phaseFix
)

func (p phase) String() string {
	switch p {
	case phaseTriage:
		return "triage"
	case phaseFix:
		return "fix"
	}
	return "plan"
}

func parsePhase(text string) (phase, bool) {
	switch text {
	case "plan":
		return phasePlan, true
	case "triage":
		return phaseTriage, true
	case "fix":
		return phaseFix, true
	}
	return phasePlan, false
}

// reasonPrefix is the prefix of a failure reason of this phase.
func (p phase) reasonPrefix() string {
	switch p {
	case phaseTriage:
		return "findings triage: "
	case phaseFix:
		return "findings fix: "
	}
	return ""
}

// findingsPath: <worktree>/.jean/findings/<plan file name>
func findingsPath(worktree, planFileName string) string {
	return filepath.Join(worktree, ".jean", "findings", planFileName)
}

// fixPlanPath: <worktree>/.jean/findings/<plan stem>.fix.md
func fixPlanPath(worktree, planFileName string) string {
	return filepath.Join(worktree, ".jean", "findings", planStem(planFileName)+".fix.md")
}

// triageOutcome is the outcome of a triage run. It makes no commit, so it
// does not use decideOutcome.
func triageOutcome(end runEnd, blocked bool, seenRunning *bool) (bucket, string) {
	if end == runError {
		return bucketFailed, "session error"
	}
	if blocked {
		return bucketFailed, "blocker marker in .jean/blocked/"
	}
	if seenRunning != nil && !*seenRunning {
		return bucketFailed, "session never ran"
	}
	return bucketDone, ""
}

// next is what happens after a phase: start another phase, or finish the
// plan into bucket with reason.
type next struct {
	start  bool
	phase  phase
	bucket bucket
	reason string
}

func startNext(p phase) next { return next{start: true, phase: p} }

func finishNext(b bucket, reason string) next { return next{bucket: b, reason: reason} }

// afterPhase: what happens after the run of p ended with the outcome (b, reason).
func afterPhase(p phase, b bucket, reason string, fixFindings, findingsExists, fixPlanExists bool) next {
	switch p {
	case phasePlan:
		if b == bucketDone && fixFindings && findingsExists {
			return startNext(phaseTriage)
		}
		return finishNext(b, reason)
	case phaseTriage:
		switch {
		case b != bucketDone:
			return finishNext(bucketFailed, "findings triage: "+reason)
		case fixPlanExists:
			return startNext(phaseFix)
		default:
			return finishNext(bucketDone, "")
		}
	}
	switch b {
	case bucketDone:
		return finishNext(bucketDone, "")
	case bucketPending:
		return finishNext(bucketFailed, "findings fix: session never ran")
	}
	return finishNext(bucketFailed, "findings fix: "+reason)
}

// recoveryTarget is the session to check and the phase of a plan found in
// running/. A phaseSid with a missing or unknown phase maps to phaseFix, so
// a damaged file can never start a phase.
func recoveryTarget(s sidFile) (string, phase) {
	if s.phaseSid == "" {
		return s.sessionID, phasePlan
	}
	p, ok := parsePhase(s.phase)
	if !ok {
		p = phaseFix
	}
	return s.phaseSid, p
}

// reportInstruction is appended to the plan message (only in startPlan) when
// findings review is on.
func reportInstruction(planFileName string) string {
	return "When the work of this plan is complete, write every finding from it (bugs, failed or " +
		"skipped checks, risks, security issues, gaps against 'Done when') to " +
		"`.jean/findings/" + planFileName + "` (create the directory): one block per finding with finding, " +
		"location, impact and suggestion. If there are no findings, do not create the file. Do not commit " +
		"this file."
}

// triagePrompt is the message of the triage session. startHead "" = unknown.
func triagePrompt(planText, planFileName, startHead string) string {
	stem := planStem(planFileName)
	diff := "the diff against the base branch that the plan names"
	if startHead != "" {
		diff = fmt.Sprintf("`git diff %s..HEAD`", startHead)
	}
	return "You are a separate reviewer of a finished plan-queue slice. Read the plan below, the " +
		"changes (" + diff + ") and `.jean/findings/" + planFileName + "`. Do not change, commit or push code in " +
		"this session.\n\n" +
		"For each finding decide: is it real (verify it in the code), is it in the scope of this slice " +
		"(caused by its changes, or necessary for its Goal / \"Done when\"), is a fix worth it now. Write " +
		"`fix` or `no fix` and a one-line reason under a `## Triage` heading in the findings file.\n\n" +
		"If at least one finding is `fix`: write a cold-start fix plan to `.jean/findings/" + stem + ".fix.md` " +
		"with Goal, Context (repo path, the current branch, files to read), Steps, Verification (the " +
		"commands of the slice), Done when and a Stop rule. The plan must tell its reader to make at " +
		"least one new commit, to push to the current branch, to open no new branch or PR, and to write " +
		"`.jean/blocked/<name>.md` when blocked.\n\n" +
		"If no finding is `fix`: do not write a fix plan. Findings out of scope stay in the findings file " +
		"for the user.\n\n" +
		"--- PLAN START ---\n" + planText + "\n--- PLAN END ---"
}
