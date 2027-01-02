import { beforeEach, describe, expect, it, vi } from 'vitest'
import userEvent from '@testing-library/user-event'
import { render, screen } from '@/test/test-utils'
import { RightPanel } from './RightPanel'
import { useChatStore } from '@/store/chat-store'
import { useUIStore } from '@/store/ui-store'

const mocks = vi.hoisted(() => ({ project: {} as object }))

vi.mock('@/services/projects', () => ({
  useWorktree: () => ({
    data: { id: 'wt-1', project_id: 'p1', path: '/p1' },
  }),
  useProjects: () => ({ data: [{ id: 'p1', name: 'P1', ...mocks.project }] }),
}))
vi.mock('@/services/git-provider', async importOriginal => ({
  ...(await importOriginal<object>()),
  useProjectGitProvider: () => ({ data: undefined }),
}))
vi.mock('@/components/github/use-attached-github-items', () => ({
  useAttachedGitHubItems: () => [],
}))
vi.mock('@/components/github/GitHubItemPanel', () => ({
  GitHubItemView: () => null,
}))
vi.mock('@/components/chat/TerminalView', () => ({
  TerminalView: () => 'terminal view',
}))
vi.mock('@/components/browser/BrowserView', () => ({ BrowserView: () => null }))
vi.mock('@/components/file-browser/FileBrowserSidebar', () => ({
  FileBrowserSidebar: () => 'file browser',
}))

describe('RightPanel terminal tab', () => {
  beforeEach(() => {
    useChatStore.setState({ activeWorktreeId: 'wt-1' })
    useUIStore.setState({
      sessionChatModalOpen: false,
      rightPanelOpenTabs: ['files', 'terminal'],
      rightPanelTab: 'terminal',
    })
  })

  it.each([
    ['is off on an orchestrator', { orchestrator: true }, 0],
    ['is on for a git project', {}, 1],
  ])('%s', async (_name, project, count) => {
    mocks.project = project
    const user = userEvent.setup()
    render(<RightPanel />)

    expect(screen.queryAllByText('terminal view')).toHaveLength(count)
    expect(screen.queryAllByText('file browser')).toHaveLength(1 - count)

    await user.click(screen.getByTestId('right-panel-add-tab'))
    expect(screen.getByRole('menuitem', { name: /Files/ })).toBeInTheDocument()
    expect(
      screen.queryAllByRole('menuitem', { name: /Terminal/ })
    ).toHaveLength(count)
  })
})
