// Package memory reports the process high-water mark, excluding children.
package memory

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

func Peak() *uint64 {
	var counters struct {
		Size, PageFaultCount uint32
		PeakWorkingSetSize   uintptr
		Remaining            [7]uintptr
	}
	counters.Size = uint32(unsafe.Sizeof(counters))
	proc := windows.NewLazySystemDLL("psapi.dll").NewProc("GetProcessMemoryInfo")
	ok, _, _ := proc.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&counters)), uintptr(counters.Size))
	if ok == 0 {
		return nil
	}
	return new(uint64(counters.PeakWorkingSetSize))
}
