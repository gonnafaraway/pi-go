//go:build !windows && !linux && !darwin

package memory

func Peak() *uint64 { return nil }
