import { render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ProjectSettingsDialog } from './ProjectSettingsDialog'
import { useProjectsStore } from '@/store/projects-store'
import type { Project } from '@/types/projects'

const mocks = vi.hoisted(() => ({ projects: undefined as unknown }))

vi.mock('@/services/projects', () => ({
  useProjects: () => ({ data: mocks.projects }),
}))
vi.mock('./panes/GeneralPane', () => ({ GeneralPane: () => 'general pane' }))
vi.mock('./panes/JeanJsonPane', () => ({
  JeanJsonPane: () => 'jean.json pane',
}))
vi.mock('./panes/IntegrationsPane', () => ({ IntegrationsPane: () => null }))
vi.mock('./panes/AutoFixPane', () => ({ AutoFixPane: () => null }))
vi.mock('./panes/PlanQueuePane', () => ({ PlanQueuePane: () => null }))
vi.mock('./panes/MagicPromptsPane', () => ({ MagicPromptsPane: () => null }))
vi.mock('./panes/McpServersPane', () => ({ McpServersPane: () => null }))

const project = (overrides: Partial<Project>) => [
  { id: 'p1', name: 'P1', path: '/p1', ...overrides },
]

describe('ProjectSettingsDialog requested pane', () => {
  beforeEach(() => {
    mocks.projects = undefined
    useProjectsStore.getState().openProjectSettings('p1', 'jean-json')
  })

  it('falls back to General when an orchestrator loads after the first render', () => {
    const { rerender } = render(<ProjectSettingsDialog />)
    mocks.projects = project({ orchestrator: true })
    rerender(<ProjectSettingsDialog />)

    expect(screen.getByText('general pane')).toBeInTheDocument()
    expect(screen.queryByText('jean.json pane')).not.toBeInTheDocument()
  })

  it('opens the requested pane of a normal project', () => {
    mocks.projects = project({})
    render(<ProjectSettingsDialog />)

    expect(screen.getByText('jean.json pane')).toBeInTheDocument()
  })
})
