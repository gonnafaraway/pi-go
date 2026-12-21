package packages

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCheckRelease(t *testing.T) {
	for _, test := range []struct {
		current, tag            string
		force, install, invalid bool
	}{
		{"0.1.0", "v0.1.0", false, false, false},
		{"0.1.0", "v0.1.0", true, true, false},
		{"0.9.9", "v0.10.0", false, true, false},
		{"1.0.0", "v0.99.0", true, false, true},
		{"devel", "v1.0.0", false, false, true},
		{"devel", "v1.0.0", true, true, false},
		{"0.1.0", "v1.0.0-beta.4", true, false, true},
		{"0.1.0", "../latest", true, false, true},
	} {
		got, err := checkRelease(test.current, test.tag, test.force)
		if got != test.install || (err != nil) != test.invalid {
			t.Error(test, got, err)
		}
	}
}

func TestReleaseArchives(t *testing.T) {
	dir := os.Getenv("PI_TEST_RELEASE_DIR")
	if dir == "" {
		t.Skip("set PI_TEST_RELEASE_DIR to a release directory with all six archives")
	}
	tag := os.Getenv("PI_TEST_RELEASE_TAG")
	if tag == "" {
		tag = "v0.1.0"
	}
	for _, platform := range []string{"windows", "linux", "darwin"} {
		for _, arch := range []string{"amd64", "arm64"} {
			r := release{tag, platform, arch}
			t.Run(r.base(), func(t *testing.T) {
				folder := t.TempDir()
				if err := r.prepare(dir, folder, r.commands()); err != nil {
					t.Fatal(err)
				}
				if got, err := r.installed(folder, false); err != nil || !slices.Equal(got, []string{r.binary()}) {
					t.Fatal(got, err)
				}
				if got, err := r.installed(folder, true); err != nil || !slices.Equal(got, r.commands()) {
					t.Fatal(got, err)
				}
				testBundleRecovery(t, r, folder)
				companion := filepath.Join(folder, r.commands()[0])
				if err := os.Remove(companion); err != nil {
					t.Fatal(err)
				}
				if got, err := r.installed(folder, true); err != nil || !slices.Equal(got, r.commands()[1:]) {
					t.Fatal(got, err)
				}
				if err := os.Link(filepath.Join(folder, r.binary()), companion); err != nil {
					t.Fatal(err)
				}
				if _, err := r.installed(folder, true); err == nil {
					t.Fatal("wrong program with matching filename accepted")
				}
			})
		}
	}
}

func TestReleaseRollback(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "pi.exe")
	stage := t.TempDir()
	r := release{"v1.0.0", "windows", "amd64"}
	for _, collision := range []bool{false, true} {
		if err := os.WriteFile(exe, []byte("original"), 0o700); err != nil {
			t.Fatal(err)
		}
		if collision {
			if err := os.WriteFile(exe+".previous", []byte("unrelated"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := r.replaceBundle(stage, dir, []string{"pi.exe"}); err == nil {
			t.Fatal("missing replacement installed")
		}
		if raw, err := os.ReadFile(exe); err != nil || string(raw) != "original" {
			t.Fatal(string(raw), err)
		}
		if collision {
			if raw, err := os.ReadFile(exe + ".previous"); err != nil || string(raw) != "unrelated" {
				t.Fatal(string(raw), err)
			}
		}
	}
}

func TestRollbackPartialBundle(t *testing.T) {
	for _, platform := range []string{"windows", "linux"} {
		t.Run(platform, func(t *testing.T) {
			r := release{"v1.0.0", platform, "amd64"}
			dir, stage := t.TempDir(), t.TempDir()
			for _, name := range r.commands() {
				if err := os.WriteFile(filepath.Join(dir, name), []byte("old "+name), 0o700); err != nil {
					t.Fatal(err)
				}
				if name != r.binary() {
					if err := os.WriteFile(filepath.Join(stage, name), []byte("new "+name), 0o700); err != nil {
						t.Fatal(err)
					}
				}
			}
			// A missing last file forces an error after every companion moved.
			if err := r.replaceBundle(stage, dir, r.commands()); err == nil {
				t.Fatal("missing replacement installed")
			}
			for _, name := range r.commands() {
				got, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil || string(got) != "old "+name {
					t.Fatal(name, string(got), err)
				}
			}
		})
	}
}

func TestArchiveChecksum(t *testing.T) {
	dir := t.TempDir()
	data := "test"
	manifest := fmt.Sprintf("%x  ./pi.zip\n", sha256.Sum256([]byte(data)))
	for _, test := range []struct {
		sums, payload string
		valid         bool
	}{
		{manifest, data, true},
		{manifest, data + "!", false},
		{manifest + manifest, data, false},
		{strings.ReplaceAll(manifest, "pi.zip", "other/pi.zip"), data, false},
		{"", data, false},
	} {
		if err := os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(test.sums), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := verifyArchive(strings.NewReader(test.payload), dir, "pi.zip"); (err == nil) != test.valid {
			t.Error(test, err)
		}
	}
}

func TestArchiveRejectsSymlinksAndOtherPaths(t *testing.T) {
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	tw := tar.NewWriter(gz)
	for _, header := range []*tar.Header{
		{Name: "../pi", Typeflag: tar.TypeReg, Mode: 0o755},
		{Name: "dir/pi", Typeflag: tar.TypeSymlink, Linkname: "../outside"},
	} {
		if err := tw.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	next := filepath.Join(t.TempDir(), "pi")
	if err := extractTar(&archive, map[string]string{"dir/pi": next}); err == nil {
		t.Fatal("extracted link")
	}
	if _, err := os.Lstat(next); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}
