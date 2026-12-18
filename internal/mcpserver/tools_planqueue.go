package mcpserver

import (
	"slices"
	"strings"

	"github.com/coollabsio/jean/internal/projects"
)

// Plan queue tools. They reuse the queue commands of internal/planqueue;
// get_plan_queue only reads.

var planQueueActions = []string{"pause", "resume", "retry", "skip", "unskip", "remove", "clear_blocked"}

func init() {
	registerTools(map[string]toolFunc{
		"get_plan_queue":         getPlanQueueTool,
		"plan_queue_add":         planQueueAddTool,
		"plan_queue_action":      planQueueActionTool,
		"set_plan_queue_enabled": setPlanQueueEnabledTool,
	})
}

// planQueueSettings is the project's stored settings, the zero value when
// unset.
func planQueueSettings(p *projects.Project) projects.ProjectPlanQueueSettings {
	if p.PlanQueueSettings == nil {
		return projects.ProjectPlanQueueSettings{}
	}
	return *p.PlanQueueSettings
}

func getPlanQueueTool(c *call) (any, error) {
	id, err := c.args.requireStr("worktreeId")
	if err != nil {
		return nil, err
	}
	project, err := resolveWorktreeProject(c.rt, id)
	if err != nil {
		return nil, err
	}
	settings := planQueueSettings(project)
	queue, err := dispatch(c.ctx, c.rt, "get_plan_queue", map[string]any{"worktreeId": id})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"enabled":      settings.Enabled,
		"defaultModel": settings.DefaultModel,
		"fixFindings":  settings.FixFindings,
		"queue":        queue,
	}, nil
}

func planQueueAddTool(c *call) (any, error) {
	id, err := c.args.requireStr("worktreeId")
	if err != nil {
		return nil, err
	}
	name, err := c.args.requireNonEmptyStr("name")
	if err != nil {
		return nil, err
	}
	content, err := c.args.requireNonEmptyStr("content")
	if err != nil {
		return nil, err
	}
	if _, err := resolveWorktree(c.rt, id); err != nil {
		return nil, err
	}
	if err := ensureWorktreeNotArchived(c.rt, id); err != nil {
		return nil, err
	}
	queued, err := dispatch(c.ctx, c.rt, "plan_queue_add", map[string]any{"worktreeId": id, "name": name, "content": content})
	if err != nil {
		return nil, err
	}
	return map[string]any{"name": queued}, nil
}

func planQueueActionTool(c *call) (any, error) {
	id, err := c.args.requireStr("worktreeId")
	if err != nil {
		return nil, err
	}
	action, err := c.args.requireStr("action")
	if err != nil {
		return nil, err
	}
	if !slices.Contains(planQueueActions, action) {
		return nil, invalidParams("Invalid action: %s. Supported values: %s", action, strings.Join(planQueueActions, ", "))
	}
	if _, err := resolveWorktree(c.rt, id); err != nil {
		return nil, err
	}
	if err := ensureWorktreeNotArchived(c.rt, id); err != nil {
		return nil, err
	}
	payload := map[string]any{"worktreeId": id, "action": action}
	if name := c.args.optionalStr("name"); name != "" {
		payload["name"] = name
	}
	if _, err := dispatch(c.ctx, c.rt, "plan_queue_action", payload); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

// setPlanQueueEnabledTool changes only the fields it owns; absent optional
// arguments keep the stored value. There is no approval gate in Jean MCP:
// the tool description tells the agent to ask the user first.
func setPlanQueueEnabledTool(c *call) (any, error) {
	id, err := c.args.requireStr("projectId")
	if err != nil {
		return nil, err
	}
	enabled, ok := c.args.boolean("enabled")
	if !ok {
		return nil, invalidParams("'enabled' must be a boolean")
	}
	// defaultModel: absent = keep, null or blank = clear, string = set.
	var model **string
	if v, present := c.args["defaultModel"]; present {
		switch v := v.(type) {
		case nil:
			model = new(*string)
		case string:
			var m *string
			if t := strings.TrimSpace(v); t != "" {
				m = &t
			}
			model = &m
		default:
			return nil, invalidParams("'defaultModel' must be a string or null")
		}
	}
	var fixFindings *bool
	if v, present := c.args["fixFindings"]; present {
		b, ok := v.(bool)
		if !ok {
			return nil, invalidParams("'fixFindings' must be a boolean")
		}
		fixFindings = &b
	}

	project, err := resolveProject(c.rt, id)
	if err != nil {
		return nil, err
	}
	if project.IsFolder {
		return nil, invalidParams("folders have no plan queue")
	}
	settings := planQueueSettings(project)
	settings.Enabled = enabled
	if model != nil {
		settings.DefaultModel = *model
	}
	if fixFindings != nil {
		settings.FixFindings = *fixFindings
	}
	if _, err := dispatch(c.ctx, c.rt, "update_project_settings", map[string]any{"projectId": id, "planQueueSettings": settings}); err != nil {
		return nil, err
	}
	return map[string]any{
		"projectId":    id,
		"enabled":      settings.Enabled,
		"defaultModel": settings.DefaultModel,
		"fixFindings":  settings.FixFindings,
	}, nil
}
