import type { ReactNode } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { listedWorktrees } from '@/lib/orchestrator-worktrees'
import { useProjectsStore } from '@/store/projects-store'
import type { Project, Worktree } from '@/types/projects'
import { projectsQueryKeys, useWorktreeEvents } from './projects'

const listeners = vi.hoisted(
  () => new Map<string, (event: { payload: unknown }) => void>()
)
vi.mock('@/lib/transport', () => ({
  invoke: () => Promise.resolve(null),
  listen: (name: string, handler: (event: { payload: unknown }) => void) => {
    listeners.set(name, handler)
    return Promise.resolve(() => listeners.delete(name))
  },
  useWsConnectionStatus: () => true,
}))
vi.mock('@/lib/environment', () => ({
  hasBackend: () => true,
  hasBackendTransport: () => true,
  isNativeApp: () => true,
}))

const local = { id: 'orc', name: 'Lead', orchestrator: true } as Project
const remote = { ...local, key: 'r1:orc' }

function setup() {
  const queryClient = new QueryClient()
  queryClient.setQueryData(projectsQueryKeys.list(), [local])
  queryClient.setQueryData(['multi-server', 'projects', 'r1:R'], [remote])
  renderHook(() => useWorktreeEvents(), {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
    ),
  })
  const emit = (name: string, payload: unknown) =>
    act(() => listeners.get(name)?.({ payload }))
  return { queryClient, emit }
}

describe('a worktree in creation', () => {
  beforeEach(() => {
    listeners.clear()
    useProjectsStore.setState({
      expandedProjectIds: new Set(),
      selectedWorktreeId: null,
    })
  })

  it.each([
    ['orc', true],
    ['r1:orc', true],
    ['gone', false],
    [undefined, false],
  ])('with orchestrator %s: hidden is %s', (orchestratorId, hidden) => {
    const { queryClient, emit } = setup()
    const expanded = () =>
      useProjectsStore.getState().expandedProjectIds.has('p1')

    emit('worktree:creating', {
      id: 'w1',
      projectId: 'p1',
      name: 'w1',
      path: '/w1',
      branch: 'w1',
      orchestratorId,
      autoOpenInJean: false,
    })
    const rows = queryClient.getQueryData<Worktree[]>(
      projectsQueryKeys.worktrees('p1')
    )
    expect(rows?.map(row => row.status)).toEqual(['pending'])
    expect(
      listedWorktrees(rows ?? [], [local, { ...remote, id: remote.key }])
    ).toHaveLength(hidden ? 0 : 1)
    expect(expanded()).toBe(!hidden)

    emit('worktree:created', {
      worktree: { ...rows?.[0], pr_url: 'https://x' },
      autoOpenInJean: false,
    })
    expect(expanded()).toBe(!hidden)
    expect(useProjectsStore.getState().selectedWorktreeId).toBeNull()
  })

  it('selects a child that the user opens on purpose', () => {
    const { emit } = setup()
    emit('worktree:created', {
      worktree: {
        id: 'w1',
        project_id: 'p1',
        path: '/w1',
        orchestrator_id: 'orc',
        pr_url: 'https://x',
      },
      autoOpenInJean: true,
    })
    expect(useProjectsStore.getState().selectedWorktreeId).toBe('w1')
  })
})
