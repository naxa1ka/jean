import { beforeEach, describe, expect, it, vi } from 'vitest'
import {
  QueryClient,
  QueryClientProvider,
  useQuery,
} from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@/test/test-utils'
import { SettingsTargetProvider } from '@/lib/settings-target'
import { preferencesQueryKeys } from '@/services/preferences'
import type { AppPreferences, MarkDefinition } from '@/types/preferences'

const mocks = vi.hoisted(() => ({
  marksLevel: 2,
  definitions: [] as MarkDefinition[],
  setMarkDefinitions: vi.fn(),
  renameMark: vi.fn(),
  removeMarkEverywhere: vi.fn(),
  countMarkUsage: vi.fn(),
  toastError: vi.fn(),
  toastSuccess: vi.fn(),
  levelServerIds: [] as (string | undefined)[],
}))

vi.mock('@/lib/marks-level', () => ({
  useServerMarksLevel: (serverId?: string) => {
    mocks.levelServerIds.push(serverId)
    return mocks.marksLevel
  },
}))

vi.mock('@/lib/marks', () => ({
  MARK_LIST_LEVEL: 2,
  MARK_EVERYWHERE_LEVEL: 3,
  // Reads the preferences cache when a test seeds it, like the real hook.
  useMarkDefinitions: (serverId?: string) => {
    const { data } = useQuery<AppPreferences>({
      queryKey: preferencesQueryKeys.preferences(serverId),
      queryFn: () => new Promise<AppPreferences>(() => undefined),
      enabled: false,
    })
    return data?.mark_definitions ?? mocks.definitions
  },
}))

vi.mock('@/services/marks', () => ({
  setMarkDefinitions: mocks.setMarkDefinitions,
  renameMark: mocks.renameMark,
  removeMarkEverywhere: mocks.removeMarkEverywhere,
  countMarkUsage: mocks.countMarkUsage,
}))

vi.mock('sonner', () => ({
  toast: { error: mocks.toastError, success: mocks.toastSuccess },
}))

import { MarksPane } from './MarksPane'

const reviewLater: MarkDefinition = {
  name: 'Review later',
  color: '#3b82f6',
  icon: '🔖',
  tracked: true,
}
const needsTesting: MarkDefinition = {
  name: 'Needs testing',
  color: '#eab308',
  icon: null,
  tracked: false,
}

function renderPane(serverId = 'remote-1') {
  return render(
    <SettingsTargetProvider serverId={serverId}>
      <MarksPane />
    </SettingsTargetProvider>
  )
}

function deferred() {
  let resolve: (value: MarkDefinition[]) => void = () => undefined
  const promise = new Promise<MarkDefinition[]>(r => {
    resolve = r
  })
  return { promise, resolve }
}

const savedList = () =>
  mocks.setMarkDefinitions.mock.calls.at(-1) as [string, MarkDefinition[]]

