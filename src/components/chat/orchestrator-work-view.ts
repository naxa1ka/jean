import type { RemoteSubSession } from '@/services/chat'
import type { Session } from '@/types/chat'
import type {
  OrchestratorWork,
  OrchestratorWorkItem,
  WorkState,
} from '@/types/orchestrator-work'
import type { Worktree } from '@/types/projects'
import {
  isActionableWaitingStatus,
  statusConfig,
  type SessionStatus,
} from './session-card-utils'

/** A worktree that an orchestrator works with, with its current sessions. */
export interface WorkSource {
  worktree: Worktree
  projectName: string
  /** The orchestrator's own worktree, which also holds its own chats */
  own: boolean
  sessions: readonly Session[]
  /** Children get a row of their own when no item names them */
  isChild: (session: Session) => boolean
}

export interface WorkRow {
  key: string
  name: string
  state: WorkState
  projectName: string
  prUrl: string | null
  /** `elapsed`: start of the live run. `ago`: last change of the session. */
  time: { kind: 'elapsed' | 'ago'; at: number } | null
  /** Chat to open; null when there is none (any more) */
  target: { worktree: Worktree; sessionId: string } | null
}

export interface WorkGroup {
  key: string
  label: string
  /** Another group has the same label: show where this project is */
  ambiguous: boolean
  rows: WorkRow[]
}

export interface WorkView {
  rows: WorkRow[]
  /** Rows that need the user, out of their project groups */
  needsUser: WorkRow[]
  groups: WorkGroup[]
  /** Saved states only, so the count changes when the orchestrator says so */
  done: number
  total: number
}

/** `url` when it is a plain https link, else null. */
export function httpsUrl(url: string | null | undefined): string | null {
  if (!url) return null
  try {
    return new URL(url).protocol === 'https:' ? url : null
  } catch {
    return null
  }
}

/**
 * Merge the saved answer with live session lists and with the sessions that
 * the open chat started in worktrees that the answer does not have.
 */
export function workSources({
  projectId,
  work,
  liveSessions,
  remote = [],
  projectNameOf = () => undefined,
}: {
  projectId: string
  work: OrchestratorWork
  /** By worktree id. A list that is not loaded uses the answer's sessions. */
  liveSessions?: ReadonlyMap<string, readonly Session[]>
  remote?: readonly RemoteSubSession[]
  projectNameOf?: (projectId: string) => string | undefined
}): WorkSource[] {
  const remoteIds = new Set(remote.map(({ session }) => session.id))
  const sources = work.worktrees.map(
    ({ worktree, projectName, sessions }): WorkSource => {
      const own = worktree.project_id === projectId
      const linked = worktree.orchestrator_id === projectId
      const ownChildren = new Set(own ? sessions.map(s => s.id) : [])
      return {
        worktree,
        projectName,
        own,
        sessions: worktree.archived_at
          ? []
          : (liveSessions?.get(worktree.id) ?? sessions).filter(
              session => !session.archived_at
            ),
        isChild: session =>
          own
            ? ownChildren.has(session.id)
            : linked || remoteIds.has(session.id),
      }
    }
  )
  const known = new Set(sources.map(source => source.worktree.id))
  const extra = new Map<string, WorkSource & { sessions: Session[] }>()
  for (const { session, worktree } of remote) {
    if (known.has(worktree.id)) continue
    const source = extra.get(worktree.id)
    if (source) source.sessions.push(session)
    else {
      extra.set(worktree.id, {
        worktree,
        projectName: projectNameOf(worktree.project_id) ?? worktree.name,
        own: false,
        sessions: [session],
        isChild: () => true,
      })
    }
  }
  return [...sources, ...extra.values()]
}

function isRunning(status: SessionStatus): boolean {
  return statusConfig[status].indicatorStatus === 'running'
}

/** What the session itself says; null when it does not work and is not stuck. */
function liveState(session: Session, status: SessionStatus): WorkState | null {
  if (isActionableWaitingStatus(status)) return 'needs_user'
  // A scheduled session goes on by itself.
  if (isRunning(status) || status === 'scheduled') return 'running'
  const rejected =
    session.last_run_status === 'cancelled' &&
    session.last_run_provider_rejected
  return rejected || session.last_run_status === 'crashed' ? 'failed' : null
}

/** The state of a session, with what the orchestrator saved about it. */
function workState(
  session: Session,
  status: SessionStatus,
  saved?: WorkState
): WorkState {
  // A session that stopped is in review until somebody says what that means.
  const resting = saved && saved !== 'running' ? saved : 'review'
  return liveState(session, status) ?? resting
}

/** Each new worktree has a "Session 1" that nobody used. */
function isUnused(session: Session, status: SessionStatus): boolean {
  return (
    status === 'idle' &&
    !session.last_run_status &&
    session.last_run_started_at === undefined &&
    session.last_message_at === undefined &&
    !session.message_count
  )
}

