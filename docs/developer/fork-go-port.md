# Fork Go port

Upstream `coollabsio/jean` deleted the Rust/Tauri app and rewrote the backend in Go (v1.1.0+).
To keep the fork `naxa1ka/jean` close to upstream, the fork now starts from upstream v1.1.6 exactly:
a merge commit has the fork `main` and upstream as parents, and its tree is upstream's tree. The old
fork code stays in history only. The fork features are added back in Go and TypeScript, one PR per
slice (slices 02–37).

- Fork reference (last fork `main` before the port, old Rust code): `5150c962`
- Upstream base (v1.1.6, `upstream/main`): `d73e9663`

Read old fork code with `git show 5150c962:<path>` (Rust code was in `jean-core/src/` and `src-tauri/src/`).

Feature docs of the ported fork features: [Marks](./marks.md).

## Fork features and port status

Each slice sets its own row to `done`.

| NN  | Slice                                                                                               | Ports fork commit(s)              | Status |
| --- | --------------------------------------------------------------------------------------------------- | --------------------------------- | ------ |
| 01  | upstream-base — merge commit with tree = upstream v1.1.6; this file                                 | —                                 | done   |
| 02  | projects-data-compat — typed fork fields in `projects.json` + `jean.json` claim                     | data of #10–#37                   | done   |
| 03  | prefs-session-compat — typed fork fields in `preferences.json`, session labels, index `label_names` | data of marks, archive, #18       | done   |
| 04  | small-fixes — Chromium paste dedupe; `request_secret` tool text                                     | 8169c657, 770f456c                | done   |
| 05  | pr-push-merge — merge on PR push instead of force-push                                              | 5150c962                          | done   |
| 06  | pr-autolink — backend PR auto-link after each run                                                   | fd0489fa                          | done   |
| 07  | pr-badge — clickable PR capsule on sidebar rows                                                     | d982ab53                          | done   |
| 08  | archive-backend — archive/unarchive/list commands, retention, checkout restore                      | 8b310b36                          | done   |
| 09  | archive-ui — archive menu, Archived worktrees field, retention input                                | 8b310b36, ff09bd58                | done   |
| 10  | close-bypass-modifier — skip close confirmation with a modifier                                     | e96d89cc                          | done   |
| 11  | middle-click-archive — modifier + middle-click archives a worktree                                  | 77293cb4                          | done   |
| 12  | close-other-tabs — Close Other Tabs / Close Tabs to the Right                                       | ab2c974d                          | done   |
| 13  | plan-queue-core — pure core: outcome, gates, sid file, file buckets                                 | 243fec75                          | done   |
| 14  | plan-queue-commands — project setting + queue commands + cache key                                  | 16ae5f23 (backend)                | done   |
| 15  | plan-queue-runner — scheduler, session start, outcome, recovery                                     | 01dd90fa                          | done   |
| 16  | plan-queue-mcp-prompt — MCP tools + default prompt section                                          | 65cdc7b8, 117d9d38                | done   |
| 17  | plan-queue-findings — review and fix reported findings                                              | 59a8602c                          | done   |
| 18  | plan-queue-dialog — TS types/service, queue dialog, menu entry                                      | 16ae5f23 (TS), a13ef522           | done   |
| 19  | plan-queue-settings-canvas — settings switch, canvas progress, docs                                 | a13ef522, ba4d9c3f                | done   |
| 20  | pool-backend — pool storage, maintainer, status command                                             | b010f28b                          | done   |
| 21  | pool-take-claim — take from pool in create_worktree, claim script                                   | 22fc932f                          | done   |
| 22  | pool-ui — pool settings UI, claim field, wizard keeps scripts                                       | e439555a                          | done   |
| 23  | groups-backend — group commands, capability, TS hooks/libs                                          | 986198be                          | done   |
| 24  | groups-sidebar — sidebar group headers, collapse, move menu                                         | e10e01a7                          | done   |
| 25  | groups-sidebar-drag — drag between groups, reorder groups                                           | 33a08a16                          | done   |
| 26  | groups-canvas — design note + groups on the project canvas                                          | 76750152                          | done   |
| 27  | groups-canvas-drag — drag between groups on the canvas, docs                                        | 4ae27b6f                          | done   |
| 28  | marks-session-go — many marks per session (Go)                                                      | c2f79fd6                          | done   |
| 29  | marks-session-ui — many marks per session (TS data + UI)                                            | 5a11946f                          | done   |
| 30  | marks-list — global mark list (Go + TS data, migrations)                                            | d8684e84                          | done   |
| 31a | marks-settings — Settings → Marks pane, `lib/marks.ts`, open pane per server                        | 07232f30                          | done   |
| 31b | marks-picker — picker uses definitions, multi-server mark lists                                     | 07232f30                          | done   |
| 32  | marks-rename-remove — rename and remove marks everywhere                                            | d4306911                          | done   |
| 33  | marks-tracked-go — tracked items backend + TS service                                               | a01e98ef (backend)                | done   |
| 34  | marks-tracked-bell — Tracked tab in the bell + layout fixes                                         | a01e98ef (UI), 4be8ae99, 6b8fe2af | done   |
| 35  | marks-canvas-badge — canvas badge + quick tracked toggles                                           | 20e1a09e                          | done   |
| 36  | marks-sidebar-capsule — sidebar marks capsule + Marks… menu, docs                                   | d196beff                          | done   |
| 37  | cutover-check — Windows build, data round-trip on a copy of real data, cutover steps                | —                                 | done   |

