import { expect, type BrowserContext, type Page } from '@playwright/test'

export async function signInAsAdmin(page: Page, baseURL: string, adminToken: string): Promise<void> {
  await page.goto(baseURL, { waitUntil: 'domcontentloaded' })

  const collapsible = page.getByTestId('auth-token-collapsible')
  await expect(collapsible).toBeAttached()
  if ((await collapsible.getAttribute('data-open')) !== 'true') {
    const toggleBtn = page.getByRole('button', { name: /MERGERAIL_ADMIN_TOKEN/ })
    await toggleBtn.click()
    await expect(collapsible).toHaveAttribute('data-open', 'true')
  }

  await page.locator('#admin-token-input').fill(adminToken)
  await page.locator('form button[type="submit"]').click()
  await expect(page.getByTestId('realtime-status-badge')).toBeVisible()
}

export async function signInAsViewer(
  context: BrowserContext,
  page: Page,
  baseURL: string,
  viewerRefreshToken: string,
): Promise<void> {
  const parsed = new URL(baseURL)
  await context.addCookies([
    {
      name: 'mergerail_refresh',
      value: viewerRefreshToken,
      domain: parsed.hostname,
      path: '/api/v1/auth',
      httpOnly: true,
      sameSite: 'Lax',
    },
  ])
  await page.goto(baseURL, { waitUntil: 'domcontentloaded' })
  await expect(page.getByTestId('realtime-status-badge')).toBeVisible()
}

export async function navigateSpa(page: Page, route: string): Promise<void> {
  await page.evaluate((nextPath) => {
    window.history.pushState({}, '', nextPath)
    window.dispatchEvent(new PopStateEvent('popstate'))
  }, route)
  await expect.poll(() => new URL(page.url()).pathname).toBe(route.split('?')[0])
}

/**
 * Waits until the current route reaches its final rendered state: authenticated shell mounted,
 * lazy route module rendered its PageHeader, no data-loading skeletons remain, and every finite
 * Web Animation has finished. Use this instead of fixed sleeps before Axe or layout assertions.
 */
export async function waitForUiSettled(page: Page, route?: string): Promise<void> {
  await expect(page.getByTestId('realtime-status-badge')).toBeVisible()
  await expect(page.locator('main h1').first()).toBeVisible()
  const basePath = route?.split('?')[0]
  if (basePath === '/policies') {
    await expect(page.locator('main form').first()).toBeVisible()
  } else if (basePath === '/settings') {
    const navOrDenied = page.locator('main nav, [data-testid="settings-access-denied"]').first()
    await expect(navOrDenied).toBeVisible()
  }
  await expect(page.locator('[data-slot="skeleton"]')).toHaveCount(0)
  await page.evaluate(async () => {
    const finite = document
      .getAnimations()
      .filter((animation) => animation.effect?.getComputedTiming().iterations !== Infinity)
    await Promise.all(finite.map((animation) => animation.finished.catch(() => undefined)))
  })
}
