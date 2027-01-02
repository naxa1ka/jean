import { useCallback, useMemo, useState } from 'react'
import { useQueries } from '@tanstack/react-query'
import {
  ChevronLeft,
  ChevronRight,
  ChevronUp,
  ListChecks,
} from '@/components/icons/reicon'
import { BottomSheet } from '@/components/ui/bottom-sheet'
import { StatusIndicator } from '@/components/ui/status-indicator'
import { useVisibilityAwareTicker } from '@/hooks/useVisibilityAwareTicker'
import { openExternal } from '@/lib/platform'
import { formatRelative } from '@/lib/relative-time'
import { cn } from '@/lib/utils'
import { useRemoteSubSessions, worktreeSessionsQuery } from '@/services/chat'
import { useOrchestratorWork } from '@/services/orchestrator-work'
import { useProjects } from '@/services/projects'
import { useChatStore } from '@/store/chat-store'
import { useSubSessionStore } from '@/store/sub-session-store'
import type { Session, WorktreeSessions } from '@/types/chat'
import type { WorkState } from '@/types/orchestrator-work'
import type { Worktree } from '@/types/projects'
import { formatAgentElapsed } from './AgentWidget'
import { COMPOSER_SURFACE_CLASS } from './composer-surface'
import { useCanvasStoreState } from './hooks/useCanvasStoreState'
import { openSessionInWorktree } from './open-session'
import {
  buildWorkView,
  workSources,
  type WorkRow,
  type WorkView,
} from './orchestrator-work-view'
import {
  createSessionCardDataCache,
  statusConfig,
  type SessionStatus,
} from './session-card-utils'

interface OrchestratorWorkProps {
  /** The orchestrator */
  projectId: string
  /** Its open chat */
  leadId: string
  worktreeId: string
  className?: string
}

const STATE_STYLE: Record<WorkState, { label: string; status: SessionStatus }> =
  {
    waiting: { label: 'Waiting', status: 'idle' },
    running: { label: 'Running', status: 'vibing' },
    review: { label: 'Review', status: 'review' },
    needs_user: { label: 'Needs you', status: 'waiting' },
    done: { label: 'Done', status: 'completed' },
    failed: { label: 'Failed', status: 'crashed' },
  }

const NO_WORKTREES: Worktree[] = []

/** Session lists of the worktrees, from the cache that every list uses. */
function useLiveSessions(
  worktrees: Worktree[]
): ReadonlyMap<string, readonly Session[]> {
  const combine = useCallback(
    (results: { data?: WorktreeSessions }[]) =>
      new Map(
        worktrees.flatMap((worktree, index) => {
          const sessions = results[index]?.data?.sessions
          return sessions ? [[worktree.id, sessions] as const] : []
        })
      ),
    [worktrees]
  )
  return useQueries({ queries: worktrees.map(worktreeSessionsQuery), combine })
}

function useWorkView({
  projectId,
  leadId,
  worktreeId,
}: OrchestratorWorkProps): WorkView {
  const { data: work } = useOrchestratorWork(projectId)
  const { data: projects } = useProjects()
  const remote = useRemoteSubSessions(leadId, worktreeId)
  const worktrees = useMemo(
    () =>
      work?.worktrees
        .map(entry => entry.worktree)
        .filter(worktree => !worktree.archived_at) ?? NO_WORKTREES,
    [work]
  )
  const liveSessions = useLiveSessions(worktrees)
  const storeState = useCanvasStoreState()
  const cache = useMemo(() => createSessionCardDataCache(), [])
  const sources = useMemo(
    () =>
      workSources({
        projectId,
        work: work ?? { items: [], worktrees: [] },
        liveSessions,
        remote,
        projectNameOf: id => projects.find(p => p.id === id)?.name,
      }),
    [projectId, work, liveSessions, remote, projects]
  )
  return useMemo(
    () =>
      buildWorkView(
        work?.items ?? [],
        sources,
        session => cache(session, storeState).status
      ),
    [work, sources, cache, storeState]
  )
}

