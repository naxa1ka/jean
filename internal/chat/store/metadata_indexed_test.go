package store

import (
	"sync"
	"testing"
	"time"

	"github.com/coollabsio/jean/internal/chat/model"
)

// A session save (WithSessionsMut) that read the metadata before a mark
// change must not write the old marks back over it.
func TestWithExistingMetadataMutIndexedWaitsForSessionsWriteBack(t *testing.T) {
	rt := newRuntime(t)
	must(t, WithSessionsMut(rt, "wt", func(s *model.WorktreeSessions) error {
		session := model.NewSession("Session", 1, model.BackendClaude)
		session.ID = "s1"
		session.Labels = []model.LabelData{{Name: "old", Color: "#ff0000"}}
		s.Sessions = append(s.Sessions, session)
		return nil
	}))

	read := make(chan struct{})
	release := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		err := WithSessionsMut(rt, "wt", func(s *model.WorktreeSessions) error {
			close(read) // the copy with "old" is loaded
			<-release
			s.FindSession("s1").Name = "Renamed" // forces the write-back
			return nil
		})
		if err != nil {
			t.Error(err)
		}
	}()
	<-read
	go func() {
		defer wg.Done()
		err := WithExistingMetadataMutIndexed(rt, "s1", func(m *model.SessionMetadata) {
			m.Labels = []model.LabelData{{Name: "new", Color: "#ff0000"}}
		})
		if err != nil {
			t.Error(err)
		}
	}()
	time.Sleep(50 * time.Millisecond) // let the mark change try to run first
	close(release)
	wg.Wait()

	m := mustLoad(t, rt, "s1")
	if m.Name != "Renamed" {
		t.Fatalf("name = %q, want the session save", m.Name)
	}
	if len(m.Labels) != 1 || m.Labels[0].Name != "new" {
		t.Fatalf("labels = %+v, want the mark change", m.Labels)
	}
}
