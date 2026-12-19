package serverupdate

import (
	"context"
	"strings"
	"testing"
)

// The fork turns self-update off: a release build reports no update and
// refuses to install one, on desktop and headless hosts alike.
func TestForkBuildRefusesSelfUpdate(t *testing.T) {
	SelfUpdate = false
	t.Cleanup(func() { SelfUpdate = true })

	status, err := CheckServerUpdate(context.Background())
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if status.UpdateAvailable || status.CanUpdate || status.Reason == nil || !strings.Contains(*status.Reason, "fork build") {
		t.Errorf("check status = %+v", status)
	}
	if _, err := ApplyServerUpdate(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "fork build") {
		t.Errorf("apply err = %v", err)
	}
}
