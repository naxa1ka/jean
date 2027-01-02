import { useQueryClient } from '@tanstack/react-query'
import { ServerTag } from '@/components/projects/ServerTag'
import { compactRowClass } from '@/components/worktree/compact-list'
import {
  orchestratorLineSummary,
  type OrchestratorLine,
} from '@/lib/orchestrator-worktrees'
import { openServerProject } from '@/services/projects'

/** The worktrees of orchestrators, as one line for each orchestrator. */
export function CanvasOrchestratorLines({
  lines,
  showServer,
}: {
  lines: readonly OrchestratorLine[]
  showServer: boolean
}) {
  const queryClient = useQueryClient()
  if (lines.length === 0) return null
  return (
    <ul aria-label="Orchestrators" className="px-2 pt-2 md:px-4">
      {lines.map(line => (
        <li key={line.orchestrator.id}>
          <button
            type="button"
            className={compactRowClass(false, false, false)}
            onClick={() => openServerProject(line.orchestrator.id, queryClient)}
          >
            <span className="flex min-w-0 whitespace-pre">
              <span className="truncate">{line.orchestrator.name}</span>
              <span className="shrink-0 text-muted-foreground">
                {`: ${orchestratorLineSummary(line)}`}
              </span>
            </span>
            {showServer && (
              <ServerTag
                project={line.orchestrator}
                className="ml-auto text-xs"
              />
            )}
          </button>
        </li>
      ))}
    </ul>
  )
}
