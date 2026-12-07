package ipsec

import (
	"context"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fakeCharonBinary(t *testing.T, script string) (Charon, string) {
	t.Helper()

	dir := t.TempDir()
	path := filepath.Join(dir, "charon")
	starts := filepath.Join(dir, "starts")

	body := "#!/bin/sh\necho start >> " + starts + "\n" + script + "\n"
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil { //nolint:gosec
		t.Fatal(err)
	}

	return Charon{
		Path:   path,
		Socket: filepath.Join(dir, "run", "charon.vici"),
		Logger: slog.New(slog.DiscardHandler),
	}, starts
}

func countStarts(path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}

	return strings.Count(string(data), "start")
}

func runCharon(t *testing.T, c Charon) (context.CancelFunc, <-chan struct{}) {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)

		c.Run(ctx)
	}()

	return cancel, done
}

func TestCharonMissing(t *testing.T) {
	t.Parallel()

	c := Charon{Path: filepath.Join(t.TempDir(), "none"), Socket: "x", Logger: slog.New(slog.DiscardHandler)}

	done := make(chan struct{})

	go func() {
		defer close(done)

		c.Run(t.Context())
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return without charon")
	}
}

func TestCharonRestartsAfterExit(t *testing.T) {
	t.Parallel()

	c, starts := fakeCharonBinary(t, "exit 1")
	cancel, done := runCharon(t, c)

	waitFor(t, func() bool { return countStarts(starts) >= 2 })

	if _, err := os.Stat(filepath.Dir(c.Socket)); err != nil {
		t.Fatalf("socket directory = %v", err)
	}

	cancel()
	<-done
}

func TestCharonStopsWithContext(t *testing.T) {
	t.Parallel()

	c, starts := fakeCharonBinary(t, "exec sleep 60")
	cancel, done := runCharon(t, c)

	waitFor(t, func() bool { return countStarts(starts) == 1 })
	cancel()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop charon")
	}
}

func TestCharonUsesARunningCharon(t *testing.T) {
	t.Parallel()

	c, starts := fakeCharonBinary(t, "exit 0")
	if err := os.MkdirAll(filepath.Dir(c.Socket), 0o750); err != nil {
		t.Fatal(err)
	}

	var lc net.ListenConfig

	l, err := lc.Listen(t.Context(), "unix", c.Socket)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = l.Close() })

	cancel, done := runCharon(t, c)

	time.Sleep(300 * time.Millisecond)
	cancel()
	<-done

	if n := countStarts(starts); n != 0 {
		t.Fatalf("started charon %d times while one was running", n)
	}
}
