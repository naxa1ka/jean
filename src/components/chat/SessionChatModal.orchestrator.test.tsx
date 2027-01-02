import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@/test/test-utils'
import { SessionChatModal } from './SessionChatModal'
import type { Project, Worktree } from '@/types/projects'

vi.mock('@/lib/transport', async importOriginal => ({
  ...(await importOriginal<object>()),
  invoke: vi.fn().mockResolvedValue(null),
  listen: vi.fn().mockResolvedValue(() => undefined),
}))
vi.mock('./ChatWindow', () => ({ ChatWindow: () => null }))

const worktree = {
  id: 'wt-1',
  project_id: 'p1',
  name: 'base-worktree',
  path: '/p1',
  branch: 'base-branch',
  session_type: 'base',
} as Worktree

function renderHeader(overrides: Partial<Project>) {
  const project = { id: 'p1', name: 'Release lead', path: '/p1', ...overrides }
  render(
    <SessionChatModal
      worktreeId="wt-1"
      worktreePath="/p1"
      worktree={worktree}
      project={project as Project}
      isOpen
      onClose={vi.fn()}
      onRequestCloseWorktree={vi.fn()}
    />
  )
}

describe('SessionChatModal header', () => {
  it('shows only the name of an orchestrator', () => {
    renderHeader({ orchestrator: true })

    expect(screen.getByText('Release lead')).toBeInTheDocument()
    expect(screen.queryByText('Base Session')).not.toBeInTheDocument()
  })

  it('shows the project and the base session of a git project', () => {
    renderHeader({})

    expect(screen.getByText('Release lead')).toBeInTheDocument()
    expect(screen.getByText('Base Session')).toBeInTheDocument()
  })
})
