package projects

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/coollabsio/jean/internal/core"
)

// Orchestrators.
//
// An orchestrator is a Project with Orchestrator set. Like a server project it
// has a local scratch folder (<data>/orchestrators/<id>) that is not a git
// repo, and one base worktree, so the normal session pipeline works unchanged.
// Worktrees that it starts in real projects carry its id in
// Worktree.OrchestratorID.

const orcMaxNameLength = 100

func init() {
	core.CommandRequired("create_orchestrator", []string{"name"}, createOrchestratorCmd)
	core.CommandRequired("remove_orchestrator", []string{"project_id"}, removeOrchestratorCmd)
}

// orcScratchPath is <data>/orchestrators/<project-id>.
func orcScratchPath(rt *core.Runtime, projectID string) string {
	return filepath.Join(rt.DataDir, "orchestrators", projectID)
}

// orcValidateName returns the trimmed name of an orchestrator.
func orcValidateName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("Orchestrator name cannot be empty")
	}
	if utf8.RuneCountInString(name) > orcMaxNameLength {
		return "", fmt.Errorf("Orchestrator name is too long (max %d characters)", orcMaxNameLength)
	}
	return name, nil
}

type orcCreateArgs struct {
	Name string `json:"name"`
}

func createOrchestratorCmd(ctx context.Context, rt *core.Runtime, a orcCreateArgs) (*Project, error) {
	name, err := orcValidateName(a.Name)
	if err != nil {
		return nil, err
	}
	id := core.NewUUID()
	project := Project{
		ID:            id,
		Name:          name,
		Path:          orcScratchPath(rt, id),
		DefaultBranch: "orchestrator",
		AddedAt:       core.NowSecs(),
		Orchestrator:  true,
	}
	if err := os.MkdirAll(project.Path, 0o755); err != nil {
		return nil, fmt.Errorf("Failed to create orchestrator folder: %v", err)
	}
	if err := UpdateProjectsData(rt, func(data *ProjectsData) error {
		project.Order = data.NextOrder("")
		data.AddProject(project)
		return nil
	}); err != nil {
		RemoveOrchestratorFolder(rt, project)
		return nil, err
	}
	// The project is saved: clients must see it even when a later step fails.
	defer rt.EmitCacheInvalidation("projects")

	// Loading adds the base worktree for the new project.
	data, err := LoadProjectsData(rt)
	if err != nil {
		return nil, err
	}
	base := data.FindBaseSession(id)
	if base == nil {
		return nil, fmt.Errorf("Base session not found for project: %s", id)
	}
	if InitServerSession != nil {
		if err := InitServerSession(ctx, rt, base.ID, base.Path); err != nil {
			return nil, err
		}
	}
	return &project, nil
}

// removeOrchestratorCmd removes an orchestrator, its sessions and its scratch
// folder. Linked worktrees stay. The work itself is the remove_project command.
func removeOrchestratorCmd(ctx context.Context, rt *core.Runtime, a projectIDArgs) (any, error) {
	data, err := LoadProjectsData(rt)
	if err != nil {
		return nil, err
	}
	project := data.FindProject(a.ProjectID)
	if project == nil {
		return nil, errProjectNotFound(a.ProjectID)
	}
	if !project.Orchestrator {
		return nil, errors.New("Project is not an orchestrator.")
	}
	args, _ := json.Marshal(map[string]string{"projectId": a.ProjectID})
	_, err = core.Dispatch(ctx, rt, "remove_project", args)
	return nil, err
}

// RemoveOrchestratorFolder deletes the scratch folder of an orchestrator. It
// does nothing for another project, or when the stored path is not exactly
// Jean's own folder for that id.
func RemoveOrchestratorFolder(rt *core.Runtime, project Project) {
	scratch := orcScratchPath(rt, project.ID)
	if !project.Orchestrator || filepath.Clean(project.Path) != scratch ||
		filepath.Dir(scratch) != filepath.Join(rt.DataDir, "orchestrators") {
		return
	}
	orcWorkMu.Lock()
	defer orcWorkMu.Unlock()
	if err := os.RemoveAll(scratch); err != nil {
		log.Printf("Failed to remove orchestrator folder %s: %v", scratch, err)
	}
}

// CheckNotOrchestrator returns the error for git work on an orchestrator; nil for
// any other project.
func CheckNotOrchestrator(project *Project) error {
	if !project.Orchestrator {
		return nil
	}
	return fmt.Errorf("%s is an orchestrator, not a git project", project.Name)
}

// OrchestratorFor is the orchestrator a worktree is linked to; nil when it has
// no link or the orchestrator is gone.
func (d *ProjectsData) OrchestratorFor(w *Worktree) *Project {
	if w.OrchestratorID == nil {
		return nil
	}
	if p := d.FindProject(*w.OrchestratorID); p != nil && p.Orchestrator {
		return p
	}
	return nil
}

// OrchestratorLink checks the orchestratorId argument of a command that makes
// a worktree, and returns the value to store. Absent or empty is no link.
func (d *ProjectsData) OrchestratorLink(id *string) (*string, error) {
	if id == nil || *id == "" {
		return nil, nil
	}
	if p := d.FindProject(*id); p == nil || !p.Orchestrator {
		return nil, fmt.Errorf("Orchestrator not found: %s", *id)
	}
	return id, nil
}

// IsScratch reports a server or an orchestrator: its folder is not a git repo,
// and git run there would walk up to a parent repo.
func (p *Project) IsScratch() bool { return p.Server != nil || p.Orchestrator }

// ScratchWorktreeIDs are the worktrees of scratch projects. Git polling and
// checkpoints skip them.
func ScratchWorktreeIDs(rt *core.Runtime) map[string]bool {
	ids := map[string]bool{}
	data, err := LoadProjectsData(rt)
	if err != nil {
		return ids
	}
	for _, w := range data.Worktrees {
		if p := data.FindProject(w.ProjectID); p != nil && p.IsScratch() {
			ids[w.ID] = true
		}
	}
	return ids
}

// IsScratchWorktree reports whether the worktree belongs to a scratch project.
func IsScratchWorktree(rt *core.Runtime, worktreeID string) bool {
	return ScratchWorktreeIDs(rt)[worktreeID]
}
