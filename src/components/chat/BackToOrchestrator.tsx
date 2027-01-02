import { useQueryClient } from '@tanstack/react-query'
import { ArrowLeft } from '@/components/icons/reicon'
import { cn } from '@/lib/utils'
import { openServerProject, useProjects } from '@/services/projects'
import { isOrchestratorProject } from '@/types/projects'

/**
 * Header link from a child chat to the orchestrator that leads it. Nothing
 * when the orchestrator is gone.
 */
export function BackToOrchestrator({
  orchestratorId,
  className,
}: {
  orchestratorId: string
  className?: string
}) {
  const queryClient = useQueryClient()
  const { data: projects } = useProjects()
  const orchestrator = projects.find(
    project => project.id === orchestratorId && isOrchestratorProject(project)
  )
  if (!orchestrator) return null
  const label = `Back to ${orchestrator.name}`
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      onClick={() => openServerProject(orchestrator.id, queryClient)}
      className={cn(
        'flex min-w-0 items-center gap-1 rounded-md text-xs text-muted-foreground transition-colors hover:text-foreground focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring',
        className
      )}
    >
      <ArrowLeft className="size-3.5 shrink-0" />
      <span className="truncate">{label}</span>
    </button>
  )
}