describe('MarksPane', () => {
  beforeEach(() => {
    mocks.marksLevel = 2
    mocks.definitions = [reviewLater, needsTesting]
    mocks.setMarkDefinitions.mockReset()
    mocks.setMarkDefinitions.mockResolvedValue([])
    mocks.toastError.mockReset()
    mocks.toastSuccess.mockReset()
    mocks.renameMark.mockReset()
    mocks.renameMark.mockResolvedValue({ worktrees: 1, sessions: 2 })
    mocks.removeMarkEverywhere.mockReset()
    mocks.removeMarkEverywhere.mockResolvedValue({ worktrees: 1, sessions: 2 })
    mocks.countMarkUsage.mockReset()
    mocks.countMarkUsage.mockResolvedValue({ worktrees: 1, sessions: 2 })
    mocks.levelServerIds = []
  })

  it('shows a message instead of the list below marks level 2', () => {
    mocks.marksLevel = 1
    renderPane()
    expect(
      screen.getByText('This server does not support marks yet.')
    ).toBeInTheDocument()
    expect(screen.queryByLabelText('Mark list')).not.toBeInTheDocument()
  })

  it('edits the list of the Settings target server', () => {
    renderPane('remote-1')
    expect(mocks.levelServerIds).toContain('remote-1')
    fireEvent.click(
      screen.getByRole('button', { name: 'Move Needs testing up' })
    )
    expect(savedList()[0]).toBe('remote-1')
  })

  it('adds a mark at the end of the list', async () => {
    renderPane()
    fireEvent.change(screen.getByLabelText('New mark name'), {
      target: { value: ' QA ' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Add mark' }))

    expect(savedList()[1]).toEqual([
      reviewLater,
      needsTesting,
      { name: 'QA', color: '#eab308', icon: null, tracked: false },
    ])
    await waitFor(() =>
      expect(screen.getByLabelText('New mark name')).toHaveValue('')
    )
  })

  it('reorders marks with the up and down buttons', () => {
    renderPane()
    expect(
      screen.getByRole('button', { name: 'Move Review later up' })
    ).toBeDisabled()
    fireEvent.click(
      screen.getByRole('button', { name: 'Move Review later down' })
    )
    expect(savedList()[1]).toEqual([needsTesting, reviewLater])
  })

  it('removes a mark from the list', () => {
    renderPane()
    const buttons = screen.getAllByRole('button', { name: 'Remove from list' })
    fireEvent.click(buttons[0] as HTMLElement)
    expect(savedList()[1]).toEqual([needsTesting])
  })

  it('turns "Track in bell" on for one mark', () => {
    renderPane()
    fireEvent.click(
      screen.getByRole('switch', { name: 'Track Needs testing in bell' })
    )
    expect(savedList()[1]).toEqual([
      reviewLater,
      { ...needsTesting, tracked: true },
    ])
  })

  it('renames on Enter and shows a server error as a toast', async () => {
    mocks.setMarkDefinitions.mockRejectedValue(
      "Mark 'Review later' is in the list more than once"
    )
    renderPane()
    const input = screen.getByLabelText('Name of Needs testing')
    fireEvent.change(input, { target: { value: 'Review later' } })
    fireEvent.blur(input)

    expect(savedList()[1]).toEqual([
      reviewLater,
      { ...needsTesting, name: 'Review later' },
    ])
    await waitFor(() =>
      expect(mocks.toastError).toHaveBeenCalledWith(
        "Failed to save marks: Mark 'Review later' is in the list more than once"
      )
    )
    await waitFor(() => expect(input).toHaveValue('Needs testing'))
  })

  it('keeps a rename when "Track in bell" is clicked before the save ends', async () => {
    const first = deferred()
    mocks.setMarkDefinitions.mockReturnValueOnce(first.promise)
    renderPane()
    const input = screen.getByLabelText('Name of Needs testing')
    fireEvent.change(input, { target: { value: 'QA' } })
    fireEvent.blur(input)
    fireEvent.click(
      screen.getByRole('switch', { name: 'Track Needs testing in bell' })
    )

    // The second save waits for the first one.
    expect(mocks.setMarkDefinitions).toHaveBeenCalledTimes(1)
    first.resolve([])
    await waitFor(() =>
      expect(mocks.setMarkDefinitions).toHaveBeenCalledTimes(2)
    )
    expect(savedList()[1]).toEqual([
      reviewLater,
      { ...needsTesting, name: 'QA', tracked: true },
    ])
  })

  it('keeps every step of quick reorder clicks', async () => {
    const qa: MarkDefinition = {
      name: 'QA',
      color: '#22c55e',
      icon: null,
      tracked: false,
    }
    const queryClient = new QueryClient()
    queryClient.setQueryData(preferencesQueryKeys.preferences('remote-1'), {
      mark_definitions: [reviewLater, needsTesting, qa],
    } as AppPreferences)
    const first = deferred()
    mocks.setMarkDefinitions.mockReturnValueOnce(first.promise)
    render(
      <QueryClientProvider client={queryClient}>
        <SettingsTargetProvider serverId="remote-1">
          <MarksPane />
        </SettingsTargetProvider>
      </QueryClientProvider>
    )
    const names = () =>
      screen
        .getAllByLabelText(/^Name of /)
        .map(input => (input as HTMLInputElement).value)

    fireEvent.click(
      screen.getByRole('button', { name: 'Move Review later down' })
    )
    // The new order shows before the server answers.
    await waitFor(() =>
      expect(names()).toEqual(['Needs testing', 'Review later', 'QA'])
    )
    fireEvent.click(
      screen.getByRole('button', { name: 'Move Review later down' })
    )
    await waitFor(() =>
      expect(names()).toEqual(['Needs testing', 'QA', 'Review later'])
    )

    first.resolve([])
    await waitFor(() =>
      expect(mocks.setMarkDefinitions).toHaveBeenCalledTimes(2)
    )
    expect(mocks.setMarkDefinitions.mock.calls[0]?.[1]).toEqual([
      needsTesting,
      reviewLater,
      qa,
    ])
    expect(savedList()[1]).toEqual([needsTesting, qa, reviewLater])
  })

  it('saves an emoji icon, and an empty icon as none', () => {
    renderPane()
    const icon = screen.getByLabelText('Icon of Review later')
    fireEvent.change(icon, { target: { value: '' } })
    fireEvent.blur(icon)
    expect(savedList()[1]).toEqual([
      { ...reviewLater, icon: null },
      needsTesting,
    ])
  })

  describe('at marks level 3', () => {
    beforeEach(() => {
      mocks.marksLevel = 3
    })

    it('renames on every item of the server and shows the count', async () => {
      renderPane('remote-1')
      expect(
        screen.queryByText(/Renaming does not update marked items yet/)
      ).not.toBeInTheDocument()
      const input = screen.getByLabelText('Name of Needs testing')
      fireEvent.change(input, { target: { value: ' QA ' } })
      fireEvent.blur(input)

      expect(mocks.renameMark).toHaveBeenCalledWith(
        'remote-1',
        'Needs testing',
        'QA'
      )
      expect(mocks.setMarkDefinitions).not.toHaveBeenCalled()
      await waitFor(() =>
        expect(mocks.toastSuccess).toHaveBeenCalledWith('Renamed in 3 items')
      )
    })

    it('saves a later edit after the rename, with the new name', async () => {
      let finishRename: () => void = () => undefined
      mocks.renameMark.mockReturnValueOnce(
        new Promise(resolve => {
          finishRename = () => resolve({ worktrees: 0, sessions: 0 })
        })
      )
      renderPane('remote-1')
      const input = screen.getByLabelText('Name of Needs testing')
      fireEvent.change(input, { target: { value: 'QA' } })
      fireEvent.blur(input)
      fireEvent.click(
        screen.getByRole('switch', { name: 'Track Needs testing in bell' })
      )

      expect(mocks.setMarkDefinitions).not.toHaveBeenCalled()
      finishRename()
      await waitFor(() =>
        expect(savedList()).toEqual([
          'remote-1',
          [reviewLater, { ...needsTesting, name: 'QA', tracked: true }],
        ])
      )
    })

    it('shows the usage counts before a remove', async () => {
      renderPane('remote-1')
      const buttons = screen.getAllByRole('button', {
        name: 'Remove from list',
      })
      fireEvent.click(buttons[1] as HTMLElement)

      expect(mocks.countMarkUsage).toHaveBeenCalledWith(
        'remote-1',
        'Needs testing'
      )
      expect(
        await screen.findByText('Used by 1 worktree and 2 sessions.')
      ).toBeInTheDocument()
      expect(
        screen.getByRole('checkbox', { name: 'Also remove from these items' })
      ).toBeChecked()
      expect(mocks.setMarkDefinitions).not.toHaveBeenCalled()
    })

    it('removes from the items too when the box stays checked', async () => {
      renderPane('remote-1')
      fireEvent.click(
        screen.getAllByRole('button', {
          name: 'Remove from list',
        })[1] as HTMLElement
      )
      await screen.findByText('Used by 1 worktree and 2 sessions.')
      fireEvent.click(screen.getByRole('button', { name: 'Remove' }))

      await waitFor(() =>
        expect(mocks.removeMarkEverywhere).toHaveBeenCalledWith(
          'remote-1',
          'Needs testing'
        )
      )
      expect(mocks.setMarkDefinitions).not.toHaveBeenCalled()
    })

    it('removes only from the list when the box is unchecked', async () => {
      renderPane('remote-1')
      fireEvent.click(
        screen.getAllByRole('button', {
          name: 'Remove from list',
        })[1] as HTMLElement
      )
      fireEvent.click(
        screen.getByRole('checkbox', { name: 'Also remove from these items' })
      )
      fireEvent.click(screen.getByRole('button', { name: 'Remove' }))

      await waitFor(() =>
        expect(savedList()).toEqual(['remote-1', [reviewLater]])
      )
      expect(mocks.removeMarkEverywhere).not.toHaveBeenCalled()
    })
  })
})
