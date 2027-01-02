import { beforeEach, describe, expect, it, vi } from 'vitest'
import userEvent from '@testing-library/user-event'
import { render, screen } from '@/test/test-utils'
import type { LabelData } from '@/types/chat'
import type { Worktree } from '@/types/projects'
import { useProjectsStore } from '@/store/projects-store'
import type * as EnvironmentModule from '@/lib/environment'
import { WorktreeItem } from './WorktreeItem'

const env = vi.hoisted(() => ({ isNative: false, isMobile: false }))

vi.mock('@/lib/environment', async importOriginal => ({
  ...(await importOriginal<typeof EnvironmentModule>()),
  isNativeApp: () => env.isNative,
  canOpenInEditor: () => false,
  canOpenInFinder: () => false,
  canOpenInTerminal: () => false,
}))
vi.mock('@/hooks/use-mobile', () => ({ useIsMobile: () => env.isMobile }))
vi.mock('@/hooks/useRemotePicker', () => ({
  useRemotePicker: () => vi.fn(),
  pushNeedsRemotePicker: () => false,
}))
vi.mock('@/services/git-status', () => ({
  useGitStatus: () => ({ data: null }),
}))
vi.mock('@/services/chat', () => ({
  useSessions: () => ({ data: { sessions: [] } }),
  useRenameSession: () => ({ mutate: vi.fn() }),
  useCloseSession: () => ({ mutate: vi.fn() }),
  useCloseSessions: () => vi.fn(),
  prefetchWorktreeDefaultSession: vi.fn(),
}))
vi.mock('@/services/projects', () => ({
  projectsQueryKeys: { worktrees: (id: string) => ['worktrees', id] },
  useProjects: () => ({ data: [] }),
  useRenameWorktree: () => ({ mutate: vi.fn() }),
  useWorktrees: () => ({ data: [] }),
}))
vi.mock('@/components/chat/hooks/useCanvasStoreState', () => ({
  useCanvasStoreState: () => ({}),
}))
vi.mock('@/components/chat/session-card-utils', () => ({
  createSessionCardDataCache: () => () => ({}),
  groupCardsByStatus: () => [],
  statusConfig: {},
}))
// No other menu items: the "⋯" menu exists only for Marks….
vi.mock('./useWorktreeMenuActions', () => ({
  useWorktreeMenuActions: () => ({
    hasMenuItems: false,
    isBase: true,
    runScripts: [],
    handleClose: vi.fn(),
  }),
}))
vi.mock('@/components/chat/CloseWorktreeDialog', () => ({
  CloseWorktreeDialog: () => null,
}))
vi.mock('@/components/chat/LabelModal', () => ({
  LabelModal: ({
    isOpen,
    target,
    currentLabels,
  }: {
    isOpen: boolean
    target?: string
    currentLabels: LabelData[]
  }) =>
    isOpen ? (
      <div>
        picker:{target}
        {currentLabels
          .filter(label => label.pinned)
          .map(label => ` pinned:${label.name}`)}
      </div>
    ) : null,
}))

const worktree: Worktree = {
  id: 'wt-1',
  project_id: 'project-1',
  name: 'feature',
  path: '/tmp/feature',
  branch: 'feature',
  created_at: 0,
  order: 0,
  labels: [{ name: 'Blocked', color: '#ef4444' }],
}

function renderRow() {
  render(
    <WorktreeItem
      worktree={worktree}
      projectId="project-1"
      projectPath="/tmp/project"
      defaultBranch="main"
    />
  )
}

describe('WorktreeItem marks', () => {
  beforeEach(() => {
    env.isNative = false
    env.isMobile = false
    useProjectsStore.setState({ projectCanvasSettings: {} })
  })

  it('shows the marks capsule', () => {
    renderRow()
    expect(screen.getByLabelText('Marks: Blocked')).toBeInTheDocument()
  })

  it('opens the worktree picker from the "⋯" menu in the native app', async () => {
    env.isNative = true
    const user = userEvent.setup()
    renderRow()

    await user.click(screen.getByRole('button', { name: 'Worktree options' }))
    await user.click(await screen.findByText('Marks…'))
    expect(await screen.findByText('picker:worktree')).toBeInTheDocument()
  })

  it('starts the picker with the project pinned marks, like the canvas', async () => {
    env.isNative = true
    useProjectsStore.setState({
      projectCanvasSettings: {
        'project-1': {
          pinnedLabels: [{ name: 'blocked', color: '#ef4444', pinned: true }],
        },
      },
    })
    const user = userEvent.setup()
    renderRow()

    await user.click(screen.getByRole('button', { name: 'Worktree options' }))
    await user.click(await screen.findByText('Marks…'))
    expect(
      await screen.findByText(/picker:worktree pinned:Blocked/)
    ).toBeInTheDocument()
  })

  it('shows Marks… on mobile', async () => {
    env.isMobile = true
    const user = userEvent.setup()
    renderRow()

    await user.click(screen.getByRole('button', { name: 'Worktree options' }))
    expect(await screen.findByText('Marks…')).toBeInTheDocument()
  })

  it('offers Marks… from "⋯" but not right-click in desktop web access', async () => {
    const user = userEvent.setup()
    renderRow()

    await user.pointer({
      keys: '[MouseRight]',
      target: screen.getByRole('button', { name: /feature/ }),
    })
    expect(screen.queryByText('Marks…')).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Worktree options' }))
    await user.click(await screen.findByText('Marks…'))
    expect(await screen.findByText('picker:worktree')).toBeInTheDocument()
  })
})
