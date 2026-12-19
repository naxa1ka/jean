import { useState, useCallback } from 'react'
import { isBaseSession, type Worktree } from '@/types/projects'
import {
  useArchiveWorktree,
  useDeleteWorktree,
  useOpenWorktreeInFinder,
  useOpenWorktreeInTerminal,
  useOpenWorktreeInEditor,
  useProjects,
  useRunScripts,
} from '@/services/projects'
import { usePreferences } from '@/services/preferences'
import { useSessions } from '@/services/chat'
import { isSessionBusyForClose } from '@/lib/close-session-toast-action'
import { useChatStore } from '@/store/chat-store'
import { useTerminalStore } from '@/store/terminal-store'
import { useUIStore } from '@/store/ui-store'
import {
  canOpenInEditor,
  canOpenInFinder,
  canOpenInTerminal,
} from '@/lib/environment'
import {
  canCreateWorktreeFromBranch,
  useNewWorktreeFromBranch,
} from './useNewWorktreeFromBranch'

interface UseWorktreeMenuActionsProps {
  worktree: Worktree
  projectId: string
}

export function useWorktreeMenuActions({
  worktree,
  projectId,
}: UseWorktreeMenuActionsProps) {
  const [showDeleteConfirm, setShowDeleteConfirm] = useState(false)
  const [showArchiveConfirm, setShowArchiveConfirm] = useState(false)
  const deleteWorktree = useDeleteWorktree()
  const archiveWorktree = useArchiveWorktree()
  const openInFinder = useOpenWorktreeInFinder()
  const openInTerminal = useOpenWorktreeInTerminal()
  const openInEditor = useOpenWorktreeInEditor()
  const { data: runScripts = [] } = useRunScripts(worktree.path, worktree.id)
  const { data: preferences } = usePreferences()
  const { data: sessionsData } = useSessions(worktree.id, worktree.path)
  const isBase = isBaseSession(worktree)
  const newWorktreeFromBranch = useNewWorktreeFromBranch()
  const canNewWorktreeFromBranch = canCreateWorktreeFromBranch(worktree)
  const { data: projects } = useProjects()
  const project = projects?.find(p => p.id === projectId)
  const planQueueEnabled = Boolean(project?.plan_queue_settings?.enabled)

  // Mirrors WorktreeMenuItems: without any item the sidebar menus would
  // open empty (web access base session).
  const hasMenuItems =
    canNewWorktreeFromBranch ||
    runScripts.length > 0 ||
    planQueueEnabled ||
    canOpenInEditor() ||
    canOpenInTerminal() ||
    canOpenInFinder(worktree.serverId) ||
    !isBase

  const hasMessages = sessionsData?.sessions?.some(
    session => session.messages.length > 0
  )

  const handleRun = useCallback(() => {
    const first = runScripts[0]
    if (first) {
      useTerminalStore.getState().startRun(worktree.id, first)
      useUIStore.getState().setSessionChatModalOpen(true, worktree.id)
      useTerminalStore.getState().setModalTerminalOpen(worktree.id, true)
    }
  }, [runScripts, worktree.id])

  const handleRunCommand = useCallback(
    (cmd: string) => {
      useTerminalStore.getState().startRun(worktree.id, cmd)
      useUIStore.getState().setSessionChatModalOpen(true, worktree.id)
      useTerminalStore.getState().setModalTerminalOpen(worktree.id, true)
    },
    [worktree.id]
  )

  const handleOpenPlanQueue = useCallback(() => {
    useUIStore.getState().setPlanQueueTarget({
      id: worktree.id,
      path: worktree.path,
      project_id: worktree.project_id,
      name: worktree.name,
    })
  }, [worktree.id, worktree.path, worktree.project_id, worktree.name])

  const handleOpenTerminalPanel = useCallback(() => {
    useTerminalStore.getState().addTerminal(worktree.id)
  }, [worktree.id])

  const handleOpenInFinder = useCallback(() => {
    openInFinder.mutate({
      worktreePath: worktree.path,
      worktreeId: worktree.id,
    })
  }, [openInFinder, worktree.path, worktree.id])

  const handleOpenInTerminal = useCallback(() => {
    openInTerminal.mutate({
      worktreePath: worktree.path,
      worktreeId: worktree.id,
      terminal: preferences?.terminal,
    })
  }, [openInTerminal, worktree.path, worktree.id, preferences?.terminal])

  const handleOpenInEditor = useCallback(() => {
    openInEditor.mutate({
      worktreePath: worktree.path,
      worktreeId: worktree.id,
      editor: preferences?.editor,
    })
  }, [openInEditor, worktree.path, worktree.id, preferences?.editor])

  const handleNewWorktreeFromBranch = useCallback(
    () => newWorktreeFromBranch(worktree),
    [newWorktreeFromBranch, worktree]
  )

  // The base session is permanent: it never closes.
  const handleClose = useCallback(() => {
    if (isBase) return
    deleteWorktree.mutate({ worktreeId: worktree.id, projectId })
  }, [isBase, deleteWorktree, worktree.id, projectId])

  const archiveNow = useCallback(() => {
    setShowArchiveConfirm(false)
    archiveWorktree.mutate({ worktreeId: worktree.id, projectId })
  }, [archiveWorktree, worktree.id, projectId])

  // Undo restores the record, not a stopped run: ask first when busy.
  const handleArchive = useCallback(() => {
    if (isBase) return
    const sessionIds = sessionsData?.sessions?.map(s => s.id) ?? []
    if (isWorktreeBusyForArchive(worktree.id, sessionIds)) {
      setShowArchiveConfirm(true)
      return
    }
    archiveNow()
  }, [isBase, sessionsData?.sessions, worktree.id, archiveNow])

  const handleDelete = useCallback(
    (skipTeardown = false) => {
      deleteWorktree.mutate({
        worktreeId: worktree.id,
        projectId,
        skipTeardown,
      })
      setShowDeleteConfirm(false)
    },
    [deleteWorktree, worktree.id, projectId]
  )

  return {
    // State
    worktree,
    showDeleteConfirm,
    setShowDeleteConfirm,
    showArchiveConfirm,
    setShowArchiveConfirm,
    isBase,
    canNewWorktreeFromBranch,
    hasMenuItems,
    hasMessages,
    planQueueEnabled,
    runScripts,
    preferences,

    // Handlers
    handleRun,
    handleRunCommand,
    handleNewWorktreeFromBranch,
    handleOpenPlanQueue,
    handleOpenTerminalPanel,
    handleOpenInFinder,
    handleOpenInTerminal,
    handleOpenInEditor,
    handleClose,
    handleArchive,
    handleConfirmArchive: archiveNow,
    handleDelete,
  }
}

/**
 * Archive stops the worktree's agent runs. A sending session, or one that
 * waits for an answer, makes the archive ask first.
 */
export function isWorktreeBusyForArchive(
  worktreeId: string,
  sessionIds: readonly string[]
): boolean {
  return (
    useChatStore.getState().isWorktreeRunning(worktreeId) ||
    sessionIds.some(isSessionBusyForClose)
  )
}
