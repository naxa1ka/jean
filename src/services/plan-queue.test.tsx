import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import type { PlanQueueSummary } from '@/types/plan-queue'
import { usePlanQueueSummariesFor } from './plan-queue'

const invokeForServerMock = vi.hoisted(() => vi.fn())

vi.mock('@/lib/transport', () => ({
  invoke: vi.fn(),
  invokeForServer: invokeForServerMock,
}))

function summary(worktreeId: string): PlanQueueSummary {
  return {
    worktreeId,
    pending: 1,
    doneCount: 0,
    failedCount: 0,
    total: 1,
    paused: false,
    blocked: false,
    orphaned: false,
  }
}

describe('usePlanQueueSummariesFor', () => {
  it('asks each server for its project and scopes worktree ids like the project id', async () => {
    invokeForServerMock.mockImplementation(
      async (_server: string, _cmd: string, args: { projectId: string }) =>
        args.projectId === 'local-project'
          ? [summary('wt-a')]
          : [summary('wt-b')]
    )
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
    )

    const { result } = renderHook(
      () => usePlanQueueSummariesFor(['local-project', 'remote:p2']),
      { wrapper }
    )

    await waitFor(() => expect(result.current.size).toBe(2))
    expect(result.current.get('wt-a')?.worktreeId).toBe('wt-a')
    expect(result.current.get('remote:wt-b')?.worktreeId).toBe('remote:wt-b')
    expect(invokeForServerMock).toHaveBeenCalledWith(
      'remote',
      'get_plan_queue_summaries',
      { projectId: 'p2' }
    )
  })
})