## Persisted fork data

The old fork wrote these keys. They must load and save unchanged. Upstream decoders drop unknown keys
on save, so each key must be a typed field (slices 02–03 add them).

- `projects.json`: `Project.worktree_groups[{id,name,order}]`,
  `Project.worktree_pool_settings{enabled,min_idle,max_idle}`,
  `Project.plan_queue_settings{enabled,default_model,fix_findings}`, `Worktree.group_id`,
  `Worktree.archived_at`, worktree `labels[].added_at`. New in the port (slice 06 review fix, not in
  the old fork): `Worktree.pr_autolink_ignored_number` (PR number the user unlinked; auto-link skips it).
  New with orchestrators (not in the old fork): `Project.orchestrator` (bool) and
  `Worktree.orchestrator_id` (project id of the orchestrator that started the worktree).
- `<data>/orchestrators/<id>/work.json` (new with orchestrators):
  `{version:1,items:[{name,project,state,worktreeId?,sessionId?,prUrl?}]}`. Removed with the orchestrator.
- `jean.json`: `scripts.claim`.
- `<data>/worktree_pool.json`:
  `{entries:[{id,project_id,project_path,name,path,branch,base_branch,created_at,setup_script,setup_output,setup_success,busy}]}`.
- `preferences.json`: `mark_definitions[{name,color,icon|null,tracked}]`, `marks_migrated`,
  `archive_retention_days` (default 7, 0 = never), `close_confirm_bypass_modifier`
  (`"none"|"shift"|"alt"|"ctrl"`).
- Session `metadata.json`: `labels[{name,color,pinned?,added_at?}]` (`added_at` in milliseconds), legacy `label`.
- `sessions/index/*.json` entries: `label_names` (lower-case names, optional).
- `ui-state.json`: `project_canvas_settings.*.pinned_labels` (already in upstream).
- localStorage client view state: `collapsed_worktree_group_keys`.

## Dropped on purpose

- Persisted keys that upstream removed with their features (they can disappear from the data files;
  this is expected): `preferences.json` `agents_enabled`, `sidebar_hover_open_enabled`; `ui-state.json`
  `agent_updates_seen_at`, `browser_bottom_panel_height`, `browser_bottom_panel_open`,
  `browser_modal_dock_mode`, `browser_modal_dock_height`, `browser_modal_dock_width`,
  `browser_side_pane_open`, `browser_side_pane_width`, `modal_terminal_dock_mode`,
  `modal_terminal_dock_height`, `modal_terminal_dock_pinned`, `modal_terminal_dock_width`.
- Project Coordinator / Agents / memory / journal / schedules / task list: removed upstream in `36283f43`.
- Fork frontend for grouped `request_secret` cards: upstream fixed it in its own way (only the tool
  text is ported).
