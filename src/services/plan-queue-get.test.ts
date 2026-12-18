import { describe, expect, it, vi } from 'vitest'
import type { PlanQueue } from '@/types/plan-queue'
import { getPlanQueue } from './plan-queue'

const invokeMock = vi.hoisted(() => vi.fn())

vi.mock('@/lib/transport', () => ({
  invoke: invokeMock,
  invokeForServer: vi.fn(),
}))

const queue: PlanQueue = {
  paused: false,
  blocked: [],
  pending: [{ name: '003-c.md', title: 'c' }],
  running: [{ name: '002-b.md', title: 'b', sessionId: 's-run' }],
  done: [
    { name: '001-a.md', title: 'a', sessionId: 's-done' },
    { name: '000-z.md', title: 'z' },
  ],
  failed: [{ name: '004-d.md', title: 'd', reason: '', sessionId: 's-fail' }],
  skipped: [],
  orphans: [],
}

describe('getPlanQueue', () => {
  it('scopes session ids like a remote worktree id', async () => {
    invokeMock.mockResolvedValueOnce(queue)
    const result = await getPlanQueue('remote:wt-1')
    expect(invokeMock).toHaveBeenCalledWith('get_plan_queue', {
      worktreeId: 'remote:wt-1',
    })
    expect(result.running[0]?.sessionId).toBe('remote:s-run')
    expect(result.done.map(plan => plan.sessionId)).toEqual([
      'remote:s-done',
      undefined,
    ])
    expect(result.failed[0]?.sessionId).toBe('remote:s-fail')
    expect(result.pending).toBe(queue.pending)
  })

  it('keeps local session ids raw', async () => {
    invokeMock.mockResolvedValueOnce(queue)
    expect(await getPlanQueue('wt-1')).toBe(queue)
  })

  it('keeps session ids raw for a local-scoped worktree id', async () => {
    invokeMock.mockResolvedValueOnce(queue)
    const result = await getPlanQueue('local:wt-1')
    expect(result.running[0]?.sessionId).toBe('s-run')
  })
})
