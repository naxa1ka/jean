/**
 * Playwright test fixture that replaces the Jean backend with in-memory
 * handlers. It sets `window.__JEAN_E2E_MOCK__`, which `invoke()` and
 * `listen()` in src/lib/transport.ts use instead of the native bridge or
 * WebSocket, so the app runs as a connected web client.
 * Usage: import { test, expect } from '../fixtures/backend-mock'
 */

import { test as base, expect, type Locator, type Page } from '@playwright/test'
import { defaultResponses, sessionFixtures } from './invoke-handlers'

interface BackendMockFixtures {
  /** Page with the backend mock injected. Navigates to '/' automatically. */
  mockPage: Page
  /** Override specific command responses for this test. */
  responseOverrides: Record<string, unknown>
  /** Emit a backend event to the app, as the Go core does. */
  emitEvent: (event: string, payload: unknown) => Promise<void>
}

/**
 * Replace the backend in every document `page` loads. `mockPage` calls this
 * and opens '/'. Call it yourself when a test must add handlers before the
 * first load: a later `addInitScript` runs after this one and can replace
 * entries in `window.__JEAN_E2E_MOCK__.invokeHandlers`.
 */
export async function installBackendMock(
  page: Page,
  responseOverrides: Record<string, unknown> = {},
  options: {
    /**
     * Keep sessions in sessionStorage so they survive `page.reload()`, as
     * the Go core keeps them on disk.
     */
    persistSessions?: boolean
  } = {}
): Promise<void> {
  const responses = { ...defaultResponses, ...responseOverrides }

  // Keys explicitly overridden — these take precedence over dynamic handlers
  const overrideKeys = Object.keys(responseOverrides)

  await page.addInitScript(
    ({
      responseMap,
      overrideKeys,
      fixtures,
      persistSessions,
    }: {
      responseMap: Record<string, unknown>
      overrideKeys: string[]
      fixtures: typeof sessionFixtures
      persistSessions: boolean
    }) => {
      const overrideSet = new Set(overrideKeys)
      // Opt-in seed data, e.g. `/?fixture=delegation`
      const fixture =
        fixtures[new URLSearchParams(location.search).get('fixture') ?? '']

      // Session store for stateful handlers
      const SESSIONS_KEY = '__jean_e2e_sessions__'
      const sessionStore: Record<
        string,
        {
          sessions: Array<Record<string, unknown>>
          active_session_id: string | null
        }
      > = persistSessions
        ? JSON.parse(sessionStorage.getItem(SESSIONS_KEY) ?? '{}')
        : {}
      function saveSessions() {
        if (persistSessions) {
          sessionStorage.setItem(SESSIONS_KEY, JSON.stringify(sessionStore))
        }
      }
      const worktreeStore: Array<Record<string, unknown>> = Array.isArray(
        responseMap.list_worktrees
      )
        ? structuredClone(responseMap.list_worktrees)
        : []
      const projectStore: Array<Record<string, unknown>> = Array.isArray(
        responseMap.list_projects
      )
        ? structuredClone(responseMap.list_projects)
        : []

      function findProject(args?: Record<string, unknown>) {
        const projectId = args?.projectId ?? args?.project_id
        const project = projectStore.find(item => item.id === projectId)
        if (!project) throw new Error(`Project not found: ${projectId}`)
        return project
      }

      function projectGroups(project: Record<string, unknown>) {
        if (!Array.isArray(project.worktree_groups)) {
          project.worktree_groups = []
        }
        return project.worktree_groups as Array<{
          id: string
          name: string
          order: number
        }>
      }

      // Same rules as the backend: trim, max 60 chars, "Name (2)" dedupe
      function uniqueGroupName(
        groups: Array<{ id: string; name: string }>,
        rawName: unknown,
        ignoreId?: string
      ) {
        const base = String(rawName ?? '').trim()
        if (!base) throw new Error('Group name cannot be empty')
        if ([...base].length > 60)
          throw new Error('Group name cannot be longer than 60 characters')
        const taken = new Set(
          groups.filter(g => g.id !== ignoreId).map(g => g.name.toLowerCase())
        )
        let name = base
        for (let n = 2; taken.has(name.toLowerCase()); n++) {
          name = `${base} (${n})`
        }
        return name
      }

      // Like `reorder_worktrees`: order 1..n, base sessions stay 0, other
      // projects untouched
      function applyWorktreeOrder(projectId: unknown, worktreeIds: unknown) {
        if (!Array.isArray(worktreeIds)) return
        let nextOrder = 1
        for (const worktreeId of worktreeIds) {
          const worktree = worktreeStore.find(
            item => item.id === worktreeId && item.project_id === projectId
          )
          if (!worktree || worktree.session_type === 'base') continue
          worktree.order = nextOrder
          nextOrder += 1
        }
      }

      function getWorktreeStore(worktreeId: string) {
        if (!sessionStore[worktreeId]) {
          const seededWorktree = worktreeStore.find(
            worktree => worktree.id === worktreeId
          )
          const seed = [fixture, fixture?.other].find(
            entry => entry?.worktreeId === worktreeId
          )
          const seededSessions = seed
            ? structuredClone(seed.sessions)
            : Array.isArray(seededWorktree?.sessions)
              ? structuredClone(
                  seededWorktree.sessions as Record<string, unknown>[]
                )
              : []
          sessionStore[worktreeId] = {
            sessions: seededSessions,
            active_session_id:
              typeof seededSessions[0]?.id === 'string'
                ? seededSessions[0].id
                : null,
          }
        }
        return sessionStore[worktreeId]
      }

      // Commands that need dynamic responses based on args
      const dynamicHandlers: Record<
        string,
        (args?: Record<string, unknown>) => unknown
      > = {
        get_sessions: args => {
          const wid = (args?.worktreeId as string) ?? 'unknown'
          const store = getWorktreeStore(wid)
          return {
            worktree_id: wid,
            sessions: store.sessions,
            active_session_id: store.active_session_id,
            version: 2,
          }
        },
        list_worktrees: args => {
          const projectId = (args?.projectId ?? args?.project_id) as
            | string
            | undefined
          return structuredClone(
            worktreeStore
              .filter(
                worktree =>
                  projectId == null || worktree.project_id === projectId
              )
              .sort((a, b) => Number(a.order ?? 0) - Number(b.order ?? 0))
          )
        },
        list_projects: () => structuredClone(projectStore),
        create_worktree_group: args => {
          const groups = projectGroups(findProject(args))
          const group = {
            id: crypto.randomUUID(),
            name: uniqueGroupName(groups, args?.name),
            order: groups.length
              ? Math.max(...groups.map(g => g.order)) + 1
              : 0,
          }
          groups.push(group)
          return structuredClone(group)
        },
        rename_worktree_group: args => {
          const groups = projectGroups(findProject(args))
          const group = groups.find(g => g.id === args?.groupId)
          if (!group) throw new Error(`Group not found: ${args?.groupId}`)
          group.name = uniqueGroupName(groups, args?.name, group.id)
          return structuredClone(group)
        },
        delete_worktree_group: args => {
          const project = findProject(args)
          project.worktree_groups = projectGroups(project).filter(
            g => g.id !== args?.groupId
          )
          for (const worktree of worktreeStore) {
            if (
              worktree.project_id === project.id &&
              worktree.group_id === args?.groupId
            ) {
              worktree.group_id = null
            }
          }
          return null
        },
        reorder_worktree_groups: args => {
          const groups = projectGroups(findProject(args))
          const listed = [
            ...new Set(
              Array.isArray(args?.groupIds) ? (args.groupIds as string[]) : []
            ),
          ]
          const unlisted = groups
            .filter(g => !listed.includes(g.id))
            .sort((a, b) => a.order - b.order)
          for (const group of groups) {
            const index = listed.indexOf(group.id)
            group.order =
              index >= 0 ? index : listed.length + unlisted.indexOf(group)
          }
          return null
        },
        move_worktree_to_group: args => {
          const project = findProject(args)
          const groupId = (args?.groupId ?? null) as string | null
          if (
            groupId != null &&
            !projectGroups(project).some(g => g.id === groupId)
          ) {
            throw new Error(`Group not found: ${groupId}`)
          }
          const worktree = worktreeStore.find(
            item =>
              item.id === args?.worktreeId && item.project_id === project.id
          )
          if (!worktree)
            throw new Error(`Worktree not found: ${args?.worktreeId}`)
          worktree.group_id = groupId
          applyWorktreeOrder(project.id, args?.worktreeIds)
          return null
        },
        list_sub_session_worktrees: () =>
          structuredClone(
            worktreeStore.filter(w => w.id === fixture?.other?.worktreeId)
          ),
        reorder_worktrees: args => {
          const orderedIds = Array.isArray(args?.worktreeIds)
            ? (args.worktreeIds as string[])
            : []
          const orderById = new Map(
            orderedIds.map((worktreeId, index) => [worktreeId, index + 1])
          )

          for (const worktree of worktreeStore) {
            if (typeof worktree.id !== 'string') continue
            const nextOrder = orderById.get(worktree.id)
            if (nextOrder != null) {
              worktree.order = nextOrder
            }
          }

          return null
        },
        create_session: args => {
          const wid = (args?.worktreeId as string) ?? 'unknown'
          const store = getWorktreeStore(wid)
          const name =
            (args?.name as string) || `Session ${store.sessions.length + 1}`
          const session = {
            id: `session-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`,
            name,
            order: store.sessions.length,
            created_at: Date.now() / 1000,
            messages: [],
          }
          store.sessions.unshift(session)
          store.active_session_id = session.id
          saveSessions()
          return session
        },
        rename_session: args => {
          const wid = (args?.worktreeId as string) ?? 'unknown'
          const store = getWorktreeStore(wid)
          const session = store.sessions.find(s => s.id === args?.sessionId)
          if (session) {
            session.name = args?.newName as string
          }
          saveSessions()
          return null
        },
        set_active_session: args => {
          const wid = (args?.worktreeId as string) ?? 'unknown'
          const store = getWorktreeStore(wid)
          store.active_session_id = (args?.sessionId as string) ?? null
          saveSessions()
          return null
        },
        update_session_state: args => {
          const wid = (args?.worktreeId as string) ?? 'unknown'
          const store = getWorktreeStore(wid)
          const session = store.sessions.find(s => s.id === args?.sessionId)
          if (session && args?.enabledMcpServers !== undefined) {
            session.enabled_mcp_servers = args.enabledMcpServers
          }
          saveSessions()
          return null
        },
        set_session_model: args => {
          const wid = (args?.worktreeId as string) ?? 'unknown'
          const store = getWorktreeStore(wid)
          const session = store.sessions.find(s => s.id === args?.sessionId)
          if (session) {
            session.selected_model = args?.model as string
          }
          saveSessions()
          return null
        },
        get_session: args => {
          const wid = (args?.worktreeId as string) ?? 'unknown'
          const store = getWorktreeStore(wid)
          const session = store.sessions.find(s => s.id === args?.sessionId)
          return session
            ? structuredClone(session)
            : {
                id: args?.sessionId ?? 'unknown',
                name: 'Session',
                order: 0,
                created_at: Date.now() / 1000,
                messages: [],
              }
        },
        get_recent_worktrees: () => {
          // Every session of every worktree, as the Go core lists them.
          const items = worktreeStore.flatMap(worktree => {
            const project = projectStore.find(
              item => item.id === worktree.project_id
            )
            return getWorktreeStore(worktree.id as string).sessions.map(
              session => ({
                projectId: project?.id,
                projectName: project?.name,
                worktree,
                session,
                lastActivityAt: session.updated_at ?? session.created_at,
                added: 0,
                removed: 0,
              })
            )
          })
          return { items, total: items.length, failedWorktreeIds: [] }
        },
        send_chat_message: args =>
          // Like the Go core, resolve when the run ends: on this session's
          // chat:done, with the text streamed through chat:chunk.
          new Promise(resolve => {
            const sessionId = (args?.sessionId as string) ?? 'unknown'
            const emitter = (window as any).__JEAN_E2E_MOCK__
              .eventEmitter as EventTarget
            let content = ''
            const forSession = (e: Event) =>
              (e as CustomEvent).detail?.session_id === sessionId
            const onChunk = (e: Event) => {
              if (forSession(e))
                content += (e as CustomEvent).detail.content ?? ''
            }
            const onDone = (e: Event) => {
              if (!forSession(e)) return
              emitter.removeEventListener('chat:chunk', onChunk)
              emitter.removeEventListener('chat:done', onDone)
              resolve({
                id: `msg-${Date.now()}`,
                session_id: sessionId,
                role: 'assistant',
                content,
                content_blocks: [{ type: 'text', text: content }],
                timestamp: Math.floor(Date.now() / 1000),
                cost_usd: 0.001,
                duration_ms: 500,
                model: 'sonnet',
                tool_calls: [],
                cancelled: false,
              })
            }
            emitter.addEventListener('chat:chunk', onChunk)
            emitter.addEventListener('chat:done', onDone)
          }),
      }

      const handlers: Record<string, (args?: any) => unknown> = {}

      for (const [cmd, data] of Object.entries(responseMap)) {
        // Keep project and worktree list overrides stateful so reorder and
        // group commands can update the same in-memory data during tests.
        if (
          cmd === 'list_projects' ||
          cmd === 'list_worktrees' ||
          cmd === 'reorder_worktrees'
        ) {
          handlers[cmd] = dynamicHandlers[cmd]!
        } else if (overrideSet.has(cmd)) {
          // If explicitly overridden, use static response (override wins over dynamic)
          handlers[cmd] = () => structuredClone(data)
        } else if (dynamicHandlers[cmd]) {
          handlers[cmd] = dynamicHandlers[cmd]
        } else {
          handlers[cmd] = () => structuredClone(data)
        }
      }

      // Also add dynamic handlers that aren't in the response map
      for (const [cmd, handler] of Object.entries(dynamicHandlers)) {
        if (!handlers[cmd]) {
          handlers[cmd] = handler
        }
      }

      ;(window as any).__JEAN_E2E_MOCK__ = {
        invokeHandlers: handlers,
        eventEmitter: new EventTarget(),
      }
    },
    {
      responseMap: responses,
      overrideKeys,
      fixtures: sessionFixtures,
      persistSessions: options.persistSessions ?? false,
    }
  )
}