- Fork Windows MCP stdio Tokio fix (`f351aa65`): Go has no such runtime.

## Windows test notes

- Clean upstream v1.1.6 on Windows: 92 Go tests fail. Upstream CI runs Go tests on Linux only; the
  failures come from Unix-only golden files, Unix socket paths and shells.
- Frontend `bun run typecheck` and `vitest` are green on clean upstream on Windows.
- Do not run `go test` directly on Windows: upstream tests write into the real home folder
  (`~/.claude.json`, `~/.codex`, `~/.cursor`, `~/.gemini`, `~/.grok`, `~/.pi/agent/models.json`).
  Use the gate script `bun C:/Users/user/.claude/plans/go-port/gotest-gate.mjs <pkgs>`. It runs
  `go test -json` with a temp home and app-data folder, and fails only on tests that are not in the
  92-test Windows baseline (`baseline.txt` next to the script) or on a package build error.
- Do not regenerate preferences golden files on Windows; edit them by hand.

## Cutover

Steps to switch the installed Jean on Windows from the old fork (Rust/Tauri, Jean 1.0) to this Go port.
Slice 37 checked them on 2026-12-18 without installing anything.

1. **Check result.**
   - `bun run build` and the prod desktop build both pass. The build makes
     `build/windows-amd64/Jean.exe` (42.7 MB), the installer `jean-setup-1.1.6-amd64.exe` (11.1 MB) and
     `install.ps1`. MyGo got NSIS by itself.
   - Round trip on a copy of the real data dir (`projects.json`, `preferences.json`, `ui-state.json`,
     `worktree_pool.json`, session index, 30 session `metadata.json`). The headless server ran isolated:
     `JEAN_DATA_DIR` = the copy, `USERPROFILE`/`HOME`/`APPDATA`/`LOCALAPPDATA` = a temp home, `PATH` =
     `C:\Windows\System32` only. Load + save of preferences, projects (`update_worktree_labels`), a marked
     session (`update_session_state`) and UI state passed. **No fork key was lost** in projects,
     preferences, session index or session metadata.
   - Keys that went away are all upstream removals: `agents_enabled`, `sidebar_hover_open_enabled`,
     the browser/terminal dock keys in `ui-state.json`, and `browser_modal_height`,
     `browser_modal_width`, `modal_terminal_height`, `modal_terminal_pinned`, `modal_terminal_width`.
   - The copy's `worktree_pool.json` came back empty. This is expected: the copy had the pool turned off,
     and a pool that is off retires its idle entries (same as the fork). The fork pool format round trip is
     covered by `TestWorktreePoolForkFormatRoundTrip` (green).
   - The real data dir was protected by `JEAN_DATA_DIR` and the isolated env. File times were not used as
     proof: the installed Jean rewrites `projects.json` all the time.
2. **Back up.** Close Jean. Copy the data dir to a dated folder:
   `Copy-Item -Recurse "$env:APPDATA\com.jean.desktop" "$env:USERPROFILE\jean-backup-<date>\com.jean.desktop"`.
   Also back up the CLI configs that hold the `jean` MCP entry: `~/.claude.json`, `~/.codex/config.toml`,
   `~/.cursor/mcp.json`, `~/.gemini/config/mcp_config.json`, `~/.grok/config.toml`, `~/.kimi-code/mcp.json`,
   `~/.config/opencode/opencode.json`, `~/.config/muse/settings.json`, `%APPDATA%\devin\mcp_config.json`.
3. **Optional side-by-side trial.** Build with a separate data dir to try the port before the switch:
   `MYGO_LDFLAGS='-X github.com/coollabsio/jean/internal/jeanmcp.BuildMode=prod -X github.com/coollabsio/jean/internal/core.DataDirName=com.jean.desktop.go' go tool mygo build`.
   It uses `%APPDATA%\com.jean.desktop.go` (empty at first). It still writes the `jean` MCP entry
   into the CLI configs, so back them up first (step 2).
