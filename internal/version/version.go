// Package version reports the same build version to users and MCP servers.
package version

import (
	"runtime/debug"
	"strings"
)

// Release builds inject the tag with -ldflags -X.
var tag string

func Current() string {
	if tag != "" {
		return strings.TrimPrefix(tag, "v")
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return strings.TrimPrefix(info.Main.Version, "v")
	}
	return "devel"
}
