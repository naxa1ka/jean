import { useQuery } from '@tanstack/react-query'
import { hasBackendTransport } from '@/lib/environment'
import { invoke } from '@/lib/transport'
import type { OrchestratorWork } from '@/types/orchestrator-work'

/** Prefix of every orchestrator work query (`applyCacheInvalidationKeys`). */
export const orchestratorWorkKey = ['orchestrator-work'] as const

/**
 * Work items and worktrees of an orchestrator. The sidebar row and the work
 * panel share this query. It refetches only on a cache invalidation.
 */
export function useOrchestratorWork(projectId: string) {
  return useQuery({
    queryKey: [...orchestratorWorkKey, projectId],
    queryFn: () =>
      invoke<OrchestratorWork>('get_orchestrator_work', { projectId }),
    enabled: hasBackendTransport(),
    staleTime: 1000 * 60 * 5,
  })
}
