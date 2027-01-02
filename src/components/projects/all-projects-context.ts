import { createContext } from 'react'
import type { Project } from '@/types/projects'

/**
 * The unfiltered project list, read once by the sidebar, for the rule that hides
 * the worktrees of an orchestrator. Do not add a `useProjects()` per row for it:
 * each one also refetches when a server connects or disconnects.
 */
export const AllProjectsContext = createContext<readonly Project[]>([])
