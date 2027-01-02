import { useEffect } from 'react'
import { act, renderHook } from '@testing-library/react'
import { beforeEach, describe, expect, it } from 'vitest'
import { useProjectsStore } from '@/store/projects-store'
import { useSessionModalTarget } from './useSessionModalTarget'

const child = { worktreeId: 'child', worktreePath: '/child' }

describe('useSessionModalTarget', () => {
  beforeEach(() => useProjectsStore.setState({ selectedWorktreeId: null }))

  it('keeps the restored child selected when a card would be selected in the same commit', () => {
    // The two effects of ProjectCanvasView: restore after a reload, then auto-select.
    const { result } = renderHook(() => {
      const modal = useSessionModalTarget()
      const { target, setSessionModalTarget, cardMaySelect } = modal
      useEffect(() => {
        useProjectsStore.getState().selectWorktree(child.worktreeId)
        setSessionModalTarget(child)
      }, [setSessionModalTarget])
      useEffect(() => {
        if (target || !cardMaySelect()) return
        useProjectsStore.getState().selectWorktree('base')
      }, [target, cardMaySelect])
      return modal
    })

    expect(result.current.target).toEqual(child)
    expect(useProjectsStore.getState().selectedWorktreeId).toBe('child')

    act(() => result.current.setSessionModalTarget(null))
    expect(useProjectsStore.getState().selectedWorktreeId).toBe('base')
  })

  it('lets only the card of the open worktree select', () => {
    const { result } = renderHook(() => useSessionModalTarget())
    expect(result.current.cardMaySelect('base')).toBe(true)
    act(() => result.current.setSessionModalTarget(child))
    expect(result.current.cardMaySelect('child')).toBe(true)
    expect(result.current.cardMaySelect('base')).toBe(false)
  })
})
