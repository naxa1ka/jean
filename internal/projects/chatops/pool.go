package chatops

// Worktree pool maintainer. It keeps the idle worktrees of every project with
// worktree_pool_settings.enabled between min_idle and max_idle. Storage and
// the pure refill/trim rules are in projects/pool.go.

import (
	"cmp"
	"context"
	"log"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/platform"
	"github.com/coollabsio/jean/internal/preferences"
	"github.com/coollabsio/jean/internal/projects"
)

const poolMaintainerInterval = 10 * time.Minute

func init() {
	core.CommandRequired("get_worktree_pool_status", []string{"project_id"}, poolStatusCmd)
	core.OnStart(poolStartMaintainer)
	core.OnStop(poolStopMaintainer)
	projects.SetPoolReconcileRequester(poolRequestReconcile)
}

// =============================================================================
// Fill state: one running reconcile per project
// =============================================================================

type poolKey struct {
	rt        *core.Runtime
	projectID string
}

type poolFillState struct {
	count uint32 // worktrees still to create
	dirty bool   // a reconcile was asked for while this one runs
}

var (
	poolFillMu sync.Mutex
	poolFill   = map[poolKey]*poolFillState{} // present while a reconcile runs
)

// poolAcquire marks a reconcile as running. It returns false when one already
// runs; that one is told to run again.
func poolAcquire(k poolKey) bool {
	poolFillMu.Lock()
	defer poolFillMu.Unlock()
	if s, ok := poolFill[k]; ok {
		s.dirty = true
		return false
	}
	poolFill[k] = &poolFillState{}
	return true
}

func poolSetFilling(k poolKey, count uint32) {
	poolFillMu.Lock()
	defer poolFillMu.Unlock()
	if s, ok := poolFill[k]; ok {
		s.count = count
	}
}

// poolIsDirty: a reconcile was asked for while this one ran, so its settings
// may be out of date.
func poolIsDirty(k poolKey) bool {
	poolFillMu.Lock()
	defer poolFillMu.Unlock()
	s, ok := poolFill[k]
	return ok && s.dirty
}

// poolFinishOrRerun returns true when a request came in during the run (run
// again), else clears the mark. One lock covers both, so no request slips in
// between.
func poolFinishOrRerun(k poolKey) bool {
	poolFillMu.Lock()
	defer poolFillMu.Unlock()
	if s, ok := poolFill[k]; ok && s.dirty {
		*s = poolFillState{}
		return true
	}
	delete(poolFill, k)
	return false
}

func poolClearFill(k poolKey) {
	poolFillMu.Lock()
	defer poolFillMu.Unlock()
	delete(poolFill, k)
}

func poolFillingCount(k poolKey) uint32 {
	poolFillMu.Lock()
	defer poolFillMu.Unlock()
	if s, ok := poolFill[k]; ok {
		return s.count
	}
	return 0
}

// =============================================================================
// Scheduling
// =============================================================================

// poolScheduleReconcile reconciles one project in the background. Tests
// replace it.
var poolScheduleReconcile = func(rt *core.Runtime, projectID string) {
	go poolReconcileProject(rt, projectID)
}

func poolRequestReconcile(rt *core.Runtime, projectID string) {
	poolScheduleReconcile(rt, projectID)
}

var poolMaintainers sync.Map // *core.Runtime -> chan struct{}

// poolStartMaintainer cleans up what a crash left, then reconciles every
// project now and every 10 minutes.
func poolStartMaintainer(rt *core.Runtime) {
	stop := make(chan struct{})
	if _, loaded := poolMaintainers.LoadOrStore(rt, stop); loaded {
		return
	}
	go func() {
		poolCleanupOnce(rt)
		for {
			poolReconcileAll(rt)
			select {
			case <-stop:
				return
			case <-time.After(poolMaintainerInterval):
			}
		}
	}()
}

func poolStopMaintainer(rt *core.Runtime) {
	if stop, ok := poolMaintainers.LoadAndDelete(rt); ok {
		close(stop.(chan struct{}))
	}
}