export const test = base.extend<BackendMockFixtures>({
  // Default: no overrides. Tests can set this via test.use({})
  responseOverrides: [{}, { option: true }],

  mockPage: async ({ page, responseOverrides }, use) => {
    await installBackendMock(page, responseOverrides)
    await page.goto('/')
    await waitForAppReady(page)
    await use(page)
  },

  emitEvent: async ({ mockPage }, use) => {
    const emitFn = async (event: string, payload: unknown) => {
      await mockPage.evaluate(
        ({ event, payload }) => {
          const emitter = (window as any).__JEAN_E2E_MOCK__?.eventEmitter
          if (emitter) {
            emitter.dispatchEvent(new CustomEvent(event, { detail: payload }))
          }
        },
        { event, payload }
      )
    }
    await use(emitFn)
  },
})

export { expect }

/**
 * Wait until the app renders past its loading screens. A cold Vite server
 * transforms modules on demand, so the first loads of a run can take far
 * longer than a UI assertion should wait. Call this after every navigation.
 */
export async function waitForAppReady(page: Page): Promise<void> {
  await page.waitForFunction(
    () =>
      (document.getElementById('root')?.childElementCount ?? 0) > 0 &&
      ![...document.querySelectorAll('[role="status"]')].some(el =>
        /Jean\.\.\.$/.test(el.textContent ?? '')
      ),
    null,
    { timeout: 30_000 }
  )
}

