import { describe, expect, it, vi } from 'vitest'
import userEvent from '@testing-library/user-event'
import { fireEvent, render, screen } from '@/test/test-utils'
import type { Worktree } from '@/types/projects'
import { WorktreeContextMenu } from './WorktreeContextMenu'
import type { useWorktreeMenuActions } from './useWorktreeMenuActions'

vi.mock('@/lib/environment', () => ({
  canOpenInEditor: () => false,
  canOpenInFinder: () => false,
  canOpenInTerminal: () => false,
}))

// Base worktree with no other items: Marks… alone decides whether a menu opens.
const actions = {
  worktree: { id: 'wt-1', name: 'feature' } as Worktree,
  hasMenuItems: false,
  isBase: true,
  runScripts: [],
  preferences: {},
  planQueueEnabled: false,
  canMoveToGroup: false,
  canNewWorktreeFromBranch: false,
} as unknown as ReturnType<typeof useWorktreeMenuActions>

function openMenu(onSetMarks?: () => void) {
  render(
    <WorktreeContextMenu actions={actions} onSetMarks={onSetMarks}>
      <div>row</div>
    </WorktreeContextMenu>
  )
  fireEvent.contextMenu(screen.getByText('row'))
}

describe('WorktreeContextMenu Marks…', () => {
  it('opens a menu with Marks… even without other items', async () => {
    const onSetMarks = vi.fn()
    openMenu(onSetMarks)

    await userEvent.click(await screen.findByText('Marks…'))
    expect(onSetMarks).toHaveBeenCalledTimes(1)
  })

  it('opens no menu without onSetMarks and other items', () => {
    openMenu()
    expect(screen.queryByText('Marks…')).not.toBeInTheDocument()
    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
  })
})
