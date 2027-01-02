import { useState, type FormEvent } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { Pencil, Plus, Trash2 } from '@/components/icons/reicon'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { useIsMobile } from '@/hooks/use-mobile'
import { hasLocalMachine } from '@/lib/mobile-shell'
import {
  useServerConnectionSnapshots,
  type ServerConnectionSnapshot,
} from '@/lib/server-connections'
import { cn } from '@/lib/utils'
import {
  openServerProject,
  useCreateOrchestrator,
  useRemoveOrchestrator,
  useUpdateProjectSettings,
} from '@/services/projects'
import { useProjectsStore } from '@/store/projects-store'
import { closeLeftSidebarOnMobile } from '@/store/ui-store'
import type { Project } from '@/types/projects'
import { LOCAL_SERVER_ID } from '@/types/server-resource'
import { DisclosureChevron } from '../DisclosureChevron'
import {
  SECTION_HEADER_CLASS,
  SECTION_LABEL_CLASS,
  SECTION_TOGGLE_CLASS,
} from '../section-header'
import { ALL_SERVERS, projectServerId } from '../server-filter'
import { OrchestratorWorkMark } from './OrchestratorWorkMark'

/** Backend limit (orcMaxNameLength). */
const MAX_NAME_LENGTH = 100

const iconButtonClass =
  'flex size-6 shrink-0 items-center justify-center rounded text-muted-foreground transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring'

/**
 * Jean that stores a new orchestrator: this one (web: the serving Jean). The
 * phone app has no local Jean, so it uses the first connected remote.
 */
function createServerId(
  snapshots: ReadonlyMap<string, ServerConnectionSnapshot>
): string | null {
  if (hasLocalMachine()) return LOCAL_SERVER_ID
  for (const snapshot of snapshots.values()) {
    if (snapshot.status === 'online') return snapshot.serverId
  }
  return null
}

function NameForm({
  initialName,
  submitLabel,
  pending,
  onSubmit,
  onCancel,
}: {
  initialName: string
  submitLabel: string
  pending: boolean
  onSubmit: (name: string) => void
  onCancel: () => void
}) {
  const [name, setName] = useState(initialName)
  const trimmed = name.trim()
  const handleSubmit = (event: FormEvent) => {
    event.preventDefault()
    if (trimmed && !pending) onSubmit(trimmed)
  }
  return (
    <form onSubmit={handleSubmit} className="flex flex-col gap-4">
      <Input
        aria-label="Orchestrator name"
        placeholder="e.g. Release 2.0"
        value={name}
        maxLength={MAX_NAME_LENGTH}
        onChange={event => setName(event.target.value)}
        className="text-base md:text-sm"
      />
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onCancel}>
          Cancel
        </Button>
        <Button type="submit" disabled={!trimmed || pending}>
          {submitLabel}
        </Button>
      </DialogFooter>
    </form>
  )
}

interface OrchestratorsListProps {
  /** Orchestrator projects only, in project list order */
  orchestrators: Project[]
}

