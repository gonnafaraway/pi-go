package processgroup

import (
	"context"
	"errors"
	"io"
	"math"
	"net"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestProcessFixture(t *testing.T) {
	addr := os.Getenv("PI_TEST_CHILD_ADDR")
	if addr == "" {
		return
	}
	if os.Getenv("PI_TEST_GRANDCHILD") == "1" {
		conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close() }()
		if _, err = conn.Write([]byte("X")); err != nil {
			t.Fatal(err)
		}
		time.Sleep(30 * time.Second)
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestProcessFixture$")
	cmd.Env = append(os.Environ(), "PI_TEST_GRANDCHILD=1")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
}

func TestCancellationReachesGrandchild(t *testing.T) {
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	if err = listener.SetDeadline(time.Now().Add(15 * time.Second)); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.Command(os.Args[0], "-test.run=^TestProcessFixture$")
	cmd.Env = append(os.Environ(), "PI_TEST_CHILD_ADDR="+listener.Addr().String())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, cmd) }()
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if err = conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	var token [1]byte
	if _, err = io.ReadFull(conn, token[:]); err != nil || token[0] != 'X' {
		t.Fatal(err)
	}
	cancel()
	if err = <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err = conn.Read(token[:]); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatal("grandchild connection survived", err)
	}
}

func TestTimeout(t *testing.T) {
	if d, err := Timeout(nil); err != nil || d != 0 {
		t.Fatal(d, err)
	}
	for _, value := range []float64{-1, 0, math.NaN(), math.Inf(1), 2147483.648} {
		if _, err := Timeout(&value); err == nil {
			t.Fatal(value)
		}
	}
	for value, want := range map[float64]time.Duration{0.25: 250 * time.Millisecond, 0.0001: time.Millisecond, 2147483.647: math.MaxInt32 * time.Millisecond} {
		if got, err := Timeout(&value); err != nil || got != want {
			t.Fatal(value, got, err)
		}
	}
}