/** Open the left sidebar if it is hidden. Returns its project list. */
export async function openSidebar(page: Page): Promise<Locator> {
  const toggle = page.getByRole('button', {
    name: /^(Show|Hide) Left Sidebar$/,
  })
  await expect(toggle).toBeVisible()
  if ((await toggle.getAttribute('aria-label')) === 'Show Left Sidebar') {
    await toggle.click()
  }
  const projects = page.getByRole('region', { name: 'Projects' })
  await expect(projects).toBeVisible()
  return projects
}

/** Open a worktree from the sidebar and wait for its view. */
export async function activateWorktree(
  page: Page,
  worktreeName: string
): Promise<void> {
  const projects = await openSidebar(page)
  // The row's centre is its expand toggle, which only lists the sessions.
  await projects.getByText(worktreeName, { exact: true }).click()
  await expect(
    page
      .getByRole('heading', { level: 2 })
      .filter({ hasText: `/${worktreeName}` })
  ).toBeVisible()
}

/** Create a Jean Chat session in the open worktree and wait for its composer. */
export async function newChatSession(page: Page): Promise<void> {
  const tabs = sessionTabs(page)
  const before = await tabs.count()
  await page.getByRole('button', { name: 'New session' }).first().click()
  // Desktop asks which kind of session to open; mobile opens Jean Chat.
  const chooser = page.getByRole('dialog', { name: 'New session' })
  await expect(chooser.or(tabs.nth(before))).toBeVisible()
  if (await chooser.isVisible()) {
    await chooser.getByRole('button', { name: /^Jean Chat/ }).click()
  }
  await expect(tabs).toHaveCount(before + 1)
  await expect(chatInput(page)).toBeVisible()
}

/** Session tabs above the chat. */
export const sessionTabs = (page: Page): Locator =>
  page.getByRole('tablist', { name: 'Sessions' }).getByRole('tab')

/** The chat composer. */
export const chatInput = (page: Page): Locator =>
  page.getByRole('textbox', { name: /^(Ask anything|Queue a follow-up)/ })
