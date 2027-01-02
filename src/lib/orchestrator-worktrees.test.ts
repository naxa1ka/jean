import { describe, expect, it } from 'vitest'
import {
  getCanvasFilterTabCount,
  type CanvasPredefinedFilterTab,
} from '@/components/dashboard/canvas-worktree-filters'
import type { Session } from '@/types/chat'
import type { Project, Worktree } from '@/types/projects'
import {
  autoOpenWorktrees,
  blockingWorktrees,
  blockingWorktreesLabel,
  closableWorktree,
  listedWorktrees,
  orchestratorLines,
  orchestratorLineSummary,
  orchestratorOf,
} from './orchestrator-worktrees'

const worktree = (id: string, extra: Partial<Worktree> = {}): Worktree => ({
  id,
  project_id: 'p1',
  name: id,
  path: `/${id}`,
  branch: id,
  created_at: 0,
  order: 0,
  session_type: 'worktree',
  ...extra,
})
const project = (id: string, extra: Partial<Project> = {}): Project => ({
  id,
  name: id,
  path: `/${id}`,
  default_branch: 'main',
  added_at: 0,
  order: 0,
  ...extra,
})
const session = (id: string, extra: Partial<Session> = {}) =>
  ({ id, name: id, ...extra }) as Session

const projects = [
  project('p1'),
  project('orc', { name: 'Lead', orchestrator: true }),
  project('r1:orc', { name: 'Remote lead', orchestrator: true }),
  project('idle', { orchestrator: true }),
]
const base = worktree('base', { session_type: 'base' })
const normal = worktree('normal')
const child = worktree('child', { orchestrator_id: 'orc', pr_number: 7 })
const remoteChild = worktree('r1:child', { orchestrator_id: 'r1:orc' })
const orphan = worktree('orphan', { orchestrator_id: 'gone' })
const all = [base, normal, child, remoteChild, orphan]

describe('orchestratorOf', () => {
  it.each([
    ['linked', child, projects, 'orc'],
    ['linked on a remote Jean', remoteChild, projects, 'r1:orc'],
    ['not linked', normal, projects, undefined],
    ['orchestrator gone', orphan, projects, undefined],
    [
      'link to a normal project',
      worktree('x', { orchestrator_id: 'p1' }),
      projects,
      undefined,
    ],
    ['projects not loaded', child, undefined, undefined],
  ])('%s', (_, wt, list, want) => {
    expect(orchestratorOf(wt, list)?.id).toBe(want)
  })
})

describe('project lists', () => {
  it('lists and counts only worktrees without an orchestrator', () => {
    const listed = listedWorktrees(all, projects)
    expect(listed).toEqual([base, normal, orphan])
    const tabCount = (tab: CanvasPredefinedFilterTab) =>
      getCanvasFilterTabCount(listed, tab)
    expect([tabCount('all'), tabCount('prs')]).toEqual([3, 0])
  })

  it('counts hidden worktrees as removal blockers, without the base', () => {
    expect(blockingWorktrees(all, projects)).toEqual({ total: 4, hidden: 2 })
    expect(blockingWorktreesLabel(4, 2)).toBe('4 worktrees, 2 in orchestrators')
    expect(blockingWorktreesLabel(1, 0)).toBe('1 worktree')
  })

  it('opens and closes a hidden child', () => {
    expect(autoOpenWorktrees(['unknown', 'child'], all)).toEqual([child])
    expect(closableWorktree(all, 'child')).toBe(child)
    expect(closableWorktree(all, 'base')).toBeUndefined()
  })
})

describe('orchestratorLines', () => {
  it('sums open sessions for each orchestrator, apart for each server', () => {
    const sessions: Record<string, Session[]> = {
      normal: [session('n')],
      child: [
        session('a'),
        session('review'),
        session('unused'),
        session('x', { archived_at: 1 }),
      ],
      child2: [session('b')],
      archived: [session('c')],
      'r1:child': [session('review')],
    }
    const lines = orchestratorLines({
      worktrees: [
        ...all,
        worktree('child2', { orchestrator_id: 'orc', project_id: 'p2' }),
        worktree('archived', { orchestrator_id: 'orc', archived_at: 1 }),
      ],
      projects,
      sessionsOf: id => sessions[id] ?? [],
      stateOf: s =>
        s.id === 'unused' ? null : s.id === 'review' ? 'review' : 'running',
    })
    expect(
      lines.map(line => [line.orchestrator.id, orchestratorLineSummary(line)])
    ).toEqual([
      ['orc', '3 sessions, 1 in review'],
      ['r1:orc', '1 session, 1 in review'],
    ])
  })
})
