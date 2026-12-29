package selfupdate

import (
	"context"
	"errors"
	"sync"
	"time"
)

// Stage 升级过程中的阶段，用于前端展示进度条文案
type Stage string

const (
	StageIdle        Stage = "idle"
	StageDownloading Stage = "downloading"
	StageVerifying   Stage = "verifying"
	StageExtracting  Stage = "extracting"
	StageSwapping    Stage = "swapping"
	StageDone        Stage = "done"
)

// Status 升级任务的整体状态
type Status string

const (
	StatusIdle      Status = "idle"
	StatusRunning   Status = "running"
	StatusSucceeded Status = "succeeded"
	StatusFailed    Status = "failed"
)

// ErrUpdateInProgress 已有升级任务在执行
var ErrUpdateInProgress = errors.New("update already in progress")

// State 升级任务状态快照，直接序列化给前端轮询
type State struct {
	Status  Status `json:"status"`
	Stage   Stage  `json:"stage"`
	Percent int    `json:"percent"`
	// TargetVersion 本次升级的目标版本号
	TargetVersion string `json:"target_version,omitempty"`
	// Error 失败原因（英文技术细节），前端按 status 决定是否展示
	Error string `json:"error,omitempty"`
	// RestartRequired 二进制已替换但进程仍是旧版本，需要重启才生效
	RestartRequired bool       `json:"restart_required"`
	StartedAt       *time.Time `json:"started_at,omitempty"`
	FinishedAt      *time.Time `json:"finished_at,omitempty"`
}

// Manager preserves the local rollback lock and the status API for older clients.
type Manager struct {
	mu      sync.Mutex
	state   State
	running bool
	updater *Updater
}

// NewManager initializes the local recovery state.
func NewManager() *Manager {
	return &Manager{state: State{Status: StatusIdle, Stage: StageIdle}, updater: NewUpdater()}
}

// Snapshot 返回当前状态副本
func (m *Manager) Snapshot() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state
}

// Start rejects remote upgrades without opening a connection or touching a backup.
func (*Manager) Start(context.Context) error { return ErrNotSupported }

// acquire 取得「正在改动二进制」的独占权。升级与回滚共用同一把锁 ——
// 它们操作的是同一组文件（exec、.backup、.rollback-tmp），任何交错都可能
// 把最后一份可恢复的备份弄丢。
func (m *Manager) acquire() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.running {
		return ErrUpdateInProgress
	}
	m.running = true
	return nil
}

// releaseBusy 释放独占权
func (m *Manager) releaseBusy() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.running = false
}

// Rollback 还原上一版本二进制。升级任务执行期间拒绝回滚，避免与替换过程交错。
//
// force 为 false 时，若数据库迁移已经开始、或升级元数据不可信，会返回
// ErrRollbackUnsafe，由前端弹出风险确认后再带 force 重试。
func (m *Manager) Rollback(force bool) error {
	// 整个回滚期间都持有独占权，而不是「检查一下就放开」——
	// 后者挡不住两个并发回滚，也挡不住一个刚起步的升级。
	if err := m.acquire(); err != nil {
		return err
	}
	defer m.releaseBusy()

	if err := m.updater.Rollback(force); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.state.RestartRequired = true
	return nil
}

// Running 是否有升级任务在执行
func (m *Manager) Running() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.running
}
