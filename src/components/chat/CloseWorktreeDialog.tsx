import { Kbd } from '@/components/ui/kbd'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Checkbox } from '@/components/ui/checkbox'
import { useState } from 'react'
import {
  UncommittedChangesStep,
  useWorktreeUncommittedChanges,
} from '@/components/projects/UncommittedChangesStep'
import type { Worktree } from '@/types/projects'
import { usePreferences } from '@/services/preferences'
import { LOCAL_SERVER_ID } from '@/types/server-resource'
import { closeConfirmBypassLabel } from '@/lib/confirm-bypass'
import { isNativeApp } from '@/lib/environment'
import { useIsMobile } from '@/hooks/use-mobile'

export type CloseConfirmMode = 'worktree' | 'session'

interface CloseWorktreeDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  onConfirm: (options: { closeSubSessions: boolean }) => void
  branchName?: string
  mode?: CloseConfirmMode
  /** Worktree mode: show the modifier + middle-click archive hint (sidebar rows only). */
  showArchiveHint?: boolean
  /** Worktree to delete. When it has uncommitted changes, a second step asks again. */
  worktree?: Worktree
  /** Finished sub-sessions of the session to delete, offered to delete too. */
  finishedSubSessionCount?: number
  /** Sessions the confirm deletes in session mode (bulk tab close). */
  sessionCount?: number
}

export function CloseWorktreeDialog({
  open,
  onOpenChange,
  onConfirm,
  branchName,
  mode = 'worktree',
  showArchiveHint = false,
  worktree,
  finishedSubSessionCount = 0,
  sessionCount = 1,
}: CloseWorktreeDialogProps) {
  if (!open) return null

  return (
    <CloseWorktreeDialogContent
      open={open}
      onOpenChange={onOpenChange}
      onConfirm={onConfirm}
      branchName={branchName}
      mode={mode}
      showArchiveHint={showArchiveHint}
      worktree={worktree}
      finishedSubSessionCount={finishedSubSessionCount}
      sessionCount={sessionCount}
    />
  )
}

function CloseWorktreeDialogContent({
  open,
  onOpenChange,
  onConfirm,
  branchName,
  mode = 'worktree',
  showArchiveHint = false,
  worktree,
  finishedSubSessionCount = 0,
  sessionCount = 1,
}: CloseWorktreeDialogProps) {
  const uncommitted = useWorktreeUncommittedChanges(
    mode === 'worktree' ? worktree : undefined
  )
  const [showUncommittedStep, setShowUncommittedStep] = useState(false)
  const isSession = mode === 'session'
  // Keyboard hint: native desktop only. Worktree delete never bypasses; the
  // modifier + middle-click archives the worktree instead.
  const { data: preferences } = usePreferences(LOCAL_SERVER_ID)
  const isMobile = useIsMobile()
  const bypassLabel = closeConfirmBypassLabel(
    preferences?.close_confirm_bypass_modifier
  )
  const showBypassHint = isNativeApp() && !isMobile && bypassLabel !== null
  const offersSubSessions = isSession && finishedSubSessionCount > 0
  const [closeSubSessions, setCloseSubSessions] = useState(true)
  const manySessions = isSession && sessionCount > 1
  const title = manySessions
    ? `Delete ${sessionCount} sessions?`
    : isSession
      ? 'Delete session?'
      : 'Delete worktree?'
  const description = isSession
    ? `This will delete ${manySessions ? `${sessionCount} sessions` : 'this session'}. Deleted sessions are removed from disk after 30 days.`
    : branchName
      ? `This will permanently delete the "${branchName}" worktree and all its sessions.`
      : 'This will permanently delete the worktree and all its sessions.'

  if (uncommitted && showUncommittedStep) {
    return (
      <AlertDialog open={open} onOpenChange={onOpenChange}>
        <AlertDialogContent>
          <UncommittedChangesStep
            branchName={branchName ?? worktree?.branch}
            changes={uncommitted}
            onConfirm={() => onConfirm({ closeSubSessions: false })}
          />
        </AlertDialogContent>
      </AlertDialog>
    )
  }

  // With uncommitted changes, the first confirm opens the second step.
  const confirm = () => {
    if (uncommitted) {
      setShowUncommittedStep(true)
      return
    }
    onConfirm({ closeSubSessions: offersSubSessions && closeSubSessions })
    onOpenChange(false)
  }

  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent
        onKeyDown={e => {
          if (e.key === 'Enter') {
            e.preventDefault()
            e.stopPropagation()
            confirm()
          }
        }}
      >
        <AlertDialogHeader>
          <AlertDialogTitle>{title}</AlertDialogTitle>
          <AlertDialogDescription>{description}</AlertDialogDescription>
          {showBypassHint && (isSession || showArchiveHint) && (
            <p className="text-xs text-muted-foreground">
              {isSession
                ? `Hold ${bypassLabel} while closing to skip this confirmation.`
                : `Hold ${bypassLabel} and middle-click to archive instead.`}
            </p>
          )}
        </AlertDialogHeader>
        {offersSubSessions && (
          <label className="flex items-center gap-2 text-sm text-muted-foreground">
            <Checkbox
              checked={closeSubSessions}
              onCheckedChange={checked => setCloseSubSessions(checked === true)}
            />
            {`Also close ${finishedSubSessionCount} finished sub-session${finishedSubSessionCount === 1 ? '' : 's'}`}
          </label>
        )}
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction
            autoFocus
            onClick={e => {
              e.preventDefault()
              confirm()
            }}
            variant="destructive"
          >
            Delete
            <Kbd className="ml-1.5">↵</Kbd>
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}