/** Orchestrators section at the top of the Workspace view. */
export function OrchestratorsList({ orchestrators }: OrchestratorsListProps) {
  const queryClient = useQueryClient()
  const isMobile = useIsMobile()
  const selectedProjectId = useProjectsStore(state => state.selectedProjectId)
  const collapsed = useProjectsStore(
    state => state.sidebarSectionCollapsed.orchestrators ?? false
  )
  const targetServerId = createServerId(useServerConnectionSnapshots())
  const createOrchestrator = useCreateOrchestrator()
  const removeOrchestrator = useRemoveOrchestrator()
  const updateSettings = useUpdateProjectSettings()
  // 'new' asks for the name of a new one; a project renames it.
  const [naming, setNaming] = useState<'new' | Project | null>(null)
  const [removing, setRemoving] = useState<Project | null>(null)
  const renaming = naming === 'new' ? null : naming

  const handleOpen = (project: Project) => {
    openServerProject(project.id, queryClient)
    closeLeftSidebarOnMobile()
  }

  const handleCreate = (name: string) => {
    if (!targetServerId) return
    createOrchestrator.mutate(
      { name, serverId: targetServerId },
      {
        onSuccess: project => {
          setNaming(null)
          // Show the new row: open the section and drop a filter that hides it.
          const store = useProjectsStore.getState()
          store.setSidebarSectionCollapsed('orchestrators', false)
          const filter = store.sidebarServerFilter ?? ALL_SERVERS
          if (filter !== ALL_SERVERS && filter !== projectServerId(project)) {
            store.setSidebarServerFilter(ALL_SERVERS)
          }
          closeLeftSidebarOnMobile()
        },
      }
    )
  }

  const handleRename = (project: Project, name: string) => {
    if (name === project.name) {
      setNaming(null)
      return
    }
    updateSettings.mutate(
      { projectId: project.id, name },
      { onSuccess: () => setNaming(null) }
    )
  }

  return (
    <>
      <div className="py-1">
        <div className={SECTION_HEADER_CLASS}>
          <span className={SECTION_LABEL_CLASS}>Orchestrators</span>
          <span className="flex items-center gap-1">
            <Tooltip>
              <TooltipTrigger asChild>
                <button
                  type="button"
                  className={cn(
                    SECTION_TOGGLE_CLASS,
                    'relative pointer-coarse:after:absolute pointer-coarse:after:-inset-2 disabled:pointer-events-none disabled:opacity-25'
                  )}
                  onClick={() => setNaming('new')}
                  disabled={!targetServerId}
                  aria-label="New orchestrator"
                >
                  <Plus className="size-3.5" />
                </button>
              </TooltipTrigger>
              <TooltipContent>New orchestrator</TooltipContent>
            </Tooltip>
            {orchestrators.length > 0 && (
              <button
                type="button"
                className={SECTION_TOGGLE_CLASS}
                onClick={() =>
                  useProjectsStore
                    .getState()
                    .setSidebarSectionCollapsed('orchestrators', !collapsed)
                }
                aria-label={
                  collapsed ? 'Show orchestrators' : 'Hide orchestrators'
                }
                aria-expanded={!collapsed}
              >
                <DisclosureChevron open={!collapsed} />
              </button>
            )}
          </span>
        </div>
        {!collapsed && orchestrators.length > 0 && (
          <ul
            aria-label="Orchestrators"
            className="flex flex-col gap-px px-2 pb-1"
          >
            {orchestrators.map(project => (
              <li key={project.id} className="group relative">
                <button
                  type="button"
                  onClick={() => handleOpen(project)}
                  className={cn(
                    'flex w-full items-center rounded-md px-3 py-1.5 pr-16 text-left transition-colors hover:bg-muted/50',
                    selectedProjectId === project.id && 'bg-muted'
                  )}
                >
                  <span className="truncate text-[13px]">{project.name}</span>
                  <OrchestratorWorkMark projectId={project.id} />
                </button>
                {/* Touch devices cannot hover, so keep actions visible there. */}
                <div
                  className={cn(
                    'absolute right-1.5 top-1/2 flex -translate-y-1/2 gap-0.5 opacity-0 transition-opacity focus-within:opacity-100 group-hover:opacity-100 pointer-coarse:opacity-100',
                    isMobile && 'opacity-100'
                  )}
                >
                  <button
                    type="button"
                    className={iconButtonClass}
                    onClick={() => setNaming(project)}
                    aria-label={`Rename ${project.name}`}
                  >
                    <Pencil className="size-3" />
                  </button>
                  <button
                    type="button"
                    className={iconButtonClass}
                    onClick={() => setRemoving(project)}
                    aria-label={`Remove ${project.name}`}
                  >
                    <Trash2 className="size-3" />
                  </button>
                </div>
              </li>
            ))}
          </ul>
        )}
      </div>
      <Dialog
        open={naming !== null}
        onOpenChange={open => !open && setNaming(null)}
      >
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>
              {renaming ? 'Rename orchestrator' : 'New orchestrator'}
            </DialogTitle>
            <DialogDescription>
              {renaming
                ? 'Its chat and its worktrees stay as they are.'
                : 'A chat that leads work in your projects.'}
            </DialogDescription>
          </DialogHeader>
          {naming && (
            <NameForm
              initialName={renaming?.name ?? ''}
              submitLabel={renaming ? 'Rename' : 'Create'}
              pending={createOrchestrator.isPending || updateSettings.isPending}
              onSubmit={name =>
                renaming ? handleRename(renaming, name) : handleCreate(name)
              }
              onCancel={() => setNaming(null)}
            />
          )}
        </DialogContent>
      </Dialog>
      <AlertDialog
        open={removing !== null}
        onOpenChange={open => !open && setRemoving(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Remove {removing?.name}?</AlertDialogTitle>
            <AlertDialogDescription>
              This removes the orchestrator, its own chat and its folder. The
              worktrees and child sessions that it started stay, and show in
              their projects.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              onClick={() => removing && removeOrchestrator.mutate(removing.id)}
            >
              Remove
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}
