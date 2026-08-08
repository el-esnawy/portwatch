//go:build darwin

package ports

import (
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"
)

// spawn starts a child process owned by this test and reaps it in the
// background. Every close test targets a process the test itself created —
// never something already running on the machine.
func spawn(t *testing.T, name string, args ...string) int {
	t.Helper()
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		t.Fatalf("starting %s: %v", name, err)
	}
	pid := cmd.Process.Pid

	// Reap on exit, otherwise the child lingers as a zombie and still answers
	// the signal-0 liveness probe.
	go func() { _ = cmd.Wait() }()

	t.Cleanup(func() {
		_ = cmd.Process.Kill()
	})
	return pid
}

func TestCloseTerminatesCooperativeProcess(t *testing.T) {
	pid := spawn(t, "sleep", "300")

	if !IsRunning(pid) {
		t.Fatalf("child %d did not start", pid)
	}

	outcome, err := Close(pid, DefaultGrace)
	if err != nil {
		t.Fatalf("Close returned %v", err)
	}
	if outcome != ClosedGracefully {
		t.Errorf("outcome = %v, want ClosedGracefully — sleep should honour SIGTERM", outcome)
	}
	if IsRunning(pid) {
		t.Errorf("pid %d is still running after Close", pid)
	}
}

// A process that traps SIGTERM must still be closed, via SIGKILL, once the
// grace period lapses. This is the escalation the UI promises.
func TestCloseEscalatesToSigkill(t *testing.T) {
	pid := spawn(t, "sh", "-c", `trap "" TERM; sleep 300`)
	time.Sleep(200 * time.Millisecond) // let the trap install

	start := time.Now()
	outcome, err := Close(pid, 500*time.Millisecond)
	elapsed := time.Since(start)

	if err != nil {
		t.Fatalf("Close returned %v", err)
	}
	if outcome != ClosedForcefully {
		t.Errorf("outcome = %v, want ClosedForcefully", outcome)
	}
	if elapsed < 500*time.Millisecond {
		t.Errorf("escalated after %v — the grace period was not honoured", elapsed)
	}
	if IsRunning(pid) {
		t.Errorf("pid %d survived SIGKILL", pid)
	}
}

func TestCloseIsIdempotentOnDeadProcess(t *testing.T) {
	pid := spawn(t, "sleep", "300")
	if _, err := Close(pid, DefaultGrace); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	if _, err := Close(pid, DefaultGrace); err != nil {
		t.Errorf("closing an already-dead pid should be a no-op, got %v", err)
	}
}

func TestCloseRefusesProtectedProcesses(t *testing.T) {
	for _, pid := range []int{0, 1, -5} {
		if _, err := Close(pid, DefaultGrace); !errors.Is(err, ErrProtected) {
			t.Errorf("Close(%d) error = %v, want ErrProtected", pid, err)
		}
	}
	if _, err := Close(os.Getpid(), DefaultGrace); !errors.Is(err, ErrProtected) {
		t.Error("Close must refuse to signal portwatch itself")
	}
}

func TestIsRunningDetectsExit(t *testing.T) {
	pid := spawn(t, "sleep", "300")
	if !IsRunning(pid) {
		t.Fatal("freshly spawned child reported as not running")
	}
	if _, err := Close(pid, DefaultGrace); err != nil {
		t.Fatal(err)
	}
	if IsRunning(pid) {
		t.Error("IsRunning still true after the process exited")
	}
}

func TestIsAncestorRecognisesSelfAndRejectsChild(t *testing.T) {
	if !IsAncestor(os.Getpid()) {
		t.Error("the current process must count as an ancestor of itself")
	}
	child := spawn(t, "sleep", "300")
	if IsAncestor(child) {
		t.Error("a child process must not be reported as an ancestor")
	}
}