// poolReconcileAll reconciles every project, and the projects that only the
// pool file still has (removed projects: their reconcile retires the entries).
func poolReconcileAll(rt *core.Runtime) {
	data, err := projects.LoadProjectsData(rt)
	if err != nil {
		log.Printf("Worktree pool: failed to load projects: %v", err)
		return
	}
	var ids []string
	for _, p := range data.Projects {
		if !p.IsFolder {
			ids = append(ids, p.ID)
		}
	}
	if pool, err := projects.LoadWorktreePool(rt); err == nil {
		for _, e := range pool.Entries {
			if !slices.Contains(ids, e.ProjectID) {
				ids = append(ids, e.ProjectID)
			}
		}
	}
	for _, id := range ids {
		poolReconcileProject(rt, id)
	}
}

func poolReconcileProject(rt *core.Runtime, projectID string) {
	poolCleanupOnce(rt)
	k := poolKey{rt, projectID}
	if !poolAcquire(k) {
		return
	}
	finished := false
	defer func() {
		if !finished {
			poolClearFill(k)
		}
	}()
	for {
		if err := poolReconcileInner(rt, k); err != nil {
			log.Printf("Worktree pool: reconcile of project %s failed: %v", projectID, err)
		}
		if !poolFinishOrRerun(k) {
			finished = true
			return
		}
	}
}

func poolWorktreesDir(p *projects.Project) (string, error) {
	return projects.ProjectWorktreesDir(p.Name, deref(p.WorktreesDir))
}

func poolIdleCount(rt *core.Runtime, projectID string) (uint32, error) {
	pool, err := projects.LoadWorktreePool(rt)
	if err != nil {
		return 0, err
	}
	var n uint32
	for _, e := range pool.Entries {
		if e.ProjectID == projectID && !e.Busy {
			n++
		}
	}
	return n, nil
}

func poolReconcileInner(rt *core.Runtime, k poolKey) error {
	if err := poolDropMissingEntries(rt); err != nil {
		return err
	}
	data, err := projects.LoadProjectsData(rt)
	if err != nil {
		return err
	}
	project := data.FindProject(k.projectID)
	if project == nil || project.IsFolder {
		// Project was removed: its checkouts go too, without teardown.
		pool, err := projects.LoadWorktreePool(rt)
		if err != nil {
			return err
		}
		for _, e := range pool.Entries {
			if e.ProjectID == k.projectID {
				poolRetire(rt, e, false)
			}
		}
		return nil
	}
	p := *project
	settings := projects.ProjectWorktreePoolSettings{MinIdle: 1, MaxIdle: 2}
	if p.WorktreePoolSettings != nil {
		settings = *p.WorktreePoolSettings
	}
	settings = settings.Normalize()

	idle, err := poolIdleCount(rt, k.projectID)
	if err != nil {
		return err
	}
	// Entries made for an earlier worktrees dir are replaced. The dir is only
	// looked up when there is something to check: the lookup creates it.
	if idle > 0 {
		dir, err := poolWorktreesDir(&p)
		if err != nil {
			return err
		}
		stale, err := poolTakeEntries(rt, k.projectID, -1, func(e projects.PoolEntry) bool { return !poolInWorktreesDir(e, dir) })
		if err != nil {
			return err
		}
		for _, e := range stale {
			poolRetire(rt, e, true)
		}
		if idle, err = poolIdleCount(rt, k.projectID); err != nil {
			return err
		}
	}

	if trim := projects.PoolTrimNeeded(idle, settings); trim > 0 {
		// Marked busy first, so nobody takes an entry that is being deleted.
		taken, err := poolTakeEntries(rt, k.projectID, int(trim), nil)
		if err != nil {
			return err
		}
		for _, e := range taken {
			poolRetire(rt, e, true)
		}
		return nil
	}

	refill := projects.PoolRefillNeeded(idle, 0, settings)
	if refill == 0 {
		return nil
	}
	autoPull := false
	if prefs, err := preferences.Load(rt); err == nil {
		autoPull = prefs.AutoPullBaseBranch
	}
	for done := uint32(0); done < refill; done++ {
		// A new request came in: the settings may have changed. The caller
		// runs again with fresh settings.
		if poolIsDirty(k) {
			break
		}
		poolSetFilling(k, refill-done)
		if err := poolCreateEntry(rt, &p, autoPull); err != nil {
			log.Printf("Worktree pool: failed to create worktree for %s: %v", k.projectID, err)
			break
		}
	}
	return nil
}

