import { describe, expect, it } from 'vitest'
import { newWorktreeProjectId, type Project } from './projects'

describe('newWorktreeProjectId', () => {
  it.each([
    ['an orchestrator', { orchestrator: true }, null],
    ['a git project', {}, 'p1'],
    ['a machine (unchanged)', { server: { host: 'dev' } }, 'p1'],
  ])('for %s', (_name, overrides, expected) => {
    const project = { id: 'p1', name: 'P1', ...overrides } as Project
    expect(newWorktreeProjectId('p1', project)).toBe(expected)
  })

  it('keeps the id while the project list loads, and is null without one', () => {
    expect(newWorktreeProjectId('p1', undefined)).toBe('p1')
    expect(newWorktreeProjectId(undefined, undefined)).toBeNull()
  })
})
