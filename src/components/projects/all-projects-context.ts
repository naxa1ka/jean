import { createContext } from 'react'
import type { Project } from '@/types/projects'

/**
 * The unfiltered project list, read once by the sidebar. Rows take it from here:
 * each `useProjects()` also refetches when a server connects or disconnects.
 */
export const AllProjectsContext = createContext<readonly Project[]>([])
