package store

import (
	"fmt"

	"github.com/coollabsio/jean/internal/chat/model"
	"github.com/coollabsio/jean/internal/core"
)

// WithExistingMetadataMutIndexed is WithExistingMetadataMut that also holds
// the index lock of the session's worktree while it writes. WithSessionsMut
// holds that lock from its metadata read to its write-back, so it cannot
// write back a copy older than this change (for example, revert the marks of
// a mark rename). Use it for changes to fields that UpdateFromSession copies.
func WithExistingMetadataMutIndexed(rt *core.Runtime, sessionID string, f func(*model.SessionMetadata)) error {
	for attempt := 0; attempt < 3; attempt++ {
		current, err := LoadMetadata(rt, sessionID)
		if err != nil {
			return err
		}
		if current == nil {
			return fmt.Errorf("Session %s not found", sessionID)
		}
		metadata, err := mutateMetadataUnderIndexLock(rt, current.WorktreeID, sessionID, f)
		if err != nil {
			return err
		}
		if metadata != nil {
			// The index lock is free again: this takes it.
			return UpdateSessionIndexUnreadSummary(rt, metadata)
		}
		// The session moved to another worktree in between: lock that one.
	}
	return fmt.Errorf("Session %s keeps moving between worktrees", sessionID)
}

// mutateMetadataUnderIndexLock takes the index lock, then the metadata lock
// (the store's lock order). It returns nil, nil when the session is no
// longer in worktreeID.
func mutateMetadataUnderIndexLock(rt *core.Runtime, worktreeID, sessionID string, f func(*model.SessionMetadata)) (*model.SessionMetadata, error) {
	ilock := indexLock(worktreeID)
	ilock.Lock()
	defer ilock.Unlock()
	mlock := metadataLock(sessionID)
	mlock.Lock()
	defer mlock.Unlock()
	m, err := loadMetadataLocked(rt, sessionID)
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, fmt.Errorf("Session %s not found", sessionID)
	}
	if m.WorktreeID != worktreeID {
		return nil, nil
	}
	prior := m.RunStateStamp()
	f(m)
	if err := saveMetadataLocked(rt, m, &prior); err != nil {
		return nil, err
	}
	return m, nil
}
