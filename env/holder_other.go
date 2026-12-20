//go:build !linux && !darwin && !windows

package env

func sameUser(int) bool { return false }
