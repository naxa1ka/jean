import { beforeEach, describe, expect, it } from 'vitest'
import { useChatStore } from '@/store/chat-store'
import { isWorktreeBusyForArchive } from './useWorktreeMenuActions'

describe('isWorktreeBusyForArchive', () => {
  beforeEach(() => {
    useChatStore.setState({
      sendingSessionIds: {},
      waitingForInputSessionIds: {},
      sessionWorktreeMap: {},
    })
  })

  it('is false when no session of the worktree runs or waits', () => {
    useChatStore.setState({
      sendingSessionIds: { other: true },
      sessionWorktreeMap: { other: 'wt-2' },
    })
    expect(isWorktreeBusyForArchive('wt-1', ['s1'])).toBe(false)
  })

  it('is true while a session of the worktree is sending', () => {
    useChatStore.setState({
      sendingSessionIds: { s1: true },
      sessionWorktreeMap: { s1: 'wt-1' },
    })
    expect(isWorktreeBusyForArchive('wt-1', [])).toBe(true)
  })

  it('is true while a listed session waits for input', () => {
    useChatStore.setState({ waitingForInputSessionIds: { s1: true } })
    expect(isWorktreeBusyForArchive('wt-1', ['s1'])).toBe(true)
  })
})
