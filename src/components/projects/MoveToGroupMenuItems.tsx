import { Check, Folder, FolderPlus } from '@/components/icons/reicon'
import type { WorktreeGroup } from '@/types/projects'
import type { MenuPrimitives } from './menu-primitives'

interface MoveToGroupMenuItemsProps {
  ui: MenuPrimitives
  groups: readonly WorktreeGroup[]
  /** The worktree's effective group (null = ungrouped) */
  currentGroupId: string | null
  onMove: (groupId: string | null) => void
  /** Omit to hide "New group…" (menus with no rename field nearby) */
  onMoveToNewGroup?: () => void
}

/** "Move to group ▸" submenu for the worktree menus. */
export function MoveToGroupMenuItems({
  ui,
  groups,
  currentGroupId,
  onMove,
  onMoveToNewGroup,
}: MoveToGroupMenuItemsProps) {
  const sortedGroups = [...groups].sort((a, b) => a.order - b.order)
  return (
    <ui.Sub>
      <ui.SubTrigger>
        <Folder className="mr-2 h-4 w-4" />
        Move to group
      </ui.SubTrigger>
      <ui.SubContent className="w-48">
        {sortedGroups.map(group => {
          const isCurrent = group.id === currentGroupId
          return (
            <ui.Item
              key={group.id}
              disabled={isCurrent}
              onSelect={() => onMove(group.id)}
            >
              {isCurrent ? (
                <Check className="mr-2 h-4 w-4" />
              ) : (
                <span className="mr-2 h-4 w-4" />
              )}
              <span className="truncate">{group.name}</span>
            </ui.Item>
          )
        })}
        {currentGroupId !== null && (
          <ui.Item onSelect={() => onMove(null)}>
            <span className="mr-2 h-4 w-4" />
            No group
          </ui.Item>
        )}
        {onMoveToNewGroup && (
          <>
            <ui.Separator />
            <ui.Item onSelect={onMoveToNewGroup}>
              <FolderPlus className="mr-2 h-4 w-4" />
              New group…
            </ui.Item>
          </>
        )}
      </ui.SubContent>
    </ui.Sub>
  )
}