4. **Install.** Build with
   `MYGO_LDFLAGS='-X github.com/coollabsio/jean/internal/jeanmcp.BuildMode=prod' go tool mygo build`, then
   run `build/windows-amd64/jean-setup-1.1.6-amd64.exe`. It installs per user in
   `%LOCALAPPDATA%\Programs\Jean` and removes Jean 1.0 first (NSIS silently; the MSI kind asks for UAC).
   Neither removes user data. Do not use `install.ps1`: it downloads from `coollabsio/jean` releases.
   The WebView2 runtime is required. The port uses the same data dir `%APPDATA%\com.jean.desktop`
   (identifier `com.jean.desktop`).
5. **Updates are off.** All update channels read upstream `coollabsio/jean` releases (`mygo.json`
   `updates.github`, `server-latest.json`), and upstream drops the fork keys on its next save (marks,
   groups, pool, plan queue, archive). So the fork turns self-update off: `serverupdate.SelfUpdate`
   is `false` (`internal/serverupdate/fork.go`). `updater_check` reports no update, `updater_install`
   and `apply_server_update` refuse, and `check_server_update` returns the reason. The menu check
   says "Updates are off in this fork build" (`SELF_UPDATE_ENABLED` in `src/lib/app-update.ts`,
   same value as the Go switch). Update by building the fork again. Keep the
   switch when you merge upstream changes into `internal/serverupdate` or `internal/desktop/contract.go`.
6. **MCP.** Prod builds write the MCP server name `jean` (dev builds write `jean-dev`). After the first
   start, check that the CLI configs from step 2 start the new `Jean.exe` with `--jean-mcp-stdio`.
7. **Rollback.** Close Jean. Uninstall it (Settings → Apps). Restore the data backup. Install the old fork
   build (Tauri installer). Restore the CLI config backups.
8. **Windows limits** (checked in the code):
   - Claude runs are detached and survive a Jean restart. Codex, PI, Kimi and Muse runs are attached: they
     do not survive, and a quit waits while one runs (`registry.HasNonsurvivableRunningSessions`).
   - Mid-turn steering is off for Claude and PI (`useHost` in `internal/chat/claude/args.go`,
     `hostSupported` in `internal/chat/pi`): a prompt sent during a run is queued and runs after it.
   - Terminals use ConPTY (`internal/terminal/pty_windows.go`).
   - 92 Go tests fail on Windows on clean upstream (baseline); upstream CI runs Go tests on Linux only.
