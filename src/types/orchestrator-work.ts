import type { Session } from './chat'
import type { Worktree } from './projects'

export type WorkState =
  | 'waiting'
  | 'running'
  | 'review'
  | 'needs_user'
  | 'done'
  | 'failed'

/** One piece of work that an orchestrator tracks (`set_work_items`). */
export interface OrchestratorWorkItem {
  name: string
  /** Project name to show, not an id */
  project: string
  state: WorkState
  worktreeId?: string
  /** Without it, the item covers all sessions of the worktree */
  sessionId?: string
  prUrl?: string
}

export interface OrchestratorWorktree {
  worktree: Worktree
  projectName: string
  /** The orchestrator's own worktree lists only its child sessions */
  sessions: Session[]
}

/** Result of `get_orchestrator_work`. */
export interface OrchestratorWork {
  items: OrchestratorWorkItem[]
  worktrees: OrchestratorWorktree[]
}
