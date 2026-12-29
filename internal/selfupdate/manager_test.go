package selfupdate

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/dujiao-next/internal/version"
)

// TestManagerStartRejectsUnsupportedEnv 环境不支持时必须在发起任何网络请求前拒绝。
func TestManagerStartRejectsUnsupportedEnv(t *testing.T) {
	restore := version.BuildType
	version.BuildType = version.BuildTypeSource
	t.Cleanup(func() { version.BuildType = restore })

	m := NewManager()
	err := m.Start(context.Background())
	if !errors.Is(err, ErrNotSupported) {
		t.Fatalf("Start error = %v, want ErrNotSupported", err)
	}
	if m.Running() {
		t.Error("no task should be running after a rejected start")
	}
	if got := m.Snapshot().Status; got != StatusIdle {
		t.Errorf("status = %q, want idle", got)
	}
}

func TestManagerInitialSnapshot(t *testing.T) {
	m := NewManager()
	s := m.Snapshot()
	if s.Status != StatusIdle || s.Stage != StageIdle {
		t.Errorf("initial snapshot = %+v, want idle/idle", s)
	}
	if s.RestartRequired {
		t.Error("fresh manager should not require restart")
	}
}

// TestManagerRollbackWithoutBackup 没有备份时回滚要给出明确错误，而不是静默成功。
func TestManagerRollbackWithoutBackup(t *testing.T) {
	execPath, err := ExecutablePath()
	if err != nil {
		t.Skipf("cannot resolve executable path: %v", err)
	}
	if _, err := os.Stat(backupPath(execPath)); err == nil {
		t.Skip("a real backup exists next to the test binary")
	}

	m := NewManager()
	if err := m.Rollback(false); !errors.Is(err, ErrNoBackup) {
		t.Fatalf("Rollback error = %v, want ErrNoBackup", err)
	}
}

func TestManagedReleaseKeepsRollbackState(t *testing.T) {
	previousType := version.BuildType
	version.BuildType = version.BuildTypeRelease
	t.Cleanup(func() { version.BuildType = previousType })
	m := NewManager()
	before := m.Snapshot()
	if err := m.Start(t.Context()); !errors.Is(err, ErrNotSupported) {
		t.Fatalf("release update: %v", err)
	}
	if m.Running() || m.Snapshot() != before {
		t.Fatal("rejected update changed local recovery state")
	}
	if err := m.acquire(); err != nil {
		t.Fatal(err)
	}
	defer m.releaseBusy()
	if err := m.Rollback(false); !errors.Is(err, ErrUpdateInProgress) {
		t.Fatalf("overlapping rollback: %v", err)
	}
}

// A denied update must neither take nor release the existing cross-process lock.
func TestRejectedUpdateDoesNotInterfereWithLocalRollback(t *testing.T) {
	exec := seedUpgraded(t, BackupInfo{PreviousVersion: "v0.9.0", TargetVersion: version.Version})
	unlock, err := acquireBinaryLock(exec)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if unlock != nil {
			unlock()
		}
	}()
	if err := NewManager().Start(t.Context()); !errors.Is(err, ErrNotSupported) {
		t.Fatal(err)
	}
	if err := rollbackAt(exec, false); !errors.Is(err, ErrUpdateInProgress) {
		t.Fatalf("lock lost: %v", err)
	}
	unlock()
	unlock = nil
	if err := rollbackAt(exec, false); err != nil {
		t.Fatalf("local rollback failed: %v", err)
	}
}
