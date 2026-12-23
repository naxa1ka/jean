// Package planqueue is the plan queue of a worktree: plan files that wait in
// <worktree>/.jean/plans/ run one after another, each in a new session, and
// move to done/, failed/ or paused/ when the session ends.
//
// The package keeps the on-disk format of the old jean-queue runner and the
// Rust fork of Jean (buckets, the QUEUE_PAUSED marker, .jean/blocked/*.md,
// <plan>.sid.txt, the NNN- prefix and the gate comments in the plan header),
// so all of them can read the same folder. See docs/developer/plan-queue.md.
//
// The pure core is outcome.go, gates.go and files.go (outcome rules,
// dependency gates, file helpers). queue.go and commands.go read and change a
// queue through Jean commands; state.go is the runner state they share.
// scheduler.go is the background runner and rules.go its pure decisions.
package planqueue
