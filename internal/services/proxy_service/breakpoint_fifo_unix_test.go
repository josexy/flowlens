//go:build unix

package proxyservice

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"

	breakpointservice "github.com/josexy/flowlens/internal/services/breakpoint_service"
)

// A FIFO without a writer would block open; validation must refuse it first.
func TestBreakpointFileBodyRejectsFIFO(t *testing.T) {
	fifo := filepath.Join(t.TempDir(), "body.fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skip("mkfifo unavailable:", err)
	}
	m := breakpointBodyMessage(t, "POST", 0, nil, []byte("original"))
	done := make(chan error, 1)
	go func() {
		_, err := m.validate(t.Context(), breakpointservice.Decision{Action: breakpointservice.Execute, Body: &breakpointservice.BodyReplacement{Kind: breakpointservice.BodyFile, FilePath: fifo}})
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("FIFO accepted as a body file")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("validation blocked on a FIFO")
	}
}
