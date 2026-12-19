import type { ExternalToast } from 'sonner'
import { toastActionLabel } from '@/lib/toast-action-label'

type ShowToast = (message: string, options: ExternalToast) => void

/** True when a git push/pull error says the merge stopped with conflicts. */
export function isMergeConflictError(error: unknown): boolean {
  return String(error).includes('Merge conflicts in:')
}

/**
 * A PR-aware push merges the remote branch first and can leave the worktree
 * in a conflicted merge. When `error` is such a conflict, shows a sticky
 * warning with a "Resolve Conflicts" action and returns true. The caller
 * should then refresh git status. Returns false for any other error.
 *
 * Without `onMergeConflict` the action runs the `resolve-conflicts` magic
 * command.
 */
export function showPushConflictToast(
  error: unknown,
  show: ShowToast,
  onMergeConflict?: () => void,
  message = 'Push resulted in merge conflicts'
): boolean {
  if (!isMergeConflictError(error)) return false
  show(message, {
    duration: Infinity,
    action: {
      label: toastActionLabel('Resolve Conflicts'),
      onClick: () => {
        if (onMergeConflict) {
          onMergeConflict()
          return
        }
        window.dispatchEvent(
          new CustomEvent('magic-command', {
            detail: { command: 'resolve-conflicts' },
          })
        )
      },
    },
  })
  return true
}
