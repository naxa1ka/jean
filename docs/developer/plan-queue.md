# Native plan queue

## Purpose

The plan queue runs the plan files in `<worktree>/.jean/plans/` one by one.
Each plan runs in a new Claude session in YOLO mode. It replaces the external
Node runner `jean-queue`, which drove Jean through the Web Access WebSocket.
The native runner needs no WebSocket, PID file or stop script, and Web Access
can be off. The file format and folder layout are the same as jean-queue, so
the `plan-queue` skill and `jqp add` keep working.

This is the Go port of the Rust fork's runner (fork commit `5150c962`). The
historical designs of the fork are
`docs/superpowers/specs/2026-11-15-native-plan-queue-design.md` and
`docs/superpowers/specs/2026-11-16-plan-queue-mcp-findings-design.md`; this
file describes the current Go code.

## Turning it on

`Project.plan_queue_settings` (`enabled`, `default_model`, `fix_findings`) is saved through
`update_project_settings` (`planQueueSettings`, a nullable struct: absent keeps
it, `null` clears it). The switches and the model picker are in Project
Settings → Plan queue (`src/components/projects/panes/PlanQueuePane.tsx`,
direct link `openProjectSettings(projectId, 'plan-queue')`). The fork had them
in Project Settings → General; the port gives the queue its own pane, as
upstream does for Mr. Robot, and keeps `GeneralPane` small. Folder projects
show no controls and the runner skips them. `default_model: null` means Jean's
default Claude model. `fix_findings` (default off) turns on the findings review
(see "Findings review").

## File layout

```
.jean/plans/*.md            pending; run order = file name sort
.jean/plans/running/        claimed plan + <plan>.sid.txt
.jean/plans/done/           + <plan>.sid.txt (the UI links the session)
.jean/plans/failed/         + <plan>.sid.txt (sessionId, at, reason)
.jean/plans/paused/         skipped plans, out of the queue
.jean/plans/QUEUE_PAUSED    marker: queue paused
.jean/blocked/*.md          blocker markers written by a plan session
.jean/findings/<plan file name>   findings that the plan session reported (not in git)
.jean/findings/<plan stem>.fix.md fix plan written by the triage session (not in git)
```

- `<plan>.sid.txt` keeps the jean-queue format
  (`sessionId=…\nat=…\nworktree=…\nhead=…\n`), so a run claimed by one runner
  can be adopted by the other.
- `.sid.txt` has three optional keys for the findings review: `phase`
  (`triage` or `fix`), `phaseSid` (session of that phase) and `phaseHead` (HEAD
  at the start of the fix run). `sessionId` and `head` always keep the plan
  session and the plan start head, so older readers see no change. In `done/`
  and `failed/` a plan that ran a later phase has `sessionId` = plan session and
  `phase` / `phaseSid` = the last phase.
- The pause marker is `QUEUE_PAUSED`, not `PAUSED`: on a case-insensitive file
  system `PAUSED` and the `paused/` folder are the same name.
- Only `*.md` files in `.jean/blocked/` count (a `.gitkeep` does not block).
- Keep `.jean/` out of git: add it to the repo `.gitignore` or to
  `.git/info/exclude`. The runner moves files in `.jean/plans/` all the time,
  and plan sessions commit, so a `git add -A` in a plan can commit queue state.

## Code layout

| File                                                | Role                                                                                            |
| --------------------------------------------------- | ----------------------------------------------------------------------------------------------- |
| `internal/planqueue/outcome.go`                     | `decideOutcome` (pure port of jean-queue `outcome.mjs`)                                         |
| `internal/planqueue/findings.go`                    | findings review: `phase`, `afterPhase`, `triageOutcome`, `recoveryTarget`, prompts              |
| `internal/planqueue/gates.go`                       | `parseNeeds` / `needsMet` (`needs-slice`, `needs-file`)                                         |
| `internal/planqueue/files.go`                       | buckets, moves, atomic claim, `.sid.txt`, `NNN-` prefix, name validation                        |
| `internal/planqueue/queue.go`                       | queue reads (`readQueue`, `summarize`) and mutations (`addPlan`, `reorderPlans`, `applyAction`) |
| `internal/planqueue/commands.go`                    | command registration (`core.CommandRequired`), `core.OnStart` / `OnStop`                        |
| `internal/planqueue/state.go`                       | runner state shared by the commands and the runner, `queueMu`                                   |
| `internal/planqueue/rules.go`                       | pure runner decisions (skip, pick, run end, recovery)                                           |
| `internal/planqueue/scheduler.go`                   | 10 s tick, claim/start/finish, restart recovery, wait reasons                                   |
| `internal/mcpserver/tools_planqueue.go`             | Jean MCP queue tools (schemas in `internal/mcpserver/tools.json`)                               |
| `internal/preferences/prompts_gen.go`, `prompts.go` | default prompt section `## Jean Plan Queue`, legacy-default upgrade                             |
| `src/services/plan-queue.ts`                        | query keys, `usePlanQueue`, `usePlanQueueSummaries`, `usePlanQueueSummariesFor`, mutations      |
| `src/components/plan-queue/PlanQueueDialog.tsx`     | queue dialog (mounted once in `MainWindow`)                                                     |
| `src/components/plan-queue/PlanQueueProgress.tsx`   | canvas progress strip, mobile menu item                                                         |
| `src/components/plan-queue/plan-queue-utils.ts`     | pure helpers (`planQueueStatusText`, `formatElapsed`, `movePlan`)                               |
| `src/components/projects/panes/PlanQueuePane.tsx`   | Project Settings → Plan queue                                                                   |