// poolCreateEntry creates one checkout from the project's default branch,
// runs its setup script, and adds it to the pool as idle.
func poolCreateEntry(rt *core.Runtime, p *projects.Project, autoPull bool) error {
	base, err := getValidBaseBranch(p.Path, p.DefaultBranch)
	if err != nil {
		return err
	}
	dir, err := poolWorktreesDir(p)
	if err != nil {
		return err
	}
	data, err := projects.LoadProjectsData(rt)
	if err != nil {
		return err
	}
	pool, err := projects.LoadWorktreePool(rt)
	if err != nil {
		return err
	}
	poolNames := map[string]bool{}
	for _, e := range pool.Entries {
		if e.ProjectID == p.ID {
			poolNames[e.Name] = true
		}
	}
	name := projects.GenerateUniqueWorkspaceName(func(n string) bool {
		return data.WorktreeNameExists(p.ID, n) || poolNames[n] || branchExists(p.Path, n) ||
			platform.Exists(filepath.Join(dir, projects.SanitizeFolderName(n)))
	})
	path := filepath.Join(dir, projects.SanitizeFolderName(name))
	if err := createWorktree(p.Path, path, name, cwStartPoint(p.Path, base, nil, false, autoPull)); err != nil {
		return err
	}

	// Busy from now on, so a crash during setup leaves a trace that
	// poolCleanupStaleEntries removes at the next start.
	entry := projects.PoolEntry{
		ID:          core.NewUUID(),
		ProjectID:   p.ID,
		ProjectPath: p.Path,
		Name:        name,
		Path:        path,
		Branch:      name,
		BaseBranch:  base,
		CreatedAt:   core.NowSecs(),
		Busy:        true,
	}
	if err := projects.UpdateWorktreePool(rt, func(d *projects.WorktreePoolData) error {
		d.Entries = append(d.Entries, entry)
		return nil
	}); err != nil {
		poolRemoveCheckout(entry, false)
		return err
	}

	if cfg := projects.ResolveJeanConfig(entry.Path, p.Path); cfg != nil && cfg.Scripts.Setup != nil {
		entry.SetupScript = cfg.Scripts.Setup
		output, err := runSetupScript(entry.Path, p.Path, entry.Name, *cfg.Scripts.Setup)
		success := err == nil
		if err != nil {
			log.Printf("Worktree pool: setup script failed for %s: %v", entry.Path, err)
			output = err.Error()
		}
		entry.SetupOutput = &output
		entry.SetupSuccess = &success
	}

	entry.Busy = false
	return projects.UpdateWorktreePool(rt, func(d *projects.WorktreePoolData) error {
		for i := range d.Entries {
			if d.Entries[i].ID == entry.ID {
				d.Entries[i] = entry
			}
		}
		return nil
	})
}

// poolTakeEntries marks the oldest count idle entries of a project that match
// busy (all when count < 0, every entry when match is nil) and returns them.
// The caller ends each one with poolForget or poolRetire.
func poolTakeEntries(rt *core.Runtime, projectID string, count int, match func(projects.PoolEntry) bool) ([]projects.PoolEntry, error) {
	poolCleanupOnce(rt)
	var taken []projects.PoolEntry
	err := projects.UpdateWorktreePool(rt, func(d *projects.WorktreePoolData) error {
		var idx []int
		for i, e := range d.Entries {
			if e.ProjectID == projectID && !e.Busy && (match == nil || match(e)) {
				idx = append(idx, i)
			}
		}
		slices.SortStableFunc(idx, func(a, b int) int {
			return cmp.Compare(d.Entries[a].CreatedAt, d.Entries[b].CreatedAt)
		})
		if count >= 0 && len(idx) > count {
			idx = idx[:count]
		}
		for _, i := range idx {
			d.Entries[i].Busy = true
			taken = append(taken, d.Entries[i])
		}
		return nil
	})
	return taken, err
}