9. **Failed or missing slices:** none. Slices 01–36 (with 31a and 31b) each have a PR
   ([#38](https://github.com/naxa1ka/jean/pull/38) … [#74](https://github.com/naxa1ka/jean/pull/74)).

## Notes

- 2026-12-18 slice 02: `projects.UpdateProjectsData` is the only safe read-modify-write of projects.json;
  new writers must use it. `jean.json` panes now keep unknown `scripts` keys.
- 2026-12-18 slice 03: fork-labeled sessions have only `labels` in metadata; upstream reads `label`, so no
  session mark shows until slice 28 (data is kept).
- 2026-12-18 slice 03: `preferences.Save` copies stored `mark_definitions`/`marks_migrated`; slice 30 must
  write them through its own locked path, not `Save`.
- 2026-12-18 slice 06: kept the frontend `PR_CREATED` regex (upstream prompt still prints it; harmless with the backend hook).
- 2026-12-18 slice 07: PR capsule ported to the sidebar only; upstream canvas already has a clickable PR chip.
- 2026-12-18 slice 13: `internal/planqueue` regexes use Go RE2, where `\d`/`\s` are ASCII (Rust: Unicode), so a
  gate line with non-ASCII spaces or digits does not parse. On Windows `filepath.IsAbs("/x")` is false, so a
  needs-file repo `/x` joins to the worktree (Rust `Path::join` jumps to the drive root). `moveInto` and
  `claimAtomic` retry a rename 5x/50 ms on sharing-violation/access-denied (Windows); `moveInto` removes its
  copy when the source delete fails, so a plan is never in two buckets.
- 2026-12-18 slice 15: upstream auto-naming replaces a `create_session` name on the first send
  (`SessionNamingCompleted` stays false), so the runner calls `rename_session` with the plan stem right after.
  Before the first send it also sets the worktree's `BranchNamingCompleted = true`, so the queue never renames
  the branch under a running plan. The flag stays set: the user's later first message in that worktree does not
  rename the branch either.
- 2026-12-18 slice 15: upstream `sendChatMessage` drains the session's message queue after every send, so a
  prompt queued in a plan session runs as a new turn right after the plan turn. For runs the runner started,
  queued prompts (not waiting for input, last run not provider-rejected) count as live, and after the send
  returns the outcome waits for two ended observations at least 5 s apart with the same run count (the drain
  pops the prompt before its run is registered). Adopted runs ignore queued prompts: the resume path never drains.
- 2026-12-18 slice 15: Windows restart recovery: Claude runs are detached (`proc.SpawnDetachedClaude`, output to
  the run log) and upstream `runStartupScan` → `RecoverIncompleteRunsFor` tails them again. A plan that was
  running when Jean quit is adopted (persisted run = resumable, or running once resumed; both orders of the
  first tick and the startup scan work) and then ends by the normal HEAD outcome.
- 2026-12-18 slice 15: a foreign live session blocks the queue when its execution mode is anything but `plan`
  (fork: only `build`/`yolo`; upstream also has `auto` and `supervised`). A session with no known mode does not block.
- 2026-12-18 slice 15: a model pin that upstream routes to another backend (`inferBackendFromModel`: `gpt-*`,
  `codex`, `cursor/`, `opencode/`, `pi/`, ...) fails the plan with `model <id> is not a Claude model`; the fork
  forced Claude. The send passes no MCP config (`DefaultMCPConfig` false, as the fork): Jean MCP still reaches the
  session through `turnMCPConfig`. On a failed claim upstream `CloseSession` creates a new empty session when no
  live tab is left in the worktree.
- 2026-12-18 slice 16: the default global prompt with the fork `## Jean Plan Queue` section (~1 000 chars) does not fit
  the upstream 14 000-char budget (13 990 before). The budget in `TestDefaultInstructionsHaveNoDuplicateRulesAndFitBudget`
  is now 15 500, and the section must stay under 1 100 bytes. Option for a human: move the section into a prompt part
  that Jean adds only when the project has the plan queue on.
- 2026-12-18 slice 16: upstream Jean MCP has no approval gate, so `set_plan_queue_enabled` (fork: `APPROVAL_TOOLS`) is
  only rate-limited. Its description ("Ask the user before you turn it on.") and the prompt tell the agent to ask
  first; the fork sentence "Needs user approval." is removed from the description.
- 2026-12-18 slice 16: known exposure kept from the fork design: `needs-file` accepts an absolute repo path, so a
  queued plan can test whether a file in another local git repo contains a text.
- 2026-12-18 slice 17: the Go-only "model X is not a Claude model" failure (slice 15) gets the phase reason prefix too
  (`findings triage: ` / `findings fix: `), as `set_session_model` failures do in the fork.
- 2026-12-18 slice 19: the plan queue settings are in their own Project Settings pane "Plan queue"
  (`PlanQueuePane`, id `plan-queue`), not in General as in the fork: upstream gives each background runner
  its own pane (Mr. Robot) and keeps `GeneralPane` small. Direct link: `openProjectSettings(projectId, 'plan-queue')`.
- 2026-12-18 slice 21: `create_worktree` takes the pool worktree in the background job (`cwJob.run`), after the
  name was chosen, so the pending row shows the final name at once. The pooled branch is renamed to the new
  name, but the folder keeps its pool name (folder and worktree name may differ, as after `rename_worktree`).
  The fill-state helper `poolRelease(poolKey)` from slice 20 is renamed `poolClearFill`; `poolRelease` now puts a
  taken entry back.
- 2026-12-18 slice 23: e2e runs as web access, so group specs must override `get_server_capabilities` with
  `worktreeGroupsCapabilities` (`e2e/fixtures/invoke-handlers.ts`). `list_projects` is now always a stateful mock.
- 2026-12-18 slice 24: `WorktreeItem.tsx` is not refactored. The fork moved its waiting/running logic into
  `src/lib/worktree-groups-activity.ts`; here only `WorktreeGroupHeader` uses that lib, and `WorktreeItem` keeps
  upstream's own logic. `MoveToGroupMenuItems` takes `ui: MenuPrimitives`, so one body serves the right-click and
  "⋯" worktree menus.
- 2026-12-18 slice 25: the sidebar drop resolver gets `fullOrderedIds` from the sort-mode order of the
  ungrouped list (pending rows left out), as upstream and the fork do. In manual sort this is the persisted
  order; in other sort modes the drop switches to manual sort with the order the user sees. ESLint ignores
  `e2e/`, so the drag spec is checked by Prettier only. The fork's e2e opened the sidebar via a "Workspace"
  tab that upstream has no more; the spec uses `openSidebar` and has one more row-to-row step.
- 2026-12-18 slice 26: canvas grouping rule. User groups show on the canvas only when the canvas lists one project
  (`!isMultiProject`, so never with "By server"), the project has groups, `useWorktreeGroupsSupported` is true and the
  tab is not `auto_fix`; every other case is the upstream code path. Grouped order: pending rows, base session, groups
  by `order` (empty groups too on `all`), then Ungrouped; group headers replace the state headers and rows are
  state-sorted inside each group. The drag/keyboard key is `<group id | 'ungrouped' | 'top'>\u0000<row state>`.
  On an "All servers" canvas with copies on several servers user groups do not show (the sidebar still shows them);
  choose "This server" to see them. The header status comes from the member rows' states (same signal as each row),
  not from a second chat-store subscription with `getWorktreeGroupActivity`.
- 2026-12-18 28: the legacy `label` arg of `update_session_state` is validated like `labels` (hex color,
  1–64 chars); `TestUpdateSessionStateNullRules` now uses `#ef4444`. Session mark `added_at` is in
  milliseconds (upstream timestamps are seconds). The methods goldens also changed in
  `session_index_entry.label_names`: it is built from the wire session's `labels`, so a legacy-only label
  now shows in it.
- 2026-12-18 30: preferences writes are serialized by `writeMu`; `Load`/`Read` stay lock-free (avoids a
  prefs↔projects lock cycle through the Sentry before-save hook).
- 2026-12-18 30: the migration does not seed the mark list: slice 03 already makes
  `DefaultMarkDefinitions()` the default for a missing `mark_definitions` key (goldens unchanged). A
  stored empty list stays empty, as in the fork.
- 2026-12-18 31b: the canvas reads one mark list per server (`useMarkDefinitionsByServer`); the fork read
  only `project.serverId`.
- 2026-12-18 36: `useWorktreeMenuActions.test.tsx` failed since slice 24 (worktree groups: no
  `QueryClientProvider`, no group hook mocks); slice 36 adds both so the `src/components/projects/` gate is green.
  `useWorktreeMarkPicker.open(worktree, serverId?)` takes the canvas row's server (fork: one server per canvas).
- 2026-12-18 37: `ui-state.json` also loses `browser_modal_height`, `browser_modal_width`, `modal_terminal_height`,
  `modal_terminal_pinned` and `modal_terminal_width`: upstream v1.1.6 removed them (not fork keys).
- 2026-12-18 37: open risk: `mygo.json` `updates.github` is `coollabsio/jean`, so the in-app update and
  `install.ps1` install upstream Jean, which drops the fork keys on save. A human must decide: point updates at
  `naxa1ka/jean` (with its own signing key) or turn updates off in fork builds.
- 2026-12-30 sync with upstream `69abaeb5` (35 commits after the v1.1.7 bump, not released). The canvas groups use
  upstream's `getRowState`, so the Mr. Robot step also decides the row state in user groups. The prompt budget is
  16 000 chars (upstream 14 500 + the plan queue section). Jean MCP has 58 tools (upstream 54 + 4), 29 rate-limited.
- 2026-12-30 open risk: upstream now stops a session from running work through Jean MCP in a higher mode than its
  own (`internal/mcpserver/permissions.go`). The fork's plan queue tools have no such check, and queued plans run in
  `yolo`: a `plan` session can queue a plan and turn the queue on.
