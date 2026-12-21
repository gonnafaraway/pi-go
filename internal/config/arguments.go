package config

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

func appendPath(dest *string) func(string) error {
	return func(value string) error {
		if *dest != "" {
			*dest += string(os.PathListSeparator)
		}
		*dest += value
		return nil
	}
}

func promptSource(input string, stderr io.Writer) string {
	if info, err := os.Stat(input); err == nil && info.Mode().IsRegular() {
		data, err := os.ReadFile(input)
		if err == nil {
			return strings.TrimPrefix(string(data), "\ufeff")
		}
		_, _ = fmt.Fprintf(stderr, "Could not read system prompt file %q: %v\n", input, err)
	}
	return input
}

// orderedArgs keeps flags after positional inputs visible to the standard flag parser.
func orderedArgs(f *flag.FlagSet, args []string) []string {
	var flags, inputs []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			inputs = append(inputs, args[i+1:]...)
			break
		}
		if arg == "-" || !strings.HasPrefix(arg, "-") {
			inputs = append(inputs, arg)
			continue
		}
		flags = append(flags, arg)
		name, _, hasValue := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		opt := f.Lookup(name)
		if opt == nil || hasValue {
			continue
		}
		if b, ok := opt.Value.(interface{ IsBoolFlag() bool }); ok && b.IsBoolFlag() {
			continue
		}
		if i+1 == len(args) {
			return flags
		}
		i++
		flags = append(flags, args[i])
	}
	return append(append(flags, "--"), inputs...)
}