/**
 * The state of a child that no item names; null when nobody used it. The
 * orchestrator line on a project page counts with it, so that it agrees with
 * the work tree.
 */
export function childWorkState(
  session: Session,
  status: SessionStatus
): WorkState | null {
  return isUnused(session, status) ? null : workState(session, status)
}

/** Rows and groups of the work panel. Pure: all live state comes in. */
export function buildWorkView(
  items: readonly OrchestratorWorkItem[],
  sources: readonly WorkSource[],
  statusOf: (session: Session) => SessionStatus
): WorkView {
  const urgency = (session: Session): number => {
    const state = liveState(session, statusOf(session))
    return state === 'needs_user' ? 0 : state === 'running' ? 1 : 2
  }

  const makeRow = (
    row: Pick<WorkRow, 'key' | 'name'>,
    saved: OrchestratorWorkItem | null,
    source: WorkSource | undefined,
    session: Session | undefined,
    fallbackSessionId?: string
  ): WorkRow => {
    const status = session && statusOf(session)
    const sessionId = session?.id ?? fallbackSessionId
    return {
      ...row,
      state:
        session && status
          ? workState(session, status, saved?.state)
          : (saved?.state ?? 'review'),
      projectName: source?.projectName ?? saved?.project ?? '',
      prUrl: httpsUrl(saved?.prUrl) ?? httpsUrl(source?.worktree.pr_url),
      time: !session
        ? null
        : status && isRunning(status)
          ? session.last_run_started_at === undefined
            ? null
            : { kind: 'elapsed', at: session.last_run_started_at }
          : { kind: 'ago', at: session.updated_at },
      target:
        source && sessionId && !source.worktree.archived_at
          ? { worktree: source.worktree, sessionId }
          : null,
    }
  }

  const placed: { row: WorkRow; source?: WorkSource }[] = []
  // Collected first, so that the order of the items does not matter.
  const namedSessions = new Set(items.flatMap(item => item.sessionId ?? []))
  const shownSessions = new Set(namedSessions)

  items.forEach((item, index) => {
    const row = { key: `item:${index}`, name: item.name }
    const ofWorktree = sources.find(s => s.worktree.id === item.worktreeId)
    if (item.sessionId) {
      // By session first: it can be in another worktree after a move.
      const source =
        sources.find(s => s.sessions.some(x => x.id === item.sessionId)) ??
        ofWorktree
      const session = source?.sessions.find(s => s.id === item.sessionId)
      placed.push({ row: makeRow(row, item, source, session), source })
      return
    }
    const covered = (ofWorktree?.sessions ?? []).filter(
      session =>
        // Another item names this session: it has its own row.
        !namedSessions.has(session.id) &&
        // The orchestrator's own chat is not work of the item.
        (!ofWorktree?.own || ofWorktree.isChild(session))
    )
    for (const session of covered) shownSessions.add(session.id)
    const [session] = covered
      .filter(s => !isUnused(s, statusOf(s)))
      .sort((a, b) => urgency(a) - urgency(b) || b.updated_at - a.updated_at)
    placed.push({
      row: makeRow(row, item, ofWorktree, session, covered[0]?.id),
      source: ofWorktree,
    })
  })

  for (const source of sources) {
    for (const session of source.sessions) {
      if (
        shownSessions.has(session.id) ||
        !source.isChild(session) ||
        !childWorkState(session, statusOf(session))
      ) {
        continue
      }
      shownSessions.add(session.id)
      const row = { key: `session:${session.id}`, name: session.name }
      placed.push({ row: makeRow(row, null, source, session), source })
    }
  }

  const projectIdsByName = new Map<string, Set<string>>()
  for (const { worktree, projectName } of sources) {
    const ids = projectIdsByName.get(projectName) ?? new Set()
    projectIdsByName.set(projectName, ids.add(worktree.project_id))
  }
  const groupKey = (row: WorkRow, source?: WorkSource): string => {
    if (source) return source.worktree.project_id
    const ids = [...(projectIdsByName.get(row.projectName) ?? [])]
    return ids.length === 1 && ids[0] ? ids[0] : `name:${row.projectName}`
  }

  const groups = new Map<string, WorkGroup>()
  for (const { row, source } of placed) {
    if (row.state === 'needs_user') continue
    const key = groupKey(row, source)
    const group = groups.get(key)
    if (group) group.rows.push(row)
    else {
      const label = row.projectName
      groups.set(key, { key, label, ambiguous: false, rows: [row] })
    }
  }
  const all = [...groups.values()]
  const rows = placed.map(({ row }) => row)
  return {
    rows,
    needsUser: rows.filter(row => row.state === 'needs_user'),
    groups: all.map(group => ({
      ...group,
      ambiguous: all.some(g => g !== group && g.label === group.label),
    })),
    done: items.filter(item => item.state === 'done').length,
    total: items.length,
  }
}
