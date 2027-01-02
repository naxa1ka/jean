import { useMemo } from 'react'
import { useCanvasStoreState } from '@/components/chat/hooks/useCanvasStoreState'
import {
  buildWorkView,
  workSources,
} from '@/components/chat/orchestrator-work-view'
import { createSessionCardDataCache } from '@/components/chat/session-card-utils'
import { StatusIndicator } from '@/components/ui/status-indicator'
import { useOrchestratorWork } from '@/services/orchestrator-work'

/**
 * Done/total and a "needs you" mark of one orchestrator row. A leaf, because
 * it follows the live chat state: the list itself must not render for it.
 */
export function OrchestratorWorkMark({ projectId }: { projectId: string }) {
  const { data: work } = useOrchestratorWork(projectId)
  const storeState = useCanvasStoreState()
  const cache = useMemo(() => createSessionCardDataCache(), [])
  const sources = useMemo(
    () => (work ? workSources({ projectId, work }) : []),
    [projectId, work]
  )
  const { done, total, needsUser } = useMemo(
    () =>
      buildWorkView(
        work?.items ?? [],
        sources,
        session => cache(session, storeState).status
      ),
    [work, sources, cache, storeState]
  )
  if (total === 0 && needsUser.length === 0) return null
  return (
    <span className="ml-auto flex shrink-0 items-center gap-1.5 pl-2 text-xs text-muted-foreground tabular-nums">
      {needsUser.length > 0 && (
        <StatusIndicator
          status="waiting"
          shape="diamond"
          label="Needs you"
          className="h-2 w-2"
        />
      )}
      {total > 0 && (
        <span aria-label={`${done} of ${total} done`}>
          {done}/{total}
        </span>
      )}
    </span>
  )
}
