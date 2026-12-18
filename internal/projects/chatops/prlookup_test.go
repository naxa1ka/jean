package chatops

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/coollabsio/jean/internal/platform"
)

// A command that hangs (here git waiting on stdin) is killed when the context
// ends, so the PR auto-link timeout reaches gh.
func TestRunCmdCtxKillsHungCommandOnContextDone(t *testing.T) {
	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stdinR.Close()
	defer stdinW.Close()
	cmd := platform.SilentCommand("git", "hash-object", "--stdin")
	cmd.Stdin = stdinR

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = runCmdCtx(ctx, cmd)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err %v, want deadline exceeded", err)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("returned after %v", elapsed)
	}
}

func TestRunCmdCtxReportsExitStatus(t *testing.T) {
	r, err := runCmdCtx(t.Context(), platform.SilentCommand("git", "--version"))
	if err != nil || !r.ok || r.stdout == "" {
		t.Fatalf("git --version: %+v, %v", r, err)
	}
	r, err = runCmdCtx(t.Context(), platform.SilentCommand("git", "no-such-subcommand"))
	if err != nil || r.ok {
		t.Fatalf("failing git: %+v, %v", r, err)
	}
}
