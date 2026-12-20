package roam

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

func pipeName(dir string) string {
	socket := strings.ToLower(filepath.Join(dir, "server.sock"))
	hash := sha256.Sum256([]byte(socket))
	return `\\.\pipe\p4-` + hex.EncodeToString(hash[:16])
}

func dial(ctx context.Context, dir string) (net.Conn, error) {
	return winio.DialPipeAccessImpLevel(
		ctx,
		pipeName(dir),
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		winio.PipeImpLevelIdentification,
	)
}

func proof(key []byte, nonce string) string {
	mac := hmac.New(sha256.New, key)
	_, _ = io.WriteString(mac, "p4-channel-v1\x00"+nonce)
	return hex.EncodeToString(mac.Sum(nil))
}

func verify(dir string, conn net.Conn, scan *bufio.Scanner) error {
	f, err := os.Open(filepath.Join(dir, "server.key"))
	if err != nil {
		return ErrUnproven
	}
	defer func() { _ = f.Close() }()
	key, err := io.ReadAll(io.LimitReader(f, 65))
	defer clear(key)
	if err != nil || len(key) != 64 {
		return ErrUnproven
	}
	var random [16]byte
	if _, err = rand.Read(random[:]); err != nil {
		return err
	}
	nonce := hex.EncodeToString(random[:])
	if _, err = io.WriteString(conn, nonce+"\n"); err != nil {
		return err
	}
	if !scan.Scan() || !hmac.Equal(scan.Bytes(), []byte(proof(key, nonce))) {
		return ErrUnproven
	}
	return nil
}
