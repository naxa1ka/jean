import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render, screen } from '@/test/test-utils'
import type { Project } from '@/types/projects'
import { PlanQueuePane } from './PlanQueuePane'

const mutateMock = vi.fn()
let projectsMock: Project[] = []

vi.mock('@/services/projects', async () => {
  const actual = await vi.importActual('@/services/projects')
  return {
    ...actual,
    useProjects: () => ({ data: projectsMock }),
    useUpdateProjectSettings: () => ({ mutate: mutateMock, isPending: false }),
  }
})

function project(patch: Partial<Project> = {}): Project {
  return {
    id: 'p1',
    name: 'Project',
    path: '/repo',
    default_branch: 'main',
    added_at: 0,
    order: 0,
    ...patch,
  } as Project
}

describe('PlanQueuePane', () => {
  beforeEach(() => {
    mutateMock.mockReset()
  })

  it('saves the whole settings struct when the switch is turned on', async () => {
    projectsMock = [
      project({
        plan_queue_settings: {
          enabled: false,
          default_model: 'claude-fable-5-2',
          fix_findings: true,
        },
      }),
    ]
    render(<PlanQueuePane projectId="p1" />)

    await userEvent.click(screen.getByLabelText('Run plan queue'))

    expect(mutateMock).toHaveBeenCalledWith({
      projectId: 'p1',
      planQueueSettings: {
        enabled: true,
        default_model: 'claude-fable-5-2',
        fix_findings: true,
      },
    })
  })

  it('sends the defaults for a project with no stored settings', async () => {
    projectsMock = [project()]
    render(<PlanQueuePane projectId="p1" />)

    await userEvent.click(screen.getByLabelText('Review and fix findings'))

    expect(mutateMock).toHaveBeenCalledWith({
      projectId: 'p1',
      planQueueSettings: {
        enabled: false,
        default_model: null,
        fix_findings: true,
      },
    })
  })

  it('shows no controls for a folder', () => {
    projectsMock = [project({ is_folder: true })]
    render(<PlanQueuePane projectId="p1" />)

    expect(screen.getByText('Folders have no plan queue.')).toBeInTheDocument()
    expect(screen.queryByRole('switch')).not.toBeInTheDocument()
  })
})
