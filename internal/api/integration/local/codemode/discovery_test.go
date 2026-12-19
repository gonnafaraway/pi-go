package codemode

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRankedSearch(t *testing.T) {
	args, _ := json.Marshal(map[string]string{"code": `return (await searchTools("read file"))[0].name`})
	out, err := New(new(fake)).Execute(t.Context(), "codemode", args)
	if err != nil || !strings.Contains(out, "read") {
		t.Fatal(out, err)
	}
}
