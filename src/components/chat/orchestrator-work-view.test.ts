import { describe, expect, it } from 'vitest'
import type { Session } from '@/types/chat'
import type { OrchestratorWorkItem } from '@/types/orchestrator-work'
import type { Worktree } from '@/types/projects'
import {
  buildWorkView,
  childWorkState,
  httpsUrl,
  workSources,
} from './orchestrator-work-view'
import type { SessionStatus } from './session-card-utils'

function session(id: string, partial: Partial<Session> = {}): Session {
  return {
    id,
    name: id,
    order: 0,
    created_at: 1,
    updated_at: 100,
    messages: [],
    message_count: 2,
    last_run_status: 'completed',
    last_run_started_at: 90,
    ...partial,
  } as Session
}

const unused = (id: string) =>
  session(id, {
    name: 'Session 1',
    message_count: 0,
    last_run_status: undefined,
    last_run_started_at: undefined,
  })

function entry(
  id: string,
  projectId: string,
  sessions: Session[],
  partial: Partial<Worktree> = {},
  projectName = projectId
) {
  const worktree = {
    id,
    name: id,
    path: `/${id}`,
    project_id: projectId,
    orchestrator_id: 'orc',
    ...partial,
  } as Worktree
  return { worktree, projectName, sessions }
}

const item = (
  partial: Partial<OrchestratorWorkItem> = {}
): OrchestratorWorkItem => ({
  name: 'Item',
  project: 'alpha',
  state: 'running',
  ...partial,
})

function view(
  items: OrchestratorWorkItem[],
  worktrees: ReturnType<typeof entry>[],
  statuses: Record<string, SessionStatus> = {},
  more: Partial<Parameters<typeof workSources>[0]> = {}
) {
  const sources = workSources({
    projectId: 'orc',
    work: { items, worktrees },
    ...more,
  })
  return buildWorkView(
    items,
    sources,
    s => statuses[s.id] ?? (s.last_run_status ? 'completed' : 'idle')
  )
}

describe('row state', () => {
  const states = (
    saved: OrchestratorWorkItem['state'],
    status: SessionStatus,
    partial: Partial<Session> = {}
  ) =>
    view(
      [item({ state: saved, worktreeId: 'w', sessionId: 's' })],
      [entry('w', 'alpha', [session('s', partial)])],
      { s: status }
    ).rows[0]?.state

  it.each([
    ['done', 'input_required', 'needs_user'],
    ['done', 'permission', 'needs_user'],
    ['running', 'plan_approval', 'needs_user'],
    ['review', 'vibing', 'running'],
    ['done', 'planning', 'running'],
    ['waiting', 'scheduled', 'running'],
    ['running', 'completed', 'review'],
    ['running', 'cancelled', 'review'],
    ['waiting', 'completed', 'waiting'],
    ['needs_user', 'completed', 'needs_user'],
    ['done', 'completed', 'done'],
  ] as const)('saved %s with a %s session is %s', (saved, status, want) => {
    expect(states(saved, status)).toBe(want)
  })

  it('is failed when the last run crashed', () => {
    expect(states('done', 'crashed', { last_run_status: 'crashed' })).toBe(
      'failed'
    )
  })

  it('is failed when the provider rejected the last run', () => {
    const last_run_status = 'cancelled' as const
    expect(states('done', 'cancelled', { last_run_status })).toBe('done')
    expect(
      states('done', 'cancelled', {
        last_run_status,
        last_run_provider_rejected: true,
      })
    ).toBe('failed')
  })

  it.each([
    'idle',
    'completed',
    'cancelled',
    'vibing',
    'plan_approval',
  ] as const)('gives a %s child the same state on the project line', status => {
    const child = session('s', { last_run_status: 'completed' })
    const { rows } = view([], [entry('w', 'alpha', [child])], { s: status })
    expect(childWorkState(child, status)).toBe(rows[0]?.state)
  })

  it('keeps the saved state of an item without ids', () => {
    const [row] = view([item()], []).rows
    expect(row).toMatchObject({ state: 'running', time: null, target: null })
  })

  it('shows a child that no item names as review when it stopped', () => {
    const { rows, total } = view([], [entry('w', 'alpha', [session('s')])])
    expect(rows).toMatchObject([{ name: 's', state: 'review' }])
    expect(total).toBe(0)
  })

  it('takes elapsed time from a live run and else the last change', () => {
    const worktrees = [entry('w', 'alpha', [session('a'), session('b')])]
    expect(
      view([], worktrees, { a: 'vibing' }).rows.map(row => row.time)
    ).toEqual([
      { kind: 'elapsed', at: 90 },
      { kind: 'ago', at: 100 },
    ])
  })
})

