package packages

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// prepare verifies the exact asset before extracting regular files into
// a private staging directory. Archive paths are never used as disk paths.
func (r release) prepare(dir, stage string, commands []string) error {
	file, err := os.Open(filepath.Join(dir, r.archive()))
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	if err = verifyArchive(file, dir, r.archive()); err != nil {
		return err
	}
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	wanted := make(map[string]string, len(commands))
	for _, command := range commands {
		wanted[r.base()+"/"+command] = filepath.Join(stage, command)
	}
	if r.platform == "windows" {
		err = extractZip(file, wanted)
	} else {
		err = extractTar(file, wanted)
	}
	if err != nil {
		return err
	}
	for _, command := range commands {
		if err := r.checkBinary(filepath.Join(stage, command), command); err != nil {
			return fmt.Errorf("%s: %w", command, err)
		}
	}
	return nil
}

func (r release) checkBinary(next, command string) error {
	info, err := buildinfo.ReadFile(next)
	if err != nil {
		return fmt.Errorf("read Go build metadata: %w", err)
	}
	if info.Path != moduleName+"/cmd/"+strings.TrimSuffix(command, ".exe") || info.Main.Path != moduleName {
		return errors.New("unexpected release executable")
	}
	var platform, arch string
	for _, setting := range info.Settings {
		switch setting.Key {
		case "GOOS":
			platform = setting.Value
		case "GOARCH":
			arch = setting.Value
		}
	}
	if platform != r.platform || arch != r.arch {
		return fmt.Errorf("unexpected platform %s/%s", platform, arch)
	}
	return nil
}

func verifyArchive(file io.Reader, dir, name string) error {
	sums, err := os.Open(filepath.Join(dir, "SHA256SUMS"))
	if err != nil {
		return err
	}
	defer func() { _ = sums.Close() }()
	scanner := bufio.NewScanner(sums)
	var expected string
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) != 2 || strings.TrimPrefix(fields[1], "./") != name {
			continue
		}
		if expected != "" {
			return errors.New("ambiguous release checksum")
		}
		expected = fields[0]
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if len(expected) != sha256.Size*2 {
		return fmt.Errorf("missing SHA-256 for %s", name)
	}
	digest := sha256.New()
	if _, err = io.Copy(digest, file); err != nil {
		return err
	}
	if !strings.EqualFold(hex.EncodeToString(digest.Sum(nil)), expected) {
		return fmt.Errorf("SHA-256 mismatch for %s", name)
	}
	return nil
}

func extractZip(file *os.File, wanted map[string]string) error {
	info, err := file.Stat()
	if err != nil {
		return err
	}
	z, err := zip.NewReader(file, info.Size())
	if err != nil {
		return err
	}
	for _, entry := range z.File {
		next, ok := wanted[entry.Name]
		if !ok {
			continue
		}
		if !entry.Mode().IsRegular() {
			return fmt.Errorf("expected a regular file for %s", entry.Name)
		}
		src, err := entry.Open()
		if err != nil {
			return err
		}
		if err := errors.Join(stageBinary(src, next), src.Close()); err != nil {
			return err
		}
	}
	return nil
}

func extractTar(file io.Reader, wanted map[string]string) error {
	gz, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(io.LimitReader(gz, 512<<20))
	for {
		entry, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if next, ok := wanted[entry.Name]; ok {
			if entry.Typeflag != tar.TypeReg {
				return fmt.Errorf("expected a regular file for %s", entry.Name)
			}
			if err := stageBinary(tr, next); err != nil {
				return err
			}
		}
	}
}

func stageBinary(src io.Reader, next string) error {
	const limit = 128 << 20
	dst, err := os.OpenFile(next, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	n, err := io.Copy(dst, io.LimitReader(src, limit+1))
	if err == nil && (n == 0 || n > limit) {
		err = errors.New("invalid release executable size")
	}
	if err == nil {
		err = dst.Sync()
	}
	return errors.Join(err, dst.Close())
}
