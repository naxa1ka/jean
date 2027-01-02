import type { Session } from '@/types/chat'
import type { WorkState } from '@/types/orchestrator-work'
import {
  isBaseSession,
  isOrchestratorProject,
  type Project,
  type Worktree,
} from '@/types/projects'

/**
 * The orchestrator a worktree is linked to. Undefined when it has no link, or
 * when the orchestrator is gone or not loaded: such a worktree shows as normal.
 * Same rule as `OrchestratorFor` in Go.
 */
export function orchestratorOf(
  worktree: Pick<Worktree, 'orchestrator_id'>,
  projects: readonly Project[] = []
): Project | undefined {
  const id = worktree.orchestrator_id
  if (!id) return undefined
  return projects.find(
    project => project.id === id && isOrchestratorProject(project)
  )
}

/** The worktrees that project lists show. The others belong to an orchestrator. */
export function listedWorktrees<T extends Pick<Worktree, 'orchestrator_id'>>(
  worktrees: readonly T[],
  projects?: readonly Project[]
): T[] {
  return worktrees.filter(worktree => !orchestratorOf(worktree, projects))
}

/** What blocks a project removal, for the remove menus. */
export function blockingWorktrees(
  worktrees: readonly Worktree[],
  projects?: readonly Project[]
): { total: number; hidden: number } {
  // The permanent base session does not block project removal
  const blocking = worktrees.filter(worktree => !isBaseSession(worktree))
  return {
    total: blocking.length,
    hidden: blocking.length - listedWorktrees(blocking, projects).length,
  }
}

const count = (n: number, noun: string) => `${n} ${noun}${n === 1 ? '' : 's'}`

export function blockingWorktreesLabel(total: number, hidden: number): string {
  const label = count(total, 'worktree')
  return hidden > 0 ? `${label}, ${hidden} in orchestrators` : label
}

export interface OrchestratorLine {
  orchestrator: Project
  sessions: number
  inReview: number
}

/** One line per orchestrator with a worktree here, in project list order. */
export function orchestratorLines({
  worktrees,
  projects = [],
  sessionsOf,
  stateOf,
}: {
  worktrees: readonly Worktree[]
  projects?: readonly Project[]
  sessionsOf: (worktreeId: string) => readonly Session[]
  /** Null for a session that nobody used: it does not count */
  stateOf: (session: Session) => WorkState | null
}): OrchestratorLine[] {
  return projects.filter(isOrchestratorProject).flatMap(orchestrator => {
    const linked = worktrees.filter(
      worktree =>
        worktree.orchestrator_id === orchestrator.id && !worktree.archived_at
    )
    if (linked.length === 0) return []
    const states = linked
      .flatMap(worktree => sessionsOf(worktree.id))
      .filter(session => !session.archived_at)
      .flatMap(session => stateOf(session) ?? [])
    return [
      {
        orchestrator,
        sessions: states.length,
        inReview: states.filter(state => state === 'review').length,
      },
    ]
  })
}

export function orchestratorLineSummary(
  line: Pick<OrchestratorLine, 'sessions' | 'inReview'>
): string {
  return `${count(line.sessions, 'session')}, ${line.inReview} in review`
}

/**
 * Queued auto-opens that the canvas can open now, in queue order. Pass all
 * ready worktrees: a click on a child must open it, although no list shows it.
 */
export function autoOpenWorktrees(
  queuedIds: Iterable<string>,
  readyWorktrees: readonly Worktree[]
): Worktree[] {
  const byId = new Map(readyWorktrees.map(worktree => [worktree.id, worktree]))
  return [...queuedIds].flatMap(id => byId.get(id) ?? [])
}

/** The worktree to close, also when no list shows it. The base never closes. */
export function closableWorktree(
  worktrees: readonly Worktree[],
  worktreeId: string
): Worktree | undefined {
  return worktrees.find(
    worktree => worktree.id === worktreeId && !isBaseSession(worktree)
  )
}
