import { test, expect, openSidebar } from '../fixtures/backend-mock'
import {
  project,
  worktree1,
  worktree2,
  worktreeGroupsCapabilities,
} from '../fixtures/invoke-handlers'

const ALPHA_ID = '11111111-1111-4111-8111-111111111111'
const BETA_ID = '22222222-2222-4222-8222-222222222222'

const loneWorktree = {
  ...worktree2,
  id: 'worktree-lone',
  name: 'lone-owl',
  branch: 'lone-owl',
  path: '/tmp/e2e-test-project/.worktrees/lone-owl',
  order: 3,
  group_id: null,
}

const groupHeader = (scope: string, groupId: string) =>
  `[data-worktree-group-scope="${scope}"][data-worktree-group-id="${groupId}"]`

const sidebarRowIds = (page: import('@playwright/test').Page) =>
  page
    .locator(
      '[data-worktree-group-scope="worktree-list"], [data-pdnd-worktree-scope="worktree-list"]'
    )
    .evaluateAll(nodes =>
      nodes.map(node => {
        const el = node as HTMLElement
        return el.dataset.worktreeGroupId
          ? `group:${el.dataset.worktreeGroupId}`
          : (el.dataset.pdndWorktreeId ?? '')
      })
    )

test.describe('Worktree groups in the sidebar', () => {
  test.use({
    responseOverrides: {
      get_server_capabilities: worktreeGroupsCapabilities,
      list_projects: [
        {
          ...project,
          worktree_groups: [
            { id: BETA_ID, name: 'Beta', order: 1 },
            { id: ALPHA_ID, name: 'Alpha', order: 0 },
          ],
        },
      ],
      list_worktrees: [
        { ...worktree1, order: 1, group_id: ALPHA_ID },
        { ...worktree2, order: 2, group_id: BETA_ID },
        loneWorktree,
      ],
    },
  })

  test('shows group headers in order and collapses a group', async ({
    mockPage,
  }) => {
    await openSidebar(mockPage)

    await expect
      .poll(() => sidebarRowIds(mockPage))
      .toEqual([
        `group:${ALPHA_ID}`,
        worktree1.id,
        `group:${BETA_ID}`,
        worktree2.id,
        'group:ungrouped',
        loneWorktree.id,
      ])

    const alpha = mockPage.locator(groupHeader('worktree-list', ALPHA_ID))
    await expect(alpha).toContainText('Alpha')
    await expect(alpha).toHaveAttribute('aria-expanded', 'true')

    await alpha.click()
    await expect(alpha).toHaveAttribute('aria-expanded', 'false')
    await expect
      .poll(() => sidebarRowIds(mockPage))
      .toEqual([
        `group:${ALPHA_ID}`,
        `group:${BETA_ID}`,
        worktree2.id,
        'group:ungrouped',
        loneWorktree.id,
      ])

    await alpha.click()
    await expect(alpha).toHaveAttribute('aria-expanded', 'true')
    await expect.poll(() => sidebarRowIds(mockPage)).toContain(worktree1.id)
  })

  test('moves a worktree to another group from its context menu', async ({
    mockPage,
  }) => {
    const projects = await openSidebar(mockPage)

    await projects
      .getByText(loneWorktree.name, { exact: true })
      .click({ button: 'right' })
    await mockPage.getByRole('menuitem', { name: 'Move to group' }).click()
    await mockPage.getByRole('menuitem', { name: 'Beta' }).click()

    await expect
      .poll(() => sidebarRowIds(mockPage))
      .toEqual([
        `group:${ALPHA_ID}`,
        worktree1.id,
        `group:${BETA_ID}`,
        worktree2.id,
        loneWorktree.id,
        'group:ungrouped',
      ])
  })
})