// poolTake marks the oldest idle entry of a project busy and returns it, or
// nil when the pool is empty. Entries made for an earlier worktrees dir are
// discarded on the way.
func poolTake(rt *core.Runtime, projectID, worktreesDir string) *projects.PoolEntry {
	for {
		taken, err := poolTakeEntries(rt, projectID, 1, nil)
		if err != nil {
			log.Printf("Worktree pool: take failed for %s: %v", projectID, err)
			return nil
		}
		if len(taken) == 0 {
			return nil
		}
		if poolInWorktreesDir(taken[0], worktreesDir) {
			return &taken[0]
		}
		poolDiscard(rt, taken[0])
	}
}

// poolRelease puts a taken, unchanged entry back into the pool as idle.
func poolRelease(rt *core.Runtime, entry projects.PoolEntry) {
	err := projects.UpdateWorktreePool(rt, func(d *projects.WorktreePoolData) error {
		for i := range d.Entries {
			if d.Entries[i].ID == entry.ID {
				d.Entries[i].Busy = false
				return nil
			}
		}
		entry.Busy = false
		d.Entries = append(d.Entries, entry)
		return nil
	})
	if err != nil {
		log.Printf("Worktree pool: release failed for %s: %v", entry.ProjectID, err)
	}
	poolRequestReconcile(rt, entry.ProjectID)
}

// poolDiscardNow removes a taken entry that cannot be used, then refills.
func poolDiscardNow(rt *core.Runtime, entry projects.PoolEntry) {
	poolRetire(rt, entry, true)
	poolRequestReconcile(rt, entry.ProjectID)
}

// poolDiscard is poolDiscardNow in the background.
func poolDiscard(rt *core.Runtime, entry projects.PoolEntry) {
	go poolDiscardNow(rt, entry)
}

// poolPrepareTaken resets a taken worktree to startPoint and renames its
// branch to name. It returns the final branch name (a taken name gets a
// suffix).
func poolPrepareTaken(entry projects.PoolEntry, name, startPoint string) (string, error) {
	if err := resetHard(entry.Path, startPoint); err != nil {
		return "", err
	}
	if name == entry.Branch {
		return entry.Branch, nil
	}
	return renameCurrentBranch(entry.Path, name)
}

// poolSetBranch records a taken entry's renamed branch in the pool file, so a
// discard or the restart cleanup deletes (and tears down) the right branch.
func poolSetBranch(rt *core.Runtime, entry projects.PoolEntry) {
	err := projects.UpdateWorktreePool(rt, func(d *projects.WorktreePoolData) error {
		for i := range d.Entries {
			if d.Entries[i].ID == entry.ID {
				d.Entries[i].Branch = entry.Branch
			}
		}
		return nil
	})
	if err != nil {
		log.Printf("Worktree pool: failed to record branch %s for %s: %v", entry.Branch, entry.Path, err)
	}
}

func sameStringPtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// poolForget drops an entry from the pool file (its worktree was registered or
// removed).
func poolForget(rt *core.Runtime, entry projects.PoolEntry) {
	err := projects.UpdateWorktreePool(rt, func(d *projects.WorktreePoolData) error {
		d.Entries = slices.DeleteFunc(d.Entries, func(e projects.PoolEntry) bool { return e.ID == entry.ID })
		return nil
	})
	if err != nil {
		log.Printf("Worktree pool: failed to forget %s: %v", entry.Path, err)
	}
}

// poolRetire removes the checkout and branch of an entry, then forgets it.
func poolRetire(rt *core.Runtime, entry projects.PoolEntry, runTeardown bool) {
	poolRemoveCheckout(entry, runTeardown)
	poolForget(rt, entry)
}

func poolRemoveCheckout(entry projects.PoolEntry, runTeardown bool) {
	if runTeardown && platform.Exists(filepath.Join(entry.Path, ".git")) {
		if cfg := projects.ResolveJeanConfig(entry.Path, entry.ProjectPath); cfg != nil && cfg.Scripts.Teardown != nil {
			if _, err := runTeardownScript(entry.Path, entry.ProjectPath, entry.Branch, *cfg.Scripts.Teardown); err != nil {
				log.Printf("Worktree pool: teardown failed for %s: %v", entry.Path, err)
			}
		}
	}
	if err := removeWorktree(entry.ProjectPath, entry.Path); err != nil {
		log.Printf("Worktree pool: failed to remove %s: %v", entry.Path, err)
	}
	if err := deleteBranch(entry.ProjectPath, entry.Branch); err != nil {
		log.Printf("Worktree pool: failed to delete branch %s: %v", entry.Branch, err)
	}
}

