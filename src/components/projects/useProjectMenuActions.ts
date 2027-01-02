import { useQueryClient } from '@tanstack/react-query'
import type { Project, Worktree } from '@/types/projects'
import {
  useCreateBaseSession,
  useMoveItem,
  useOpenProjectOnGitHub,
  useOpenProjectWorktreesFolder,
  useOpenWorktreeInEditor,
  useOpenWorktreeInFinder,
  useOpenWorktreeInTerminal,
  useProjects,
  useRemoveProject,
  projectsQueryKeys,
} from '@/services/projects'
import { usePreferences } from '@/services/preferences'
import { useProjectsStore } from '@/store/projects-store'
import { closeLeftSidebarOnMobile, useUIStore } from '@/store/ui-store'
import { blockingWorktrees } from '@/lib/orchestrator-worktrees'
import { requestImportExistingWorktree } from '@/lib/import-existing-worktree'
import { useWorktreeGroupsSupported } from '@/lib/worktree-groups-level'
import { useCreateWorktreeGroupAndRename } from './useCreateWorktreeGroupAndRename'

/** Sidebar project actions, computed once per row for both of its menus. */
export function useProjectMenuActions(project: Project) {
  const createBaseSession = useCreateBaseSession()
  const moveItem = useMoveItem()
  const removeProject = useRemoveProject()
  const openOnGitHub = useOpenProjectOnGitHub()
  const openInFinder = useOpenWorktreeInFinder()
  const openWorktreesFolder = useOpenProjectWorktreesFolder()
  const openInTerminal = useOpenWorktreeInTerminal()
  const openInEditor = useOpenWorktreeInEditor()
  const queryClient = useQueryClient()
  const worktreeGroupsSupported = useWorktreeGroupsSupported(project.serverId)
  const createWorktreeGroup = useCreateWorktreeGroupAndRename()
  const cachedWorktrees = queryClient.getQueryData<Worktree[]>(
    projectsQueryKeys.worktrees(project.id)
  )
  const { data: projects } = useProjects()
  // Prefer loaded worktrees: project.worktree_count can be stale. The
  // permanent base session does not count: it never blocks project removal.
  const { total: worktreeCount, hidden: hiddenWorktreeCount } = cachedWorktrees
    ? blockingWorktrees(cachedWorktrees, projects)
    : {
        total: Math.max(
          0,
          (project.worktree_count ?? 0) - (project.has_base_session ? 1 : 0)
        ),
        hidden: project.hidden_worktree_count ?? 0,
      }
  const { data: preferences } = usePreferences()
  const openProjectSettings = useProjectsStore(
    state => state.openProjectSettings
  )
  const selectProject = useProjectsStore(state => state.selectProject)
  const setNewWorktreeModalOpen = useUIStore(
    state => state.setNewWorktreeModalOpen
  )

  return {
    project,
    preferences,
    worktreeCount,
    hiddenWorktreeCount,
    isNested: project.parent_id !== undefined,
    handleNewWorktree: () => {
      selectProject(project.id)
      setNewWorktreeModalOpen(true)
    },
    handleImportWorktree: () => requestImportExistingWorktree(project.id),
    worktreeGroupsSupported,
    handleNewWorktreeGroup: () => void createWorktreeGroup(project.id),
    handleNewBaseSession: () => {
      closeLeftSidebarOnMobile()
      createBaseSession.mutate(project.id)
    },
    handleOpenSettings: () => openProjectSettings(project.id),
    handleOpenInEditor: () =>
      openInEditor.mutate({
        worktreePath: project.path,
        projectId: project.id,
        editor: preferences?.editor,
      }),
    handleOpenInFinder: () =>
      openInFinder.mutate({
        worktreePath: project.path,
        projectId: project.id,
      }),
    handleOpenInTerminal: () =>
      openInTerminal.mutate({
        worktreePath: project.path,
        projectId: project.id,
        terminal: preferences?.terminal,
      }),
    handleOpenWorktreesFolder: () => openWorktreesFolder.mutate(project.id),
    handleOpenOnGitHub: () => openOnGitHub.mutate(project.id),
    handleMoveToRoot: () =>
      moveItem.mutate({ itemId: project.id, newParentId: undefined }),
    handleRemoveProject: () => removeProject.mutate(project.id),
  }
}

export type ProjectMenuActions = ReturnType<typeof useProjectMenuActions>
