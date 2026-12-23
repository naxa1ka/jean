package projects

// Per-project pool of ready worktrees. When a project turns the pool on, a
// background maintainer (package chatops) keeps idle worktrees (checkout and
// the jean.json setup script done) in <data dir>/worktree_pool.json. Pool
// worktrees are not in projects.json, so lists, MCP and auto-fix do not see
// them. The file format is the one the Rust fork wrote.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/platform"
)

// PoolMaxIdleLimit is the largest max_idle a project can set.
const PoolMaxIdleLimit = 10

// PoolEntry is one worktree of the pool. It is idle (ready to take) unless
// Busy is set: being set up, claimed by a new worktree, or being removed.
type PoolEntry struct {
	ID           string  `json:"id"`
	ProjectID    string  `json:"project_id"`
	ProjectPath  string  `json:"project_path"`
	Name         string  `json:"name"`
	Path         string  `json:"path"`
	Branch       string  `json:"branch"`
	BaseBranch   string  `json:"base_branch"`
	CreatedAt    uint64  `json:"created_at"`
	SetupScript  *string `json:"setup_script"`
	SetupOutput  *string `json:"setup_output"`
	SetupSuccess *bool   `json:"setup_success"`
	Busy         bool    `json:"busy"`
}

// WorktreePoolData is the contents of worktree_pool.json.
type WorktreePoolData struct {
	Entries []PoolEntry `json:"entries"`
}

// WorktreePoolStatus is the result of get_worktree_pool_status.
type WorktreePoolStatus struct {
	Idle    uint32 `json:"idle"`
	Filling uint32 `json:"filling"`
}

// poolMu serializes every read and read-modify-write of worktree_pool.json.
var poolMu sync.Mutex

// Normalize clamps the settings to 1 <= min_idle <= max_idle <= 10.
func (s ProjectWorktreePoolSettings) Normalize() ProjectWorktreePoolSettings {
	s.MinIdle = min(max(s.MinIdle, 1), PoolMaxIdleLimit)
	s.MaxIdle = min(max(s.MaxIdle, s.MinIdle), PoolMaxIdleLimit)
	return s
}

// PoolRefillNeeded is the number of worktrees to create now. Refill starts
// when idle worktrees drop below min_idle and fills up to max_idle, counting
// worktrees already in creation.
func PoolRefillNeeded(idle, filling uint32, s ProjectWorktreePoolSettings) uint32 {
	if !s.Enabled || idle >= s.MinIdle {
		return 0
	}
	return s.MaxIdle - min(s.MaxIdle, idle+filling)
}

// PoolTrimNeeded is the number of idle worktrees to remove now. A disabled
// pool removes all of them.
func PoolTrimNeeded(idle uint32, s ProjectWorktreePoolSettings) uint32 {
	if !s.Enabled {
		return idle
	}
	return idle - min(idle, s.MaxIdle)
}

// WorktreePoolPath is <data dir>/worktree_pool.json. It creates the data dir.
func WorktreePoolPath(rt *core.Runtime) (string, error) {
	if err := os.MkdirAll(rt.DataDir, 0o755); err != nil {
		return "", fmt.Errorf("Failed to create app data directory: %v", err)
	}
	return filepath.Join(rt.DataDir, "worktree_pool.json"), nil
}

func loadWorktreePoolLocked(rt *core.Runtime) (*WorktreePoolData, string, error) {
	path, err := WorktreePoolPath(rt)
	if err != nil {
		return nil, "", err
	}
	data := &WorktreePoolData{}
	contents, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return data, path, nil
	}
	if err != nil {
		return nil, "", fmt.Errorf("Failed to read %s: %v", path, err)
	}
	if strings.TrimSpace(string(contents)) == "" {
		return data, path, nil
	}
	if err := json.Unmarshal(contents, data); err != nil {
		return nil, "", fmt.Errorf("Failed to parse %s: %v", path, err)
	}
	return data, path, nil
}

// LoadWorktreePool reads worktree_pool.json. A missing or blank file is an
// empty pool.
func LoadWorktreePool(rt *core.Runtime) (*WorktreePoolData, error) {
	poolMu.Lock()
	defer poolMu.Unlock()
	data, _, err := loadWorktreePoolLocked(rt)
	return data, err
}

// UpdateWorktreePool is an atomic read-modify-write of worktree_pool.json.
// When fn returns an error nothing is written.
func UpdateWorktreePool(rt *core.Runtime, fn func(*WorktreePoolData) error) error {
	poolMu.Lock()
	defer poolMu.Unlock()
	data, path, err := loadWorktreePoolLocked(rt)
	if err != nil {
		return err
	}
	if err := fn(data); err != nil {
		return err
	}
	if data.Entries == nil {
		data.Entries = []PoolEntry{}
	}
	// Same bytes as the fork (serde_json pretty): no HTML escaping, no
	// trailing newline.
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(data); err != nil {
		return fmt.Errorf("Failed to serialize worktree pool: %v", err)
	}
	return platform.WriteFileAtomically(path, bytes.TrimSuffix(buf.Bytes(), []byte("\n")))
}

// PoolEntryPaths is the path of every pool entry, of every project.
func PoolEntryPaths(rt *core.Runtime) []string {
	data, err := LoadWorktreePool(rt)
	if err != nil {
		log.Printf("Worktree pool: %v", err)
		return nil
	}
	paths := make([]string, 0, len(data.Entries))
	for _, e := range data.Entries {
		paths = append(paths, e.Path)
	}
	return paths
}

// poolReconcileRequester is installed by the chatops pool maintainer.
var poolReconcileRequester func(rt *core.Runtime, projectID string)

// SetPoolReconcileRequester installs the hook that asks the pool maintainer
// to reconcile one project. Call it from init().
func SetPoolReconcileRequester(fn func(rt *core.Runtime, projectID string)) {
	poolReconcileRequester = fn
}

func requestPoolReconcile(rt *core.Runtime, projectID string) {
	if poolReconcileRequester != nil {
		poolReconcileRequester(rt, projectID)
	}
}
