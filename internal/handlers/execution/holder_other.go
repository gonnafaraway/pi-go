//go:build !linux && !darwin && !windows

package execution

func sameUser(int) bool { return false }
