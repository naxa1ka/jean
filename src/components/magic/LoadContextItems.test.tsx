import { render } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { SessionGroup } from './LoadContextItems'

describe('SessionGroup header', () => {
  it.each([
    ['only the name of an orchestrator', true, 'Release lead'],
    ['project and worktree of a git project', false, 'Release lead/main'],
  ])('shows %s', (_name, isOrchestrator, text) => {
    const { container } = render(
      <SessionGroup
        entry={{
          project_id: 'p1',
          project_name: 'Release lead',
          worktree_id: 'wt-1',
          worktree_name: 'main',
          worktree_path: '/p1',
          sessions: [],
        }}
        isOrchestrator={isOrchestrator}
        generatingSessionId={null}
        onSessionClick={vi.fn()}
        selectedIndex={-1}
        sessionStartIndex={0}
        setSelectedIndex={vi.fn()}
      />
    )

    expect(container.textContent).toBe(text)
  })
})
