/** @vitest-environment jsdom */
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { act, fireEvent, render, screen } from '@testing-library/react'
import { MainWindowContent } from './MainWindowContent'
import { useUIStore } from '@/store/ui-store'
import { useChatStore } from '@/store/chat-store'
import { useProjectsStore } from '@/store/projects-store'

const uiStateQuery = { isError: false }
const project = { id: 'project-1', name: 'coolify', path: '/srv/coolify' }
const mocks = vi.hoisted(() => ({ projects: [] as object[] }))

vi.mock('@/hooks/use-mobile', () => ({ useIsMobile: () => true }))
vi.mock('@/services/ui-state', () => ({ useUIState: () => uiStateQuery }))
vi.mock('@/services/projects', () => ({
  useProjects: () => ({ data: mocks.projects }),
}))
vi.mock('@/lib/idle', () => ({
  scheduleIdleWork: (run: () => void) => {
    run()
    return () => undefined
  },
}))
vi.mock('@/hooks/useInstalledBackends', () => ({
  useInstalledBackends: () => ({
    installedBackends: ['claude'],
    isLoading: false,
  }),
}))
vi.mock('./WelcomeProjectGrid', () => ({
  WelcomeProjectGrid: () => <div data-testid="project-grid" />,
}))

describe('MainWindowContent during the startup restore', () => {
  beforeEach(() => {
    uiStateQuery.isError = false
    mocks.projects = [project]
    useUIStore.setState({ uiStateInitialized: false, worktreeDraft: null })
    useChatStore.setState({ activeWorktreePath: null, activeWorktreeId: null })
    useProjectsStore.setState({ selectedProjectId: null })
  })

  it('shows a loading screen, not the project grid, until the restore ends', () => {
    render(<MainWindowContent />)

    expect(screen.getByRole('status', { name: 'Loading' })).toBeVisible()
    expect(screen.queryByTestId('project-grid')).toBeNull()

    act(() => useUIStore.getState().setUIStateInitialized(true))

    expect(screen.getByTestId('project-grid')).toBeInTheDocument()
  })

  it('offers the first project, also with Enter, when there are only orchestrators', () => {
    mocks.projects = [{ id: 'o1', name: 'Lead', orchestrator: true }]
    useUIStore.setState({ uiStateInitialized: true, featureTourOpen: false })
    useProjectsStore.setState({ addProjectDialogOpen: false })
    render(<MainWindowContent />)

    expect(screen.queryByTestId('project-grid')).toBeNull()
    expect(
      screen.getByRole('button', { name: /Add Your First Project/ })
    ).toBeVisible()
    fireEvent.keyDown(window, { key: 'Enter' })
    expect(useProjectsStore.getState().addProjectDialogOpen).toBe(true)
  })

  it('shows the project grid when the UI state cannot load', () => {
    uiStateQuery.isError = true
    render(<MainWindowContent />)

    expect(screen.getByTestId('project-grid')).toBeInTheDocument()
  })
})
