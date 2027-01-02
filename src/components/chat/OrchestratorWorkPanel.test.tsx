import { beforeEach, describe, expect, it, vi } from 'vitest'
import userEvent from '@testing-library/user-event'
import { render, screen, within } from '@/test/test-utils'
import { useChatStore } from '@/store/chat-store'
import { useProjectsStore } from '@/store/projects-store'
import { useSubSessionStore } from '@/store/sub-session-store'
import type * as Environment from '@/lib/environment'
import type * as Platform from '@/lib/platform'
import type * as Transport from '@/lib/transport'
import {
  OrchestratorWorkPanel,
  OrchestratorWorkStrip,
} from './OrchestratorWorkPanel'

const { invoke, openExternal } = vi.hoisted(() => ({
  invoke: vi.fn(),
  openExternal: vi.fn().mockResolvedValue(undefined),
}))
vi.mock('@/lib/transport', async importOriginal => ({
  ...(await importOriginal<typeof Transport>()),
  invoke,
}))
vi.mock('@/lib/platform', async importOriginal => ({
  ...(await importOriginal<typeof Platform>()),
  openExternal,
}))
vi.mock('@/lib/environment', async importOriginal => ({
  ...(await importOriginal<typeof Environment>()),
  hasBackendTransport: () => true,
}))

const child = {
  id: 'child',
  name: 'Fix login',
  order: 0,
  created_at: 1,
  updated_at: 1,
  messages: [],
  message_count: 2,
  last_run_status: 'completed',
  waiting_for_input: true,
  waiting_for_input_type: 'question',
}
const worktree = {
  id: 'w1',
  name: 'login',
  path: '/w1',
  project_id: 'p1',
  orchestrator_id: 'orc',
}
let work: object

beforeEach(() => {
  work = {
    items: [
      {
        name: 'Docs',
        project: 'beta',
        state: 'done',
        prUrl: 'https://x.test/pull/1',
      },
    ],
    worktrees: [{ worktree, projectName: 'alpha', sessions: [child] }],
  }
  openExternal.mockClear()
  invoke.mockImplementation(async (command: string) => {
    if (command === 'get_orchestrator_work') return work
    if (command === 'get_sessions') {
      return { worktree_id: 'w1', sessions: [child], version: 2 }
    }
    return []
  })
  useSubSessionStore.setState({ hiddenWorkProjectIds: new Set() })
  useChatStore.setState({ activeSessionIds: {} })
})

const props = { projectId: 'orc', leadId: 'lead', worktreeId: 'home' }

describe('OrchestratorWorkPanel', () => {
  it('shows "needs you" first and opens the child and the PR', async () => {
    const user = userEvent.setup()
    render(<OrchestratorWorkPanel {...props} />)

    const sections = await screen.findAllByRole('region')
    expect(sections.map(s => s.getAttribute('aria-label'))).toEqual([
      'Needs you',
      'beta',
    ])
    expect(screen.getByText('1/1 done')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /^Docs/ })).toBeDisabled()

    await user.click(
      screen.getByRole('button', { name: 'Open the pull request of Docs' })
    )
    expect(openExternal).toHaveBeenCalledWith('https://x.test/pull/1')

    await user.click(screen.getByRole('button', { name: /Fix login/ }))
    expect(useProjectsStore.getState().selectedProjectId).toBe('p1')
    expect(useChatStore.getState().activeSessionIds.w1).toBe('child')
  })

  it('hides and shows again, per orchestrator', async () => {
    const user = userEvent.setup()
    render(<OrchestratorWorkPanel {...props} />)
    await user.click(await screen.findByRole('button', { name: 'Hide work' }))
    expect(screen.queryByText('Fix login')).not.toBeInTheDocument()
    expect([...useSubSessionStore.getState().hiddenWorkProjectIds]).toEqual([
      'orc',
    ])
    await user.click(screen.getByRole('button', { name: 'Show work' }))
    expect(screen.getByText('Fix login')).toBeInTheDocument()
  })

  it('is absent without work', async () => {
    work = { items: [], worktrees: [] }
    render(<OrchestratorWorkPanel {...props} />)
    await vi.waitFor(() =>
      expect(invoke).toHaveBeenCalledWith('get_orchestrator_work', {
        projectId: 'orc',
      })
    )
    expect(screen.queryByLabelText('Work')).not.toBeInTheDocument()
  })
})

describe('OrchestratorWorkStrip', () => {
  it('sums up the work and opens the list in a sheet', async () => {
    const user = userEvent.setup()
    render(<OrchestratorWorkStrip {...props} />)
    await user.click(
      await screen.findByRole('button', { name: /1 needs you · 1\/1 done/ })
    )
    const sheet = await screen.findByRole('dialog')
    await user.click(within(sheet).getByRole('button', { name: /Fix login/ }))
    expect(useChatStore.getState().activeSessionIds.w1).toBe('child')
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })
})
