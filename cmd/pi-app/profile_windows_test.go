package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProfileName(t *testing.T) {
	// Pi.Core.Tests/PiProfileTests.cs in the original Windows application.
	got, err := profileName(`C:\Users\ck\.pi\p4\default`)
	if err != nil || got != "75e4f6923b84a9aafad2ff0ad62ceba0b1e85c2c69582b9491b96a899362b97e" {
		t.Fatal(got, err)
	}
	if _, err := profileName("\xff"); err == nil {
		t.Fatal("accepted invalid UTF-8")
	}
}

func TestProfileDirectory(t *testing.T) {
	dir := t.TempDir()
	got, err := realDirectory(strings.ToUpper(dir) + `\`)
	if err != nil {
		t.Fatal(err)
	}
	wantInfo, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	gotInfo, err := os.Stat(got)
	if err != nil || !os.SameFile(wantInfo, gotInfo) {
		t.Fatal(dir, got, err)
	}
	other, err := realDirectory(`\\?\` + dir)
	if err != nil || other != got {
		t.Fatal(got, other, err)
	}
	missing := filepath.Join(dir, "A", "B")
	if before, err := realDirectory(missing); err != nil || before != missing {
		t.Fatal(before, err)
	}
	if got := plainPath(`\\?\UNC\server\share\pi`); got != `\\server\share\pi` {
		t.Fatal(got)
	}
}
