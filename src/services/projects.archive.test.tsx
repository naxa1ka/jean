import type { ReactNode } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const invoke = vi.fn()
const listeners = new Map<string, (event: { payload: unknown }) => void>()
const toastSuccess = vi.fn()
const toastError = vi.fn()

vi.mock('@/lib/transport', () => ({
  invoke: (...args: unknown[]) => invoke(...args),
  listen: (name: string, handler: (event: { payload: unknown }) => void) => {
    listeners.set(name, handler)
    return Promise.resolve(() => listeners.delete(name))
  },
  useWsConnectionStatus: () => true,
}))

vi.mock('sonner', () => ({
  toast: {
    success: (...args: unknown[]) => toastSuccess(...args),
    error: (...args: unknown[]) => toastError(...args),
  },
}))

vi.mock('@/lib/environment', () => ({
  hasBackend: () => true,
  hasBackendTransport: () => true,
  isNativeApp: () => true,
}))

import type { Worktree } from '@/types/projects'
import { useChatStore } from '@/store/chat-store'
import {
  projectsQueryKeys,
  useArchiveWorktree,
  useWorktreeEvents,
} from './projects'

function makeWrapper(queryClient: QueryClient) {
  return function Wrapper({ children }: { children: ReactNode }) {
    return (
      <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
    )
  }
}

describe('archive worktree', () => {
  beforeEach(() => {
    invoke.mockReset().mockResolvedValue(null)
    toastSuccess.mockReset()
    toastError.mockReset()
    listeners.clear()
  })

  it('archives, then the toast Undo action restores the worktree', async () => {
    const { result } = renderHook(() => useArchiveWorktree(), {
      wrapper: makeWrapper(new QueryClient()),
    })

    await act(async () => {
      await result.current.mutateAsync({ worktreeId: 'wt', projectId: 'p1' })
    })

    expect(invoke).toHaveBeenCalledWith('archive_worktree', {
      worktreeId: 'wt',
    })
    expect(toastSuccess).toHaveBeenCalledWith(
      'Worktree archived',
      expect.anything()
    )

    const options = toastSuccess.mock.calls[0]?.[1] as {
      action: { onClick: () => void }
    }
    options.action.onClick()
    expect(invoke).toHaveBeenCalledWith('unarchive_worktree', {
      worktreeId: 'wt',
    })
  })

  it('shows an error toast when archive fails', async () => {
    invoke.mockRejectedValueOnce(new Error('boom'))
    const { result } = renderHook(() => useArchiveWorktree(), {
      wrapper: makeWrapper(new QueryClient()),
    })

    await act(async () => {
      await result.current
        .mutateAsync({ worktreeId: 'wt', projectId: 'p1' })
        .catch(() => undefined)
    })

    expect(toastError).toHaveBeenCalledWith('Failed to archive worktree', {
      description: 'boom',
    })
    expect(toastSuccess).not.toHaveBeenCalled()
  })

  it('worktree:archived drops the worktree from cache and clears it when active', async () => {
    const queryClient = new QueryClient()
    queryClient.setQueryData<Worktree[]>(projectsQueryKeys.worktrees('p1'), [
      { id: 'wt', project_id: 'p1' } as Worktree,
      { id: 'other', project_id: 'p1' } as Worktree,
    ])
    useChatStore.getState().setActiveWorktree('wt', '/tmp/wt')

    renderHook(() => useWorktreeEvents(), {
      wrapper: makeWrapper(queryClient),
    })
    await waitFor(() => expect(listeners.has('worktree:archived')).toBe(true))

    act(() => {
      listeners.get('worktree:archived')?.({
        payload: { id: 'wt', project_id: 'p1' },
      })
    })

    expect(
      queryClient
        .getQueryData<Worktree[]>(projectsQueryKeys.worktrees('p1'))
        ?.map(w => w.id)
    ).toEqual(['other'])
    expect(useChatStore.getState().activeWorktreeId).toBeNull()
  })
})
