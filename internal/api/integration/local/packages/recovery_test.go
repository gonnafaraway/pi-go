package packages

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestReleaseLockProcess(t *testing.T) {
	if os.Getenv("PI_TEST_RELEASE_LOCK_CHILD") == "yes" {
		if _, err := lockRelease("."); err != nil {
			t.Fatal(err)
		}
		// Simulate process death without running defers or removing the lock file.
		os.Exit(17)
	}
	dir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestReleaseLockProcess$")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PI_TEST_RELEASE_LOCK_CHILD=yes")
	var exit *exec.ExitError
	if out, err := cmd.CombinedOutput(); !errors.As(err, &exit) || exit.ExitCode() != 17 {
		t.Fatal(err, string(out))
	}
	lock, err := lockRelease(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Close() }()
	if other, err := lockRelease(dir); err == nil {
		_ = other.Close()
		t.Fatal("two concurrent writers")
	}
}

func TestReleaseRejectsForeignJournal(t *testing.T) {
	dir := t.TempDir()
	r := release{platform: "linux", arch: "amd64"}
	for _, data := range []string{"{", "{}", `{"../pi":{"before":"a","after":"b"}}`, `{"pi":{"before":"abc","after":"def"}}`} {
		if err := os.WriteFile(filepath.Join(dir, releaseJournal), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := r.recoverBundle(dir); err == nil {
			t.Fatal(data)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, ".pi-installing"), 0o700); err != nil {
		t.Fatal(err)
	}
	if lock, err := lockRelease(dir); err == nil {
		_ = lock.Close()
		t.Fatal("accepted a foreign directory")
	}
}

func TestReleaseJournalRedundancy(t *testing.T) {
	const data = `{"pi":{"before":"a","after":"b"}}`
	for _, tc := range []struct {
		name, primary, copyData string
		reject                  bool
	}{
		{"legacy", data, "", false},
		{"lost primary", "", data, false},
		{"short primary", data[:8], data, false},
		{"short copy", data, data[:8], false},
		{"conflict", data, strings.Replace(data, "a", "c", 1), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, content := range map[string]string{releaseJournal: tc.primary, journalCopy: tc.copyData} {
				if content != "" {
					if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
						t.Fatal(err)
					}
				}
			}
			if pending, err := hasPendingBundle(dir); !pending || err != nil {
				t.Fatal(pending, err)
			}
			raw, err := readJournal(dir)
			if (err != nil) != tc.reject || !tc.reject && string(raw) != data {
				t.Fatal(string(raw), err)
			}
			if tc.reject {
				return
			}
			if err := finishBundle(dir); err != nil {
				t.Fatal(err)
			}
			if pending, err := hasPendingBundle(dir); pending || err != nil {
				t.Fatal(pending, err)
			}
		})
	}
}

// Use extracted pi-go binaries. A trailing marker distinguishes the two
// generations while leaving Go build metadata and the input archive intact.
func testBundleRecovery(t *testing.T, r release, folder string) {
	t.Helper()
	if r.platform != runtime.GOOS || r.arch != runtime.GOARCH {
		return
	}
	commands := r.commands()
	for _, mode := range []string{"partial", "missing", "changed", "complete", "lost-journal", "short-journal"} {
		t.Run(mode, func(t *testing.T) {
			dir, stage := t.TempDir(), t.TempDir()
			for _, name := range commands {
				src := filepath.Join(folder, name)
				// Only the staged copy gets a marker. The installed files are hard
				// links to the read-only original and are only ever renamed.
				if err := os.Link(src, filepath.Join(dir, name)); err != nil {
					t.Fatal(err)
				}
				f, err := os.Open(src)
				if err != nil {
					t.Fatal(err)
				}
				if err := errors.Join(
					stageBinary(io.MultiReader(f, strings.NewReader(mode)), filepath.Join(stage, name)),
					f.Close(),
				); err != nil {
					t.Fatal(err)
				}
			}
			if err := recordBundle(dir, stage, commands); err != nil {
				t.Fatal(err)
			}
			for _, name := range commands {
				if name == r.binary() && mode != "complete" {
					if mode == "missing" {
						path := filepath.Join(dir, name)
						if err := os.Rename(path, path+".previous"); err != nil {
							t.Fatal(err)
						}
					}
					break
				}
				if err := r.replace(filepath.Join(stage, name), filepath.Join(dir, name)); err != nil {
					t.Fatal(name, err)
				}
			}
			switch mode {
			case "lost-journal":
				if err := os.Remove(filepath.Join(dir, releaseJournal)); err != nil {
					t.Fatal(err)
				}
			case "short-journal":
				if err := os.Truncate(filepath.Join(dir, releaseJournal), 8); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "changed" {
				// Replace the last companion's backup with an unrelated regular file.
				// Recovery must check it before undoing even the first companion.
				path := filepath.Join(dir, commands[len(commands)-2]) + ".previous"
				if err := os.Rename(path, path+".saved"); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("unrelated"), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := r.recoverBundle(dir); err == nil {
					t.Fatal("accepted modified backup")
				}
				if data, err := os.ReadFile(path); err != nil || string(data) != "unrelated" {
					t.Fatal(string(data), err)
				}
				if _, err := os.Stat(filepath.Join(dir, commands[0]) + ".previous"); err != nil {
					t.Fatal("premature rollback", err)
				}
				if err := os.Rename(path+".saved", path); err != nil {
					t.Fatal(err)
				}
			}
			if err := r.recoverBundle(dir); err != nil {
				t.Fatal(err)
			}
			if err := r.recoverBundle(dir); err != nil {
				t.Fatal("second recovery", err)
			}
			if pending, err := hasPendingBundle(dir); err != nil || pending {
				t.Fatal("pending journal after recovery", err)
			}
			for _, name := range commands {
				original, err := binaryDigest(filepath.Join(folder, name))
				if err != nil {
					t.Fatal(err)
				}
				current, err := binaryDigest(filepath.Join(dir, name))
				if err != nil || (current == original) != (mode != "complete") {
					t.Fatal(mode, name, err)
				}
			}
		})
	}
}
