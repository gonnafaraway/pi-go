//go:build linux || darwin

package memory

import (
	"runtime"
	"syscall"
)

func Peak() *uint64 {
	var u syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &u) != nil || u.Maxrss <= 0 {
		return nil
	}
	n := uint64(u.Maxrss)
	if runtime.GOOS == "linux" {
		n *= 1024
	}
	return &n
}