// poolDropMissingEntries drops entries whose folder no longer exists (deleted
// outside Jean), with their branch.
func poolDropMissingEntries(rt *core.Runtime) error {
	pool, err := projects.LoadWorktreePool(rt)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(pool.Entries, func(e projects.PoolEntry) bool { return !platform.Exists(e.Path) }) {
		return nil // nothing to drop: do not rewrite the file
	}
	var dropped []projects.PoolEntry
	err = projects.UpdateWorktreePool(rt, func(d *projects.WorktreePoolData) error {
		kept := d.Entries[:0]
		for _, e := range d.Entries {
			if platform.Exists(e.Path) {
				kept = append(kept, e)
			} else {
				dropped = append(dropped, e)
			}
		}
		d.Entries = kept
		return nil
	})
	if err != nil {
		return err
	}
	for _, e := range dropped {
		// Git refuses to delete the branch of a registered worktree: prune first.
		_, _ = runGit(e.ProjectPath, "worktree", "prune")
		if err := deleteBranch(e.ProjectPath, e.Branch); err != nil {
			log.Printf("Worktree pool: failed to delete branch %s: %v", e.Branch, err)
		}
	}
	return nil
}

var poolCleanups sync.Map // *core.Runtime -> *sync.Once

// poolCleanupOnce runs poolCleanupStaleEntries once per runtime, before the
// first take or reconcile; callers that come in meanwhile wait for it. A busy
// entry is stale only before any claim or fill starts. The maintainer's start
// hook cannot guarantee that alone: other start hooks (autofix scheduler, MCP
// server) can create worktrees before it runs.
func poolCleanupOnce(rt *core.Runtime) {
	once, _ := poolCleanups.LoadOrStore(rt, &sync.Once{})
	once.(*sync.Once).Do(func() { poolCleanupStaleEntries(rt) })
}

// poolCleanupStaleEntries finishes what a crash interrupted: it removes busy
// entries and their checkouts. An entry whose folder is already a registered
// worktree was claimed and saved; it is only forgotten. Run it through
// poolCleanupOnce, so no claim or fill runs yet.
func poolCleanupStaleEntries(rt *core.Runtime) {
	pool, err := projects.LoadWorktreePool(rt)
	if err != nil {
		log.Printf("Worktree pool: %v", err)
		return
	}
	var stale []projects.PoolEntry
	for _, e := range pool.Entries {
		if e.Busy {
			stale = append(stale, e)
		}
	}
	if len(stale) == 0 {
		return
	}
	data, err := projects.LoadProjectsData(rt)
	if err != nil {
		// Without the list a claimed worktree looks like an orphan.
		log.Printf("Worktree pool: stale cleanup skipped: %v", err)
		return
	}
	registered := map[string]bool{}
	for _, w := range data.Worktrees {
		registered[w.Path] = true
	}
	for _, e := range stale {
		if registered[e.Path] {
			poolForget(rt, e)
		} else {
			poolRetire(rt, e, false)
		}
	}
}

// poolInWorktreesDir: an entry is usable when its folder is directly in the
// project's worktrees dir.
func poolInWorktreesDir(entry projects.PoolEntry, dir string) bool {
	return samePath(filepath.Dir(entry.Path), dir)
}

type poolStatusArgs struct {
	ProjectID string `json:"projectId"`
}

func poolStatusCmd(_ context.Context, rt *core.Runtime, a poolStatusArgs) (*projects.WorktreePoolStatus, error) {
	data, err := projects.LoadProjectsData(rt)
	if err != nil {
		return nil, err
	}
	if data.FindProject(a.ProjectID) == nil {
		return nil, errProjectNotFound(a.ProjectID)
	}
	idle, err := poolIdleCount(rt, a.ProjectID)
	if err != nil {
		return nil, err
	}
	return &projects.WorktreePoolStatus{Idle: idle, Filling: poolFillingCount(poolKey{rt, a.ProjectID})}, nil
}
