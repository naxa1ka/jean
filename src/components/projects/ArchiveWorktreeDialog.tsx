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

interface ArchiveWorktreeDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  onConfirm: () => void
  branchName?: string
}

/** Asks before archiving a worktree whose agent is running or waiting. */
export function ArchiveWorktreeDialog({
  open,
  onOpenChange,
  onConfirm,
  branchName,
}: ArchiveWorktreeDialogProps) {
  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Archive a busy worktree?</AlertDialogTitle>
          <AlertDialogDescription>
            A session in{' '}
            {branchName ? (
              <span className="font-medium text-foreground">{branchName}</span>
            ) : (
              'this worktree'
            )}{' '}
            is running or waits for your answer. Archiving stops it. Undo
            restores the worktree, not the stopped run.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction onClick={onConfirm}>Archive</AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}
