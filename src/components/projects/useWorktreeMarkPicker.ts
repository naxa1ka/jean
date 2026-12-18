import { useCallback, useMemo, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { invoke } from '@/lib/transport'
import { projectsQueryKeys } from '@/services/projects'
import { getWorktreeLabels, mergePinnedLabels } from '@/lib/worktree-labels'
import type { LabelData } from '@/types/chat'
import type { Worktree } from '@/types/projects'

interface UseWorktreeMarkPickerOptions {
  projectId: string
  /**
   * Project whose worktree list to refresh after a save. Default: `projectId`.
   * The canvas passes its row lookup (member worktrees of other projects).
   */
  projectIdFor?: (worktreeId: string) => string
  /** Server that owns the worktree; the picker shows this server's mark list. */
  serverId?: string
  /** Project pinned marks, merged into the marks the picker starts with. */
  pinnedLabels?: LabelData[]
}

/**
 * State and save logic of the worktree mark picker (`LabelModal` with
 * `target="worktree"`), shared by the canvas and the sidebar. The caller
 * renders the modal with `modalProps` and adds its own extras (pin toggle,
 * `extraLabels`).
 */
export function useWorktreeMarkPicker({
  projectId,
  projectIdFor,
  serverId,
  pinnedLabels,
}: UseWorktreeMarkPickerOptions) {
  const queryClient = useQueryClient()
  const [target, setTarget] = useState<{
    worktreeId: string
    serverId?: string
    currentLabels: LabelData[]
  } | null>(null)

  /** Opens the picker. `targetServerId` overrides the `serverId` option. */
  const open = useCallback(
    (worktree: Worktree, targetServerId: string | undefined = serverId) => {
      const labels = getWorktreeLabels(worktree)
      setTarget({
        worktreeId: worktree.id,
        serverId: targetServerId,
        currentLabels: pinnedLabels
          ? mergePinnedLabels(labels, pinnedLabels)
          : labels,
      })
    },
    [pinnedLabels, serverId]
  )

  const close = useCallback(() => setTarget(null), [])

  const updateCurrentLabels = useCallback(
    (update: (labels: LabelData[]) => LabelData[]) =>
      setTarget(current =>
        current
          ? { ...current, currentLabels: update(current.currentLabels) }
          : current
      ),
    []
  )

  const worktreeId = target?.worktreeId
  const apply = useCallback(
    async (labels: LabelData[]) => {
      if (!worktreeId) return
      try {
        await invoke('update_worktree_labels', { worktreeId, labels })
        updateCurrentLabels(() => labels)
        queryClient.invalidateQueries({
          queryKey: projectsQueryKeys.worktrees(
            projectIdFor ? projectIdFor(worktreeId) : projectId
          ),
        })
      } catch (error) {
        toast.error(`Failed to update marks: ${error}`)
      }
    },
    [worktreeId, updateCurrentLabels, queryClient, projectIdFor, projectId]
  )

  const targetServerId = target?.serverId
  const modalProps = useMemo(
    () => ({
      isOpen: target !== null,
      onClose: close,
      sessionId: null,
      currentLabels: target?.currentLabels ?? [],
      target: 'worktree' as const,
      serverId: targetServerId,
      onApplyLabels: apply,
    }),
    [target, close, targetServerId, apply]
  )

  return {
    open,
    isOpen: target !== null,
    /** Worktree being edited; use it as the modal `key`. */
    targetWorktreeId: worktreeId,
    /** Server of the worktree being edited (its mark list feeds the picker). */
    targetServerId,
    updateCurrentLabels,
    modalProps,
  }
}
