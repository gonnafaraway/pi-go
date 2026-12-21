package resources

import "testing"

func TestExpand(t *testing.T) {
	lib := Library{"/review": `$1 | ${2:-code} | ${@:2:1} | $@`, "/skill:test": "run"}
	for in, want := range map[string]string{
		`/review "a b" c d`: "a b | c | c | a b c d",
		"/review":           " | code |  | ",
		"/skill:test x":     "run\nx",
		"/other":            "/other",
	} {
		if got := lib.Expand(in); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}
