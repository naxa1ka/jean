import { beforeEach, describe, expect, it, vi } from 'vitest'
import userEvent from '@testing-library/user-event'
import { render, screen, waitFor, within } from '@/test/test-utils'
import { useProjectsStore } from '@/store/projects-store'
import type { Project } from '@/types/projects'
import type * as MobileShellModule from '@/lib/mobile-shell'
import type * as TransportModule from '@/lib/transport'
import { ALL_SERVERS } from '../server-filter'
import { OrchestratorsList } from './OrchestratorsList'

const mocks = vi.hoisted(() => ({
  invoke: vi.fn(),
  invokeForServer: vi.fn(),
  hasLocalMachine: true,
  snapshots: new Map<string, { serverId: string; status: string }>(),
}))

vi.mock('@/lib/transport', async importOriginal => ({
  ...(await importOriginal<typeof TransportModule>()),
  invoke: mocks.invoke,
  invokeForServer: mocks.invokeForServer,
}))
vi.mock('@/lib/mobile-shell', async importOriginal => ({
  ...(await importOriginal<typeof MobileShellModule>()),
  hasLocalMachine: () => mocks.hasLocalMachine,
}))
vi.mock('@/lib/server-connections', async importOriginal => ({
  ...((await importOriginal()) as object),
  useServerConnectionSnapshots: () => mocks.snapshots,
}))
vi.mock('@/lib/environment', async importOriginal => ({
  ...((await importOriginal()) as object),
  hasBackend: () => true,
  hasBackendTransport: () => true,
}))

const lead: Project = {
  id: 'o1',
  name: 'Release lead',
  path: '/data/orchestrators/o1',
  default_branch: 'orchestrator',
  added_at: 0,
  order: 0,
  orchestrator: true,
}

const createNamed = async (name: string) => {
  const user = userEvent.setup()
  await user.click(screen.getByRole('button', { name: 'New orchestrator' }))
  expect(screen.getByRole('button', { name: 'Create' })).toBeDisabled()
  await user.type(
    screen.getByRole('textbox', { name: 'Orchestrator name' }),
    `${name}{Enter}`
  )
}

describe('OrchestratorsList', () => {
  beforeEach(() => {
    mocks.hasLocalMachine = true
    mocks.snapshots = new Map()
    const reply = async (command: string) =>
      command === 'create_base_session'
        ? { id: 'w1', project_id: 'o2', path: '/data/orchestrators/o2' }
        : command === 'get_orchestrator_work'
          ? { items: [], worktrees: [] }
          : { ...lead, id: 'o2', name: 'New lead' }
    mocks.invoke.mockReset().mockImplementation(reply)
    mocks.invokeForServer
      .mockReset()
      .mockImplementation((_server: string, command: string) => reply(command))
    useProjectsStore.setState({
      selectedProjectId: null,
      sidebarSectionCollapsed: {},
      sidebarServerFilter: ALL_SERVERS,
    })
  })

  it('shows done/total and a mark when a child needs the user', async () => {
    let waiting = true
    mocks.invoke.mockImplementation(async () => ({
      items: [
        { name: 'A', project: 'alpha', state: 'done' },
        { name: 'B', project: 'alpha', state: 'running' },
      ],
      worktrees: [
        {
          projectName: 'alpha',
          worktree: { id: 'w', project_id: 'p', orchestrator_id: 'o1' },
          sessions: [
            {
              id: 's',
              name: 'Child',
              messages: [],
              message_count: 2,
              updated_at: 1,
              last_run_status: 'completed',
              waiting_for_input: waiting,
              waiting_for_input_type: 'question',
            },
          ],
        },
      ],
    }))
    const { unmount } = render(<OrchestratorsList orchestrators={[lead]} />)
    const row = await screen.findByRole('button', {
      name: /Release lead.*1 of 2 done/,
    })
    expect(within(row).getByLabelText('Needs you')).toBeInTheDocument()
    unmount()

    waiting = false
    render(<OrchestratorsList orchestrators={[lead]} />)
    await screen.findByLabelText('1 of 2 done')
    expect(screen.queryByLabelText('Needs you')).not.toBeInTheDocument()
  })

  it('creates an orchestrator on this Jean and opens its chat', async () => {
    useProjectsStore.setState({
      sidebarServerFilter: 'remote-1',
      sidebarSectionCollapsed: { orchestrators: true },
    })
    render(<OrchestratorsList orchestrators={[]} />)
    await createNamed('  New lead ')

    await waitFor(() =>
      expect(mocks.invoke).toHaveBeenCalledWith('create_base_session', {
        projectId: 'o2',
      })
    )
    expect(mocks.invoke).toHaveBeenCalledWith('create_orchestrator', {
      name: 'New lead',
    })
    const store = useProjectsStore.getState()
    expect(store.selectedProjectId).toBe('o2')
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    // The new row must be visible.
    expect(useProjectsStore.getState().sidebarServerFilter).toBe(ALL_SERVERS)
    expect(
      useProjectsStore.getState().sidebarSectionCollapsed.orchestrators
    ).toBe(false)
  })

  it('creates on the first connected remote in the phone app', async () => {
    mocks.hasLocalMachine = false
    mocks.snapshots = new Map([
      ['r0', { serverId: 'r0', status: 'connecting' }],
      ['r1', { serverId: 'r1', status: 'online' }],
    ])
    render(<OrchestratorsList orchestrators={[]} />)
    await createNamed('New lead')

    await waitFor(() =>
      expect(mocks.invokeForServer).toHaveBeenCalledWith(
        'r1',
        'create_orchestrator',
        { name: 'New lead' }
      )
    )
  })

  it('disables "+" in the phone app without a connected remote', () => {
    mocks.hasLocalMachine = false
    render(<OrchestratorsList orchestrators={[]} />)

    expect(
      screen.getByRole('button', { name: 'New orchestrator' })
    ).toBeDisabled()
  })

  it('renames through the project settings command', async () => {
    const user = userEvent.setup()
    render(<OrchestratorsList orchestrators={[lead]} />)

    await user.click(
      screen.getByRole('button', { name: 'Rename Release lead' })
    )
    const input = screen.getByRole('textbox', { name: 'Orchestrator name' })
    expect(input).toHaveValue('Release lead')
    await user.clear(input)
    await user.type(input, 'Release 2{Enter}')

    await waitFor(() =>
      expect(mocks.invokeForServer).toHaveBeenCalledWith(
        'local',
        'update_project_settings',
        expect.objectContaining({ projectId: 'o1', name: 'Release 2' })
      )
    )
  })

  it('removes only after a confirm that says what stays', async () => {
    const user = userEvent.setup()
    useProjectsStore.setState({ selectedProjectId: 'o1' })
    render(<OrchestratorsList orchestrators={[lead]} />)

    await user.click(
      screen.getByRole('button', { name: 'Remove Release lead' })
    )
    const dialog = screen.getByRole('alertdialog')
    expect(dialog).toHaveTextContent(/worktrees and child sessions .* stay/)
    expect(mocks.invoke).not.toHaveBeenCalledWith(
      'remove_orchestrator',
      expect.anything()
    )
    await user.click(within(dialog).getByRole('button', { name: 'Remove' }))

    await waitFor(() =>
      expect(mocks.invoke).toHaveBeenCalledWith('remove_orchestrator', {
        projectId: 'o1',
      })
    )
    await waitFor(() =>
      expect(useProjectsStore.getState().selectedProjectId).toBeNull()
    )
  })
})
