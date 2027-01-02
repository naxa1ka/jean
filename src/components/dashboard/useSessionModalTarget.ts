import { useCallback, useRef, useState } from 'react'

export interface SessionModalTarget {
  worktreeId: string
  worktreePath: string
}

/**
 * The worktree in the session modal of the canvas. The state is for rendering.
 * `cardMaySelect` also knows a modal that an earlier effect of the same commit
 * opened: a card must not take the selection from it, or the Magic menu acts on
 * another worktree. A child of an orchestrator has no card at all.
 */
export function useSessionModalTarget() {
  const [target, setTarget] = useState<SessionModalTarget | null>(null)
  const latest = useRef<SessionModalTarget | null>(null)

  const setSessionModalTarget = useCallback(
    (next: SessionModalTarget | null) => {
      latest.current = next
      setTarget(next)
    },
    []
  )
  const cardMaySelect = useCallback(
    (cardWorktreeId?: string) =>
      !latest.current || latest.current.worktreeId === cardWorktreeId,
    []
  )
  return { target, setSessionModalTarget, cardMaySelect }
}
