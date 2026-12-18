import {
  Archive,
  Bookmark,
  Code,
  FolderOpen,
  GitBranchPlus,
  ListOrdered,
  Play,
  Terminal,
  Trash2,
} from '@/components/icons/reicon'
import { getEditorLabel, getTerminalLabel } from '@/types/preferences'
import {
  canOpenInEditor,
  canOpenInFinder,
  canOpenInTerminal,
} from '@/lib/environment'
import { getFileManagerName } from '@/lib/platform'
import type { MenuPrimitives } from './menu-primitives'
import { MoveToGroupMenuItems } from './MoveToGroupMenuItems'
import type { useWorktreeMenuActions } from './useWorktreeMenuActions'

interface WorktreeMenuItemsProps {
  ui: MenuPrimitives
  actions: ReturnType<typeof useWorktreeMenuActions>
  serverId?: string
  /** Opens the worktree mark picker. Omit to hide "Marks…". */
  onSetMarks?: () => void
}

/** Sidebar worktree actions, shared by the right-click and "⋯" menus. */
export function WorktreeMenuItems({
  ui,
  actions,
  serverId,
  onSetMarks,
}: WorktreeMenuItemsProps) {
  const {
    setShowDeleteConfirm,
    handleArchive,
    isBase,
    canNewWorktreeFromBranch,
    runScripts,
    preferences,
    planQueueEnabled,
    handleOpenPlanQueue,
    groups,
    canMoveToGroup,
    currentGroupId,
    handleMoveToGroup,
    handleMoveToNewGroup,
    handleRun,
    handleRunCommand,
    handleNewWorktreeFromBranch,
    handleOpenInFinder,
    handleOpenInTerminal,
    handleOpenInEditor,
  } = actions

  return (
    <>
      {canNewWorktreeFromBranch && (
        <ui.Item onClick={handleNewWorktreeFromBranch}>
          <GitBranchPlus className="mr-2 h-4 w-4" />
          New Worktree from Branch
        </ui.Item>
      )}
      {runScripts.length === 1 && (
        <ui.Item onClick={handleRun}>
          <Play className="mr-2 h-4 w-4" />
          Run
        </ui.Item>
      )}
      {runScripts.length > 1 && (
        <ui.Sub>
          <ui.SubTrigger>
            <Play className="mr-2 h-4 w-4" />
            Run
          </ui.SubTrigger>
          <ui.SubContent>
            {runScripts.map(cmd => (
              <ui.Item
                key={cmd}
                onSelect={() => handleRunCommand(cmd)}
                className="font-mono text-xs"
              >
                {cmd}
              </ui.Item>
            ))}
          </ui.SubContent>
        </ui.Sub>
      )}
      {planQueueEnabled && (
        <ui.Item onClick={handleOpenPlanQueue}>
          <ListOrdered className="mr-2 h-4 w-4" />
          Plan queue…
        </ui.Item>
      )}
      {onSetMarks && (
        <ui.Item onClick={onSetMarks}>
          <Bookmark className="mr-2 h-4 w-4" />
          Marks…
        </ui.Item>
      )}
      {canMoveToGroup && (
        <MoveToGroupMenuItems
          ui={ui}
          groups={groups}
          currentGroupId={currentGroupId}
          onMove={handleMoveToGroup}
          onMoveToNewGroup={() => void handleMoveToNewGroup()}
        />
      )}

      {(canOpenInEditor() ||
        canOpenInTerminal() ||
        canOpenInFinder(serverId)) && <ui.Separator />}

      {canOpenInEditor() && (
        <ui.Item onClick={handleOpenInEditor}>
          <Code className="mr-2 h-4 w-4" />
          Open in {getEditorLabel(preferences?.editor)}
        </ui.Item>
      )}

      {canOpenInFinder(serverId) && (
        <ui.Item onClick={handleOpenInFinder}>
          <FolderOpen className="mr-2 h-4 w-4" />
          Open in {getFileManagerName()}
        </ui.Item>
      )}

      {canOpenInTerminal() && (
        <ui.Item onClick={handleOpenInTerminal}>
          <Terminal className="mr-2 h-4 w-4" />
          Open in {getTerminalLabel(preferences?.terminal)}
        </ui.Item>
      )}

      {!isBase && (
        <>
          <ui.Separator />
          <ui.Item onClick={handleArchive}>
            <Archive className="mr-2 h-4 w-4" />
            Archive Worktree
          </ui.Item>
          <ui.Item onClick={() => setShowDeleteConfirm(true)}>
            <Trash2 className="mr-2 h-4 w-4 text-destructive" />
            Delete Worktree
          </ui.Item>
        </>
      )}
    </>
  )
}
