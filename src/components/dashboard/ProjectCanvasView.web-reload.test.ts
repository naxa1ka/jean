import { readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'

describe('ProjectCanvasView web reload recovery', () => {
  const source = readFileSync(
    `${process.cwd()}/src/components/dashboard/ProjectCanvasView.tsx`,
    'utf8'
  )

  it('always opens the base chat of a machine or an orchestrator', () => {
    expect(source).toContain('const isScratch = isScratchProject(project)')
    expect(source).toMatch(
      /if \(!isScratch \|\| selectedWorktreeModal\) return\s+const base = readyWorktrees\.find\(isBaseSession\)\s+if \(base\) openWorktreeModal\(base\.id, base\.path\)/
    )
  })

  it('restores the open session modal and active session', () => {
    expect(source).toContain('consumeWebReloadState(projectId)')
    expect(source).toContain('setActiveSession(')
    expect(source).toContain('setSelectedWorktreeModal({')
  })
})
