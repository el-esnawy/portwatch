//go:build darwin

package ports

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"
)

// CloseOutcome describes how a process ultimately went away.
type CloseOutcome int

const (
	// ClosedGracefully means the process exited after SIGTERM.
	ClosedGracefully CloseOutcome = iota
	// ClosedForcefully means SIGTERM was ignored and SIGKILL was required.
	ClosedForcefully
	// StillRunning means the process survived both signals.
	StillRunning
)

// DefaultGrace is how long a process gets to shut down cleanly after SIGTERM
// before portwatch escalates to SIGKILL.
const DefaultGrace = 3 * time.Second

// ErrProtected guards the handful of pids that must never be signalled.
var ErrProtected = errors.New("refusing to signal this process")

// Close asks the process to exit: SIGTERM first, then SIGKILL if it is still
// alive after grace. Escalating rather than going straight to SIGKILL gives
// servers a chance to release their port and flush state.
func Close(pid int, grace time.Duration) (CloseOutcome, error) {
	if pid <= 1 {
		return StillRunning, fmt.Errorf("%w: pid %d is the system init process", ErrProtected, pid)
	}
	if pid == os.Getpid() {
		return StillRunning, fmt.Errorf("%w: that is portwatch itself", ErrProtected)
	}

	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return ClosedGracefully, nil // already gone
		}
		return StillRunning, signalError(err, pid)
	}

	if waitForExit(pid, grace) {
		return ClosedGracefully, nil
	}

	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return ClosedGracefully, nil
		}
		return StillRunning, signalError(err, pid)
	}

	if waitForExit(pid, 2*time.Second) {
		return ClosedForcefully, nil
	}
	return StillRunning, fmt.Errorf("pid %d survived SIGKILL", pid)
}

// IsRunning reports whether a pid is still alive, using the standard signal-0
// existence probe.
func IsRunning(pid int) bool {
	err := syscall.Kill(pid, 0)
	if err == nil {
		return true
	}
	// EPERM means it exists but belongs to someone else.
	return errors.Is(err, syscall.EPERM)
}

// IsAncestor reports whether pid is portwatch's own process or one of its
// ancestors, i.e. closing it would take down the terminal running portwatch.
func IsAncestor(pid int) bool {
	cur := os.Getpid()
	for i := 0; i < 32 && cur > 1; i++ {
		if cur == pid {
			return true
		}
		ppid, ok := parentOf(cur)
		if !ok {
			return false
		}
		cur = ppid
	}
	return false
}

func waitForExit(pid int, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if !IsRunning(pid) {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return !IsRunning(pid)
}

func signalError(err error, pid int) error {
	if errors.Is(err, syscall.EPERM) {
		return fmt.Errorf("permission denied for pid %d — rerun portwatch with sudo", pid)
	}
	return fmt.Errorf("signalling pid %d: %w", pid, err)
}