/** Ticks on its own so the per-second update stays inside this leaf. */
function Elapsed({ startedAt }: { startedAt: number }) {
  const [now, setNow] = useState(() => Date.now())
  const tick = useCallback(() => setNow(Date.now()), [])
  useVisibilityAwareTicker(true, tick)
  return <>{formatAgentElapsed(now - startedAt * 1000)}</>
}

function WorkRowItem({
  row,
  showProject,
  onOpen,
}: {
  row: WorkRow
  showProject: boolean
  onOpen: (target: NonNullable<WorkRow['target']>) => void
}) {
  const { name, state, time, target, prUrl } = row
  const { label, status } = STATE_STYLE[state]
  const config = statusConfig[status]
  return (
    <li className="flex min-w-0 items-center rounded-md border border-border/40 bg-muted/20 text-xs">
      <button
        type="button"
        disabled={!target}
        onClick={() => target && onOpen(target)}
        data-testid="work-row"
        className="block min-w-0 flex-1 rounded-md px-2.5 py-2 text-left transition-colors enabled:hover:bg-muted/40 focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring"
      >
        <span className="flex min-w-0 items-center gap-2">
          <StatusIndicator
            status={config.indicatorStatus}
            shape={config.indicatorShape}
            className="h-2 w-2 shrink-0"
          />
          <span className="truncate font-medium text-foreground">{name}</span>
        </span>
        <span className="mt-1 flex min-w-0 gap-1 pl-4 text-muted-foreground tabular-nums">
          <span className="shrink-0">{label}</span>
          {time && (
            <span className="shrink-0">
              ·{' '}
              {time.kind === 'elapsed' ? (
                <Elapsed startedAt={time.at} />
              ) : (
                formatRelative(time.at)
              )}
            </span>
          )}
          {showProject && <span className="truncate">· {row.projectName}</span>}
        </span>
      </button>
      {prUrl && (
        <button
          type="button"
          aria-label={`Open the pull request of ${name}`}
          onClick={() => void openExternal(prUrl)}
          className="mr-1 shrink-0 rounded px-2 py-2 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring"
        >
          PR
        </button>
      )}
    </li>
  )
}

function WorkSection({
  label,
  hint,
  rows,
  showProject = false,
  onOpen,
}: {
  label: string
  hint?: string
  rows: WorkRow[]
  showProject?: boolean
  onOpen: (target: NonNullable<WorkRow['target']>) => void
}) {
  return (
    <section aria-label={label}>
      <h3 className="flex min-w-0 items-baseline gap-1.5 px-1 pt-2 pb-1 text-xs font-medium text-muted-foreground">
        <span className="max-w-full shrink-0 truncate">{label}</span>
        {hint && (
          <span className="truncate font-normal opacity-70" title={hint}>
            {hint}
          </span>
        )}
      </h3>
      <ul className="flex flex-col gap-1.5">
        {rows.map(row => (
          <WorkRowItem
            key={row.key}
            row={row}
            showProject={showProject}
            onOpen={onOpen}
          />
        ))}
      </ul>
    </section>
  )
}

function WorkList({
  view,
  worktreeId,
  onOpened,
}: {
  view: WorkView
  worktreeId: string
  onOpened?: () => void
}) {
  const { data: projects } = useProjects()
  const open = ({ worktree, sessionId }: NonNullable<WorkRow['target']>) => {
    // A tab switch in the open worktree; elsewhere it opens that worktree.
    if (worktree.id === worktreeId) {
      useChatStore.getState().setActiveSession(worktreeId, sessionId)
    } else openSessionInWorktree(worktree, sessionId)
    onOpened?.()
  }
  return (
    <>
      {view.needsUser.length > 0 && (
        <WorkSection
          label="Needs you"
          rows={view.needsUser}
          showProject
          onOpen={open}
        />
      )}
      {view.groups.map(group => (
        <WorkSection
          key={group.key}
          label={group.label}
          hint={
            group.ambiguous
              ? projects.find(p => p.id === group.key)?.path
              : undefined
          }
          rows={group.rows}
          onOpen={open}
        />
      ))}
    </>
  )
}