## Runner rules

The runner starts with `core.OnStart(start)` and stops with `core.OnStop(stop)`
(`commands.go`). Every 10 s it looks at each worktree of each project with
`enabled = true` (not folders).

**Skip a worktree** when it has an owned live run, `QUEUE_PAUSED` exists, a
blocker marker exists, `running/` holds a plan that the runner does not own
(an orphan or another runner's claim), or a session that the runner did not
start is live in any mode except `plan` (upstream also has `auto` and
`supervised`; a session with no known mode does not block).

**Pick** the lowest-sorted pending plan whose gate is met. Gates are in the
first 5 lines; a malformed gate line fails closed. When no plan is ready, the
runner stores a wait reason for the UI.

**Start:**

1. Create a Claude session (name = plan file name without `.md`), then rename
   it to the same name with `rename_session`. Upstream auto-naming replaces a
   `create_session` name on the first send; a manual name is kept.
2. Read HEAD (the start head).
3. Claim: one atomic rename into `running/`, then write `.sid.txt`. If the
   rename fails, another runner took the file: Jean closes its new empty
   session and skips the plan. This is the second-runner guard; there is no
   lockfile.
4. Model pin: `<!-- model: <id> -->` on the first line, else `default_model`.
   If the model cannot be set, the plan goes to `failed/` and is never sent. A
   plan never runs on a model other than its pin.
5. Set YOLO mode and send the plan text (`backend.Send` in a goroutine; it
   returns at the end of the whole turn). Before the first send the runner sets
   the worktree's `BranchNamingCompleted = true`, so branch auto-naming never
   renames the branch under a running queue. The flag stays set: a later first
   message of the user in that worktree does not rename the branch either.
   A model pin that upstream routes to another backend (`gpt-*`, `cursor/`,
   `opencode/`, `pi/`, ...) fails the plan with `model <id> is not a Claude model`.

**Outcome** (`decide_outcome`, in this order):

| Facts                                           | Bucket                                   |
| ----------------------------------------------- | ---------------------------------------- |
| session error (also `chat:cancelled`)           | failed: `session error`                  |
| blocker marker                                  | failed                                   |
| HEAD not readable                               | failed                                   |
| HEAD moved since the claim                      | done                                     |
| HEAD same, session never ran, earlier tries < 2 | pending again (re-queued)                |
| HEAD same, session never ran, 3rd try           | failed: `session never ran (3 tries)`    |
| HEAD same, otherwise                            | failed: `no new commit on worktree HEAD` |

The main end signal is the return of the send; chat end events (`chat:done`,
`chat:error`, `chat:cancelled`, through `rt.Subscribe`) and the per-tick
run-state check catch the rest. Tries are kept in memory and reset on restart,
as in jean-queue.

**Queued prompts keep a run open.** Upstream drains the session's message
queue after every send, so a prompt queued in a plan session runs as a new
turn right after the plan turn. For runs the runner started, queued prompts
count as live, and after the send returns the outcome waits for two ended
observations at least 5 s apart with the same run count (`settled`). Adopted
runs ignore queued prompts: the resume path never drains.

**Restart recovery:** the first time the runner sees a worktree of an enabled
project, each `running/*.md` is checked through its `.sid.txt` session id:
live → adopt, ended → decide the outcome and move, no sid or unknown state →
leave it as an orphan (the dialog shows it).

**Windows:** Claude runs are detached processes that write to the run log, and
upstream's startup scan tails them again after a restart. So a plan that ran
when Jean quit is adopted and ends by the normal HEAD outcome, also on Windows
(`proc.SpawnDetachedClaude` has a Windows build).

## Findings review

With `fix_findings` on, the runner acts on the findings that a plan reports. One
round only:

```
plan run (session 1)  --Done--> .jean/findings/<plan file name> exists?
   no  -> done/
   yes -> triage run (session 2, changes no code) --> .jean/findings/<plan stem>.fix.md exists?
            no  -> done/
            yes -> fix run (session 3, message = fix plan text) -> done/ or failed/
```

- `start_plan` deletes a stale findings file and fix plan of the plan file name
  (switch on or off). With the switch on it appends `report_instruction` to the
  plan message: write each finding to the findings file; no findings = no file.
  The plan file on disk is not changed.
- The triage session (name `<plan stem>-triage`) reads the plan, the diff since
  the plan start head and the findings file, marks each finding `fix` / `no fix`
  under `## Triage`, and writes a cold-start fix plan when at least one is `fix`.
- The fix session (name `<plan stem>-fix`) gets the fix plan text as its message.
- Outcome rules (`after_phase`): the plan phase uses `decide_outcome`, and only
  `Done` can start triage. The triage phase uses `triage_outcome` (session error,
  blocker marker, session never ran → `failed/` with `findings triage: <reason>`;
  a triage run makes no commit). The fix phase uses `decide_outcome` with the HEAD
  at the start of the fix run; a result that is not `Done` is `failed/` with
  `findings fix: <reason>`. A fix run never goes back to pending.
- The loop guard is structural: `after_phase(Fix, …)` returns only `Finish`, the
  findings instruction is appended only in `start_plan`, and `recovery_target`
  maps an unknown phase to `Fix`. Maximum 3 sessions per plan.
- The plan stays in `running/` and owned from the plan run to the end of the last
  phase: the ended run is replaced by the run of the next phase in one lock scope,
  so the dialog never shows the plan as stuck.
- A later phase starts also when `QUEUE_PAUSED` exists, the project switch was
  turned off or a foreign session is live. Pause and the switch stop the next
  plan, not the phases of the plan that runs.
- Restart: recovery checks the session of the current phase (`phaseSid`) and
  adopts it, or reclaims it. A reclaimed run (ended while Jean was closed) never
  starts a later phase: it finishes with the outcome of its phase.
- After a `findings triage:` / `findings fix:` failure the work of the slice is
  already on its branch. To continue the stack, move the plan file from
  `failed/` to `done/` by hand. Retry runs the whole plan again (and can start
  one new round).
- Queue sessions get the parallel-execution prompt and the language from
  preferences (earlier the runner passed none).

Queue commands and the tick share `queueMu` (`state.go`), so a command never
moves files while a tick picks, claims or finishes a plan.

## Commands and cache key

Each command is registered once with `core.CommandRequired` in
`internal/planqueue/commands.go`. Native (MyGo bridge) and web access
(WebSocket) share the one `core.Dispatch` registry. Args are camelCase.

| Command                    | Args                                                                                                  |
| -------------------------- | ----------------------------------------------------------------------------------------------------- |
| `get_plan_queue`           | `worktreeId`                                                                                          |
| `get_plan_queue_summaries` | `projectId` (only worktrees that have a plans folder)                                                 |
| `plan_queue_add`           | `worktreeId, name, content` → `NNN-<slug>.md` at the end                                              |
| `plan_queue_reorder`       | `worktreeId, names` (must equal the pending set)                                                      |
| `plan_queue_action`        | `worktreeId, action, name?` — `pause`, `resume`, `retry`, `skip`, `unskip`, `remove`, `clear_blocked` |

- Mutating commands resolve the worktree path from Jean's project data (never
  from the client), validate `name` (plain `*.md` file name: no `/`, `\` or
  `:`, no `..`, no leading `.`), and refuse to touch a plan in `running/`.
- Every move or mutation emits `cache:invalidate` with the key `plan-queue`.
  All frontend query keys start with `plan-queue` (`planQueueQueryKeys`), so
  one invalidation refreshes the dialog and the canvas strips.
- `get_plan_queue_summaries` returns raw worktree ids from the owning server;
  `getPlanQueueSummaries` scopes them like the project id.

## UI entry points

- **Menu:** "Plan queue…" in `WorktreeDropdownMenu` and `WorktreeContextMenu`
  (through `useWorktreeMenuActions`), only when the project has the queue
  enabled. It sets `ui-store.planQueueTarget`, which opens `PlanQueueDialog`.
- **Canvas strip:** the canvas can show worktrees of several projects and
  servers. `ProjectCanvasView` collects the project ids of the shown rows whose
  project has the queue enabled, calls `usePlanQueueSummariesFor` once (one
  query per project id, 10 s poll) and passes each row its summary. The strip
  shows on every filter tab for a worktree with `total > 0`; on the Mr. Robot
  tab it comes after the Mr. Robot strip. The text comes from
  `planQueueStatusText` (blocked → stuck → paused → running → waiting →
  pending → done). "Stuck" means `orphaned`: a plan in `running/` that the
  runner does not own. Only owned plans count as `runningPlan`. A
  `failedCount > 0` adds `· N failed` (a drained queue shows
  `Queue 5/5 · 2 failed`, not `done`). Blocked, stuck, waiting and failed use
  the warning color. A click on the text opens the dialog; the button pauses or
  resumes, and it is hidden for a drained queue that is not paused.
- **Mobile:** compact rows show the strip as one muted line. Pause/Resume is in
  the row long-press menu (`PlanQueueMenuItem`, through the
  `CanvasWorktreeRow` `planQueue` prop).

## MCP tools

Jean MCP lets an agent read and change the queue. Each tool
(`internal/mcpserver/tools_planqueue.go`, schemas in `tools.json`) calls an
existing queue command through `core.Dispatch`. No extra command exists.

| Tool                     | Args                                                    | Result                                              | Limits             |
| ------------------------ | ------------------------------------------------------- | --------------------------------------------------- | ------------------ |
| `get_plan_queue`         | `worktreeId`                                            | `{ enabled, defaultModel, fixFindings, queue }`     | read only          |
| `plan_queue_add`         | `worktreeId`, `name`, `content`                         | `{ name }` (`NNN-<slug>.md`)                        | `rateLimitedTools` |
| `plan_queue_action`      | `worktreeId`, `action`, `name?`                         | `{ ok: true }`                                      | `rateLimitedTools` |
| `set_plan_queue_enabled` | `projectId`, `enabled`, `defaultModel?`, `fixFindings?` | `{ projectId, enabled, defaultModel, fixFindings }` | `rateLimitedTools` |

- `action` is one of `pause`, `resume`, `retry`, `skip`, `unskip`, `remove`,
  `clear_blocked`. Any other value is invalid params (-32602).
- `defaultModel`: absent keeps the stored model; an empty string or `null`
  clears it; a string is trimmed and stored.
- `fixFindings`: absent keeps the stored value; a boolean sets it; any other
  type is invalid params.
- `set_plan_queue_enabled` loads the project's `plan_queue_settings`, changes
  only `enabled` and `defaultModel`, and saves the whole struct through
  `update_project_settings`. Folder projects are refused.
- **Approval rule:** upstream Jean MCP has no approval gate, so the tools are
  only rate-limited (`rateLimitedTools` in `internal/mcpserver/calltool.go`).
  The fork put `set_plan_queue_enabled` in `APPROVAL_TOOLS`. The tool
  descriptions and the system prompt tell the agent to ask the user first.
- **Gate ref rule:** a `needs-file` gate whose ref starts with `-` is not met
  (reason `bad gate ref: <ref>`), and git is not started. Plan content can now
  come from agents, and git would read a ref such as `--output=...` as an option.
- **Known exposure:** `needs-file` accepts an absolute `repo` path, so a plan
  can test whether a file in another local git repo contains a text.

## System prompt

The default global system prompt ends with a `## Jean Plan Queue` section. It
tells agents when to split work into slices and which MCP tools to use. Two
copies must stay equal: `DefaultGlobalSystemPrompt` in
`internal/preferences/prompts_gen.go` and `DEFAULT_GLOBAL_SYSTEM_PROMPT` in
`src/types/preferences.ts`. A stored prompt equal to the default without this
section is a legacy default and gets the new text
(`globalPromptWithoutPlanQueue` in `internal/preferences/prompts.go`); a
customized prompt is kept. `globalPromptWithoutPlanQueue` is derived from the
current default: when the default changes again, freeze the old text first.
The section counts against the budget in
`TestDefaultInstructionsHaveNoDuplicateRulesAndFitBudget`
(`internal/chat/prompts_test.go`, 15 500 in the port, section under 1 100
bytes): shorten the text, do not raise the limit.

## Migration from jean-queue

Jean cannot detect the Node runner. Before you turn on the switch:

1. Add the project to `excludeProjects` in the jean-queue `config.json` (or
   stop jean-queue).
2. Turn on Project Settings → Plan queue → Run plan queue.

Plans already in `running/` from jean-queue are adopted through their
`.sid.txt`.
