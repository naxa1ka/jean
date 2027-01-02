import { beforeEach, describe, expect, it, vi } from 'vitest'
import userEvent from '@testing-library/user-event'
import { render, screen } from '@/test/test-utils'
import type * as Projects from '@/services/projects'
import { BackToOrchestrator } from './BackToOrchestrator'

const { openServerProject, useProjects } = vi.hoisted(() => ({
  openServerProject: vi.fn(),
  useProjects: vi.fn(),
}))
vi.mock('@/services/projects', async importOriginal => ({
  ...(await importOriginal<typeof Projects>()),
  openServerProject,
  useProjects,
}))

beforeEach(() => {
  openServerProject.mockClear()
  useProjects.mockReturnValue({
    data: [
      { id: 'r1:orc', name: 'Lead', orchestrator: true },
      { id: 'p1', name: 'App' },
    ],
  })
})

describe('BackToOrchestrator', () => {
  it('opens the orchestrator', async () => {
    render(<BackToOrchestrator orchestratorId="r1:orc" />)
    await userEvent.click(screen.getByRole('button', { name: 'Back to Lead' }))
    expect(openServerProject).toHaveBeenCalledWith('r1:orc', expect.anything())
  })

  it.each(['gone', 'p1'])('is absent when %s is no orchestrator', id => {
    render(<BackToOrchestrator orchestratorId={id} />)
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})
