//go:build !linux

package filewatch

import "runtime"

// Open directory handles on Windows can prevent renaming a watched tree.
func watchByPolling([]WatchTarget) bool { return runtime.GOOS == "windows" }