/**
 * All work of an orchestrator, docked beside its chat. It takes the place of
 * the sub-session panel there. Nothing while there is no work.
 */
export function OrchestratorWorkPanel(props: OrchestratorWorkProps) {
  const { projectId, worktreeId, className } = props
  const view = useWorkView(props)
  const hidden = useSubSessionStore(state =>
    state.hiddenWorkProjectIds.has(projectId)
  )
  if (view.rows.length === 0) return null
  const toggle = () => useSubSessionStore.getState().toggleWorkHidden(projectId)

  if (hidden) {
    return (
      <aside
        aria-label="Work"
        className={cn(
          'w-8 shrink-0 flex-col items-center gap-2 border-l border-border/30 py-2',
          className
        )}
      >
        <button
          type="button"
          aria-label="Show work"
          title="Show work"
          onClick={toggle}
          className="rounded p-1 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
        >
          <ChevronLeft className="size-3.5" />
        </button>
        {view.needsUser.length > 0 && (
          <StatusIndicator
            status="waiting"
            shape="diamond"
            label="Needs you"
            className="h-2 w-2"
          />
        )}
      </aside>
    )
  }

  return (
    <aside
      aria-label="Work"
      className={cn(
        'w-64 shrink-0 flex-col overflow-y-auto border-l border-border/30 px-2 py-2',
        className
      )}
    >
      <div className="flex items-center gap-2 px-1 text-xs text-muted-foreground">
        <span className="font-medium">Work</span>
        {view.total > 0 && (
          <span className="tabular-nums">
            {view.done}/{view.total} done
          </span>
        )}
        <button
          type="button"
          aria-label="Hide work"
          title="Hide work"
          onClick={toggle}
          className="ml-auto rounded p-0.5 transition-colors hover:bg-muted hover:text-foreground"
        >
          <ChevronRight className="size-3.5" />
        </button>
      </div>
      <WorkList view={view} worktreeId={worktreeId} />
    </aside>
  )
}

/**
 * The same work as one line above the composer, for chats too narrow for the
 * docked panel. It opens the list in a sheet.
 */
export function OrchestratorWorkStrip(props: OrchestratorWorkProps) {
  const view = useWorkView(props)
  const [open, setOpen] = useState(false)
  if (view.rows.length === 0) return null
  const running = view.rows.filter(row => row.state === 'running').length
  const summary = [
    view.needsUser.length > 0 && `${view.needsUser.length} needs you`,
    running > 0 && `${running} running`,
    view.total > 0 && `${view.done}/${view.total} done`,
  ].filter(Boolean)

  return (
    <div className={props.className} data-testid="orchestrator-work-strip">
      <button
        type="button"
        aria-haspopup="dialog"
        onClick={() => setOpen(true)}
        className={cn(
          'flex w-full min-w-0 items-center gap-2 px-3 py-1.5 text-left text-xs text-muted-foreground select-none hover:bg-muted/50 sm:rounded-lg',
          COMPOSER_SURFACE_CLASS
        )}
      >
        <ListChecks className="size-4 shrink-0" />
        <span className="font-medium">Work</span>
        <span className="truncate tabular-nums">
          {summary.length > 0 ? summary.join(' · ') : view.rows.length}
        </span>
        <ChevronUp className="ml-auto size-3.5 shrink-0" />
      </button>
      <BottomSheet
        open={open}
        onOpenChange={setOpen}
        title="Work"
        description="Work items and chats of this orchestrator"
      >
        <WorkList
          view={view}
          worktreeId={props.worktreeId}
          onOpened={() => setOpen(false)}
        />
      </BottomSheet>
    </div>
  )
}
