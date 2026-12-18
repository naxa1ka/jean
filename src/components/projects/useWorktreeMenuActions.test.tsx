import { beforeEach, describe, expect, it, vi } from 'vitest'
import { act, renderHook } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { useUIStore } from '@/store/ui-store'
import type { Project, Worktree } from '@/types/projects'
import type * as EnvironmentModule from '@/lib/environment'
import { useWorktreeMenuActions } from './useWorktreeMenuActions'

const mocks = vi.hoisted(() => ({
  projects: [] as Partial<Project>[],
}))

const mutation = { mutate: vi.fn() }

vi.mock('@/services/projects', () => ({
  useArchiveWorktree: () => mutation,
  useDeleteWorktree: () => mutation,
  useOpenWorktreeInFinder: () => mutation,
  useOpenWorktreeInTerminal: () => mutation,
  useOpenWorktreeInEditor: () => mutation,
  useRunScripts: () => ({ data: [] }),
  useProjects: () => ({ data: mocks.projects }),
  useMoveWorktreeToGroup: () => mutation,
  useCreateWorktreeGroup: () => mutation,
  projectsQueryKeys: { worktrees: (id: string) => ['worktrees', id] },
}))

const wrapper = ({ children }: { children: ReactNode }) => (
  <QueryClientProvider client={new QueryClient()}>
    {children}
  </QueryClientProvider>
)

vi.mock('@/services/preferences', () => ({
  usePreferences: () => ({ data: undefined }),
}))

vi.mock('@/services/chat', () => ({
  useSessions: () => ({ data: undefined }),
}))

vi.mock('./useNewWorktreeFromBranch', () => ({
  canCreateWorktreeFromBranch: () => false,
  useNewWorktreeFromBranch: () => vi.fn(),
}))

vi.mock('@/lib/environment', async importOriginal => ({
  ...(await importOriginal<typeof EnvironmentModule>()),
  canOpenInEditor: () => false,
  canOpenInTerminal: () => false,
  canOpenInFinder: () => false,
}))

// Base session: no Archive/Delete items, so the queue item alone decides hasMenuItems.
const worktree = {
  id: 'wt-1',
  name: 'feature',
  path: '/tmp/project/feature',
  branch: 'main',
  base_branch: 'main',
  project_id: 'project-1',
  created_at: 0,
  order: 0,
  session_type: 'base',
} as Worktree

function setQueueEnabled(enabled: boolean) {
  mocks.projects = [
    {
      id: 'project-1',
      plan_queue_settings: { enabled },
    } as Partial<Project>,
  ]
}

describe('useWorktreeMenuActions plan queue entry', () => {
  beforeEach(() => {
    useUIStore.setState({ planQueueTarget: null })
  })

  it('hides the entry when the project has the queue off', () => {
    setQueueEnabled(false)
    const { result } = renderHook(
      () => useWorktreeMenuActions({ worktree, projectId: 'project-1' }),
      { wrapper }
    )
    expect(result.current.planQueueEnabled).toBe(false)
    expect(result.current.hasMenuItems).toBe(false)
  })

  it('shows the entry and opens the dialog for this worktree', () => {
    setQueueEnabled(true)
    const { result } = renderHook(
      () => useWorktreeMenuActions({ worktree, projectId: 'project-1' }),
      { wrapper }
    )
    expect(result.current.planQueueEnabled).toBe(true)
    expect(result.current.hasMenuItems).toBe(true)

    act(() => result.current.handleOpenPlanQueue())

    expect(useUIStore.getState().planQueueTarget).toEqual({
      id: 'wt-1',
      path: '/tmp/project/feature',
      project_id: 'project-1',
      name: 'feature',
    })
  })
})
