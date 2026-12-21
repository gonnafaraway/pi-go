package filesystem

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Junctions are common in Windows checkouts, including on machines where
// creating a symbolic link requires an elevated token.
func TestRemoveDoesNotFollowJunction(t *testing.T) {
	root := t.TempDir()
	target, link := filepath.Join(root, "real folder"), filepath.Join(root, "alias")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(target, "preserve.txt")
	if err := os.WriteFile(marker, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(
		t.Context(),
		"powershell.exe",
		"-NoLogo",
		"-NoProfile",
		"-NonInteractive",
		"-Command",
		`$ErrorActionPreference='Stop'; New-Item -ItemType Junction -Path $env:PI_TEST_LINK -Target $env:PI_TEST_TARGET | Out-Null`,
	)
	cmd.Env = append(os.Environ(), "PI_TEST_LINK="+link, "PI_TEST_TARGET="+target)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create test junction: %v: %s", err, output)
	}
	if data, err := os.ReadFile(filepath.Join(link, "preserve.txt")); err != nil || string(data) != "original" {
		t.Fatal("missing junction target", err)
	}
	if err := RemovePath(link, true, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Fatal("junction still present", err)
	}
	if data, err := os.ReadFile(marker); err != nil || string(data) != "original" {
		t.Fatal("removed junction target", err)
	}
}
