package projects

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/platform"
)

// Work items of an orchestrator, in <data>/orchestrators/<id>/work.json.
//
// The MCP tool set_work_items writes the file. The folder is also the agent's
// working folder, so the agent can write the file directly: reads use the same
// checks as writes and drop what does not pass. Only the shape is checked here;
// the tool checks that the worktrees and sessions exist.

const (
	orcWorkFile          = "work.json"
	orcWorkVersion       = 1
	orcWorkMaxBytes      = 1 << 20
	orcWorkMaxItems      = 200
	orcWorkMaxTextLength = 120
	orcWorkMaxURLLength  = 500
)

// OrchestratorWorkStates are the states a work item can have.
var OrchestratorWorkStates = []string{"waiting", "running", "review", "needs_user", "done", "failed"}

var orcWorkIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,100}$`)

// OrchestratorWorkItem is one piece of work that an orchestrator tracks.
type OrchestratorWorkItem struct {
	Name string `json:"name"`
	// Project is a name to show, not an id.
	Project    string `json:"project"`
	State      string `json:"state"`
	WorktreeID string `json:"worktreeId,omitempty"`
	SessionID  string `json:"sessionId,omitempty"`
	PRURL      string `json:"prUrl,omitempty"`
}

// orcWorkMu guards every read and write of a work file, and the removal of the
// folder it is in.
var orcWorkMu sync.Mutex

// normalize trims the item and checks its shape.
func (i *OrchestratorWorkItem) normalize() error {
	for _, field := range []struct {
		name  string
		value *string
	}{{"name", &i.Name}, {"project", &i.Project}} {
		*field.value = strings.TrimSpace(*field.value)
		if n := utf8.RuneCountInString(*field.value); n < 1 || n > orcWorkMaxTextLength {
			return fmt.Errorf("%s must have 1 to %d characters", field.name, orcWorkMaxTextLength)
		}
		if strings.ContainsFunc(*field.value, unicode.IsControl) {
			return fmt.Errorf("%s must not have control characters", field.name)
		}
	}
	if !slices.Contains(OrchestratorWorkStates, i.State) {
		return fmt.Errorf("state must be one of: %s", strings.Join(OrchestratorWorkStates, ", "))
	}
	if i.WorktreeID != "" && !orcWorkIDRe.MatchString(i.WorktreeID) {
		return errors.New("worktreeId is not a valid id")
	}
	if i.SessionID != "" && !orcWorkIDRe.MatchString(i.SessionID) {
		return errors.New("sessionId is not a valid id")
	}
	if i.PRURL != "" {
		u, err := url.Parse(i.PRURL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
			return errors.New("prUrl must be an https URL with a host and no user info")
		}
		if len(i.PRURL) > orcWorkMaxURLLength {
			return fmt.Errorf("prUrl must have at most %d characters", orcWorkMaxURLLength)
		}
	}
	return nil
}

// orcWorkPath is the work file of an existing orchestrator. It fails for any
// other project, and when the folder or the file is not a plain one: a link
// there could point outside Jean's data.
func orcWorkPath(rt *core.Runtime, projectID string) (string, error) {
	data, err := LoadProjectsData(rt)
	if err != nil {
		return "", err
	}
	project := data.FindProject(projectID)
	if project == nil {
		return "", errProjectNotFound(projectID)
	}
	if !project.Orchestrator {
		return "", errors.New("Project is not an orchestrator.")
	}
	folder := orcScratchPath(rt, project.ID)
	if filepath.Dir(folder) != filepath.Join(rt.DataDir, "orchestrators") {
		return "", errors.New("Invalid orchestrator folder")
	}
	if info, err := os.Lstat(folder); err == nil && !info.IsDir() {
		return "", errors.New("The orchestrator folder is not a normal folder")
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	path := filepath.Join(folder, orcWorkFile)
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a normal file", orcWorkFile)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	return path, nil
}

// orcReadWork returns the valid items of a work file, none when it is missing,
// too big or corrupt.
func orcReadWork(path string) []OrchestratorWorkItem {
	items := []OrchestratorWorkItem{}
	file, err := os.Open(path)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			log.Printf("Failed to open %s: %v", path, err)
		}
		return items
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, orcWorkMaxBytes+1))
	if err != nil || len(raw) > orcWorkMaxBytes {
		log.Printf("Ignored %s: too big or not readable (%v)", path, err)
		return items
	}
	var stored struct {
		Version int               `json:"version"`
		Items   []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(raw, &stored); err != nil || stored.Version != orcWorkVersion {
		log.Printf("Ignored %s: version %d, %v", path, stored.Version, err)
		return items
	}
	for _, entry := range stored.Items {
		var item OrchestratorWorkItem
		if json.Unmarshal(entry, &item) != nil || item.normalize() != nil {
			continue
		}
		if items = append(items, item); len(items) == orcWorkMaxItems {
			break
		}
	}
	return items
}

// OrchestratorWork returns the work items of an orchestrator. A bad work file
// reads as an empty list; only a project that is no orchestrator is an error.
func OrchestratorWork(rt *core.Runtime, projectID string) ([]OrchestratorWorkItem, error) {
	data, err := LoadProjectsData(rt)
	if err != nil {
		return nil, err
	}
	if p := data.FindProject(projectID); p == nil {
		return nil, errProjectNotFound(projectID)
	} else if !p.Orchestrator {
		return nil, errors.New("Project is not an orchestrator.")
	}
	orcWorkMu.Lock()
	defer orcWorkMu.Unlock()
	path, err := orcWorkPath(rt, projectID)
	if err != nil {
		log.Printf("Ignored the work items of orchestrator %s: %v", projectID, err)
		return []OrchestratorWorkItem{}, nil
	}
	return orcReadWork(path), nil
}

// SetOrchestratorWork replaces the work items of an orchestrator. check gets
// the saved items and each new item in turn, and may complete the item.
func SetOrchestratorWork(rt *core.Runtime, projectID string, items []OrchestratorWorkItem, check func(saved []OrchestratorWorkItem, item *OrchestratorWorkItem) error) error {
	if len(items) > orcWorkMaxItems {
		return fmt.Errorf("Too many work items: %d (max %d)", len(items), orcWorkMaxItems)
	}
	orcWorkMu.Lock()
	defer orcWorkMu.Unlock()
	path, err := orcWorkPath(rt, projectID)
	if err != nil {
		return err
	}
	saved := orcReadWork(path)
	next := make([]OrchestratorWorkItem, 0, len(items))
	for n, item := range items {
		err := item.normalize()
		if err == nil {
			err = check(saved, &item)
		}
		if err != nil {
			return fmt.Errorf("items[%d] (%q): %w", n, item.Name, err)
		}
		next = append(next, item)
	}
	raw, err := json.MarshalIndent(map[string]any{"version": orcWorkVersion, "items": next}, "", "  ")
	if err != nil {
		return err
	}
	return platform.WriteFileAtomically(path, raw)
}