describe('an item that names only a worktree', () => {
  const only = [item({ worktreeId: 'w' })]

  it('covers every session and shows the most urgent one', () => {
    const worktrees = [
      entry('w', 'alpha', [session('a'), session('b'), session('c')]),
    ]
    const both = view(only, worktrees, { b: 'vibing', c: 'permission' })
    expect(both.rows).toMatchObject([
      { state: 'needs_user', target: { sessionId: 'c' } },
    ])
    expect(view(only, worktrees, { b: 'vibing' }).rows).toMatchObject([
      { state: 'running', target: { sessionId: 'b' } },
    ])
  })

  it.each([
    ['first', false],
    ['last', true],
  ])('leaves out a session that another item names (%s)', (_name, reverse) => {
    const items = [
      item({ name: 'Slices', state: 'done', worktreeId: 'w' }),
      item({ name: 'Review', worktreeId: 'w', sessionId: 'r' }),
    ]
    if (reverse) items.reverse()
    const rowsWith = (sessions: Session[], status: SessionStatus) => {
      const result = view(items, [entry('w', 'alpha', sessions)], { r: status })
      const slices = result.rows.find(row => row.name === 'Slices')
      return { ...result, slices }
    }

    const both = [session('r'), session('s')]
    const asking = rowsWith(both, 'input_required')
    expect(asking.needsUser.map(row => row.name)).toEqual(['Review'])
    expect(asking.slices).toMatchObject({
      state: 'done',
      target: { sessionId: 's' },
    })
    expect(rowsWith(both, 'vibing').slices?.state).toBe('done')

    // The chat to open follows the same rule when no used session is left.
    expect(
      rowsWith([session('r'), unused('one')], 'vibing').slices?.target
    ).toMatchObject({ sessionId: 'one' })
    expect(rowsWith([session('r')], 'vibing')).toMatchObject({
      rows: { length: 2 },
      slices: { state: 'done', target: null, time: null },
    })
  })

  it('keeps its state while only the unused first session exists', () => {
    const { rows } = view(only, [entry('w', 'alpha', [unused('one')])])
    expect(rows).toMatchObject([{ state: 'running', time: null }])
    expect(rows[0]?.target?.sessionId).toBe('one')
  })
})

