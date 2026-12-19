package planqueue

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A reader holds the plan open for a short time: the rename retry moves it.
func TestMoveIntoRetriesWhileAReaderHoldsTheFile(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "001-a.md")
	touch(t, src)
	f, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(2 * renameRetryDelay)
		_ = f.Close()
	}()
	dest, err := moveInto(src, filepath.Join(dir, "done"))
	if err != nil {
		t.Fatal(err)
	}
	if !exists(dest) || exists(src) {
		t.Fatalf("destExists=%v srcExists=%v", exists(dest), exists(src))
	}
}

// A reader holds the plan open for the whole move: the plan is never left in
// two buckets.
func TestMoveIntoNeverLeavesTwoCopies(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "001-a.md")
	touch(t, src)
	f, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	dest, err := moveInto(src, filepath.Join(dir, "done"))
	want := filepath.Join(dir, "done", "001-a.md")
	if err == nil {
		if dest != want || !exists(want) || exists(src) {
			t.Fatalf("moved but destExists=%v srcExists=%v", exists(want), exists(src))
		}
		return
	}
	if !exists(src) || exists(want) {
		t.Fatalf("failed move: srcExists=%v destExists=%v", exists(src), exists(want))
	}
}
