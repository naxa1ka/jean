//go:build !windows

package planqueue

func isRetryableRename(error) bool { return false }
