import { afterEach, describe, expect, it, vi } from 'vitest'
import { render, screen } from '@/test/test-utils'
import { SessionChatModal } from './SessionChatModal'
import type { Project, Worktree } from '@/types/projects'

const env = vi.hoisted(() => ({ isMobile: false }))
vi.mock('@/hooks/use-mobile', () => ({ useIsMobile: () => env.isMobile }))
vi.mock('@/services/projects', async importOriginal => ({
  ...(await importOriginal<object>()),
  useProjects: () => ({
    data: [{ id: 'orc', name: 'Lead', orchestrator: true }],
  }),
}))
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

afterEach(() => {
  env.isMobile = false
})

function renderHeader(
  overrides: Partial<Project>,
  worktreeOverrides: Partial<Worktree> = {}
) {
  const project = { id: 'p1', name: 'Release lead', path: '/p1', ...overrides }
  render(
    <SessionChatModal
      worktreeId="wt-1"
      worktreePath="/p1"
      worktree={{ ...worktree, ...worktreeOverrides }}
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

  it.each([false, true])(
    'links a child chat back to its orchestrator (phone: %s)',
    async isMobile => {
      env.isMobile = isMobile
      renderHeader({}, { orchestrator_id: 'orc' })

      expect(
        await screen.findAllByRole('button', { name: 'Back to Lead' })
      ).toHaveLength(1)
    }
  )

  it('shows the project and the base session of a git project', () => {
    renderHeader({})

    expect(screen.getByText('Release lead')).toBeInTheDocument()
    expect(screen.getByText('Base Session')).toBeInTheDocument()
  })
})