describe('rows', () => {
  it('skips unused sessions, deleted sessions and named sessions', () => {
    const { rows } = view(
      [item({ worktreeId: 'w', sessionId: 'named' })],
      [
        entry('w', 'alpha', [
          unused('one'),
          session('named'),
          session('gone', { archived_at: 5 }),
          session('extra'),
        ]),
      ]
    )
    expect(rows.map(row => row.name)).toEqual(['Item', 'extra'])
  })

  it('lists only the children of the own worktree, from its live list', () => {
    const own = entry('home', 'orc', [session('child')], {
      orchestrator_id: undefined,
    })
    const live = new Map([['home', [session('lead'), session('child')]]])
    const { rows } = view([], [own], { lead: 'vibing' }, { liveSessions: live })
    expect(rows.map(row => row.name)).toEqual(['child'])
    // The own chat is not the work of an item that names this worktree.
    const named = view(
      [item({ worktreeId: 'home' })],
      [own],
      {},
      {
        liveSessions: live,
      }
    )
    expect(named.rows).toMatchObject([{ target: { sessionId: 'child' } }])
  })

  it('hides other chats of a worktree that is only named by an item', () => {
    const { rows } = view(
      [item({ worktreeId: 'w', sessionId: 's' })],
      [
        entry('w', 'alpha', [session('s'), session('mine')], {
          orchestrator_id: undefined,
        }),
      ]
    )
    expect(rows).toHaveLength(1)
  })

  it('adds delegated work of an unlinked worktree once', () => {
    const linked = entry('w', 'alpha', [session('a')])
    const other = entry('u', 'p9', []).worktree
    const { rows, groups } = view(
      [],
      [linked],
      {},
      {
        remote: [
          { session: session('a'), worktree: linked.worktree },
          { session: session('b'), worktree: other },
        ],
        projectNameOf: id => (id === 'p9' ? 'nine' : undefined),
      }
    )
    expect(rows.map(row => row.name)).toEqual(['a', 'b'])
    expect(groups.map(group => group.label)).toEqual(['alpha', 'nine'])
  })

  it('uses the live list instead of the saved answer', () => {
    const { rows } = view(
      [],
      [entry('w', 'alpha', [session('old')])],
      {},
      {
        liveSessions: new Map([['w', [session('new')]]]),
      }
    )
    expect(rows.map(row => row.name)).toEqual(['new'])
  })

  it('opens only https pull requests', () => {
    expect(httpsUrl('https://x.test/1')).toBe('https://x.test/1')
    expect(httpsUrl('http://x.test/1')).toBeNull()
    expect(httpsUrl('javascript:alert(1)')).toBeNull()
    expect(httpsUrl('nope')).toBeNull()
  })
})

describe('gone work', () => {
  const pr = 'https://x.test/1'

  it.each([
    ['deleted worktree', []],
    ['archived worktree', [entry('w', 'alpha', [], { archived_at: 5 })]],
    ['deleted session', [entry('w', 'alpha', [session('x')])]],
  ])('keeps the state and the link of a %s', (_name, worktrees) => {
    const { rows, needsUser } = view(
      [item({ state: 'done', worktreeId: 'w', sessionId: 's', prUrl: pr })],
      worktrees,
      { s: 'permission' }
    )
    expect(rows[0]).toMatchObject({
      state: 'done',
      prUrl: pr,
      target: null,
      time: null,
    })
    expect(needsUser).toEqual([])
  })
})

describe('groups', () => {
  it('puts "needs you" apart and groups the rest by project', () => {
    const result = view(
      [
        item({ name: 'A', worktreeId: 'a', sessionId: 'sa' }),
        item({ name: 'B', worktreeId: 'b', sessionId: 'sb', state: 'done' }),
      ],
      [
        entry('a', 'p1', [session('sa')], {}, 'alpha'),
        entry('a2', 'p1', [session('child')], {}, 'alpha'),
        entry('b', 'p2', [session('sb')], {}, 'beta'),
      ],
      { child: 'plan_approval' }
    )
    expect(result.needsUser.map(row => row.name)).toEqual(['child'])
    expect(
      result.groups.map(group => [group.label, group.rows.map(r => r.name)])
    ).toEqual([
      ['alpha', ['A']],
      ['beta', ['B']],
    ])
    expect([result.done, result.total]).toEqual([1, 2])
  })

  it('joins an item without a worktree to the one project of that name', () => {
    const { groups } = view(
      [item({ name: 'later', state: 'waiting' }), item({ project: 'other' })],
      [entry('a', 'p1', [session('s')], {}, 'alpha')]
    )
    expect(groups.map(g => [g.key, g.rows.length, g.ambiguous])).toEqual([
      ['p1', 2, false],
      ['name:other', 1, false],
    ])
  })

  it('keeps two projects with the same name apart', () => {
    const { groups } = view(
      [item({ state: 'waiting' })],
      [
        entry('a', 'p1', [session('s1')], {}, 'alpha'),
        entry('b', 'p2', [session('s2')], {}, 'alpha'),
      ]
    )
    expect(groups.map(g => [g.key, g.ambiguous])).toEqual([
      ['name:alpha', true],
      ['p1', true],
      ['p2', true],
    ])
  })
})
