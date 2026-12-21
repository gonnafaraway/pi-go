package filewatch

import (
	"path/filepath"

	"golang.org/x/sys/unix"
)

// These file systems can change without generating local inotify events.
func watchByPolling(targets []WatchTarget) bool {
	for _, target := range targets {
		for dir := target.Path; ; dir = filepath.Dir(dir) {
			var stat unix.Statfs_t
			if unix.Statfs(dir, &stat) == nil {
				switch uint32(stat.Type) {
				case 0x6969,
					0x517b,
					0xff534d42,
					0xfe534d42,
					0x65735546,
					0x01021997,
					0x0bd00bd0,
					0x47504653,
					0x00c36400,
					0x5346414f,
					0x6b414653,
					0x5dca2df5:
					return true
				}
				break
			}
			if dir == filepath.Dir(dir) {
				break
			}
		}
	}
	return false
}
