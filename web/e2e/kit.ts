import AxeBuilder from '@axe-core/playwright'
import { expect, type Page } from '@playwright/test'
import type { Schemas } from '../src/api/client'
import type { EventType, ServerEvent } from '../src/events/dispatch'
import type { FakeServer } from '../src/test/server'

/** The password that serve.sh gives the server. */
export const PASSWORD = 'e2e-password'

export const THEMES = ['light', 'dark'] as const

/** Opens a page in one colour scheme, the way it would be after somebody chose it. */
export const choose = (page: Page, theme: (typeof THEMES)[number]) => page.addInitScript((mode) => localStorage.setItem('c8:theme', mode), theme)

/** Signs the page in as the break-glass admin, and gives a way to change things without the UI. */
export async function signIn({ request }: Page) {
  expect((await request.post('/auth/break-glass', { data: { password: PASSWORD } })).status()).toBe(204)
  const me: Schemas['Principal'] = await (await request.get('/api/v1/me')).json()
  return (path: string, data: object) => request.post(`/api/v1${path}`, { headers: { 'X-CSRF-Token': me.csrf_token ?? '' }, data })
}

/** Fails on whatever axe finds, once everything that moves has arrived: something that fades in has no contrast yet (UI-033). */
export async function expectAccessible(page: Page) {
  await page.evaluate(() => {
    const ending = document.getAnimations().filter(({ effect }) => effect?.getComputedTiming().iterations !== Infinity)
    return Promise.race([new Promise((resolve) => setTimeout(resolve, 1000)), Promise.allSettled(ending.map(({ finished }) => finished))]).then(() => {})
  })
  const { violations } = await new AxeBuilder({ page }).analyze()
  expect(violations.map(({ id, nodes }) => `${id}: ${nodes.map(({ html }) => html).join(' ')}`)).toEqual([])
}

/** Fails when the page can be scrolled sideways. */
export const expectFits = (page: Page) => expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0)

/** Puts a fake API behind a page. The function it gives sends the page one event, over a real event stream. */
export async function serve(page: Page, server: FakeServer) {
  let deliver: (text: string) => void = () => {}
  const event = new Promise<string>((resolve) => {
    deliver = resolve
  })
  await page.route('**/api/v1/**', async (route) => {
    const request = route.request()
    const { status, headers, ...answer } = await server
      .answer(new Request(request.url(), { method: request.method(), headers: request.headers(), body: request.postData() }))
      .then(async (it) => ({ status: it.status, headers: Object.fromEntries(it.headers), body: await it.text() }))
    await route.fulfill({ status, headers, ...answer })
  })
  await page.route('**/api/v1/events*', async (route) => {
    const body = await event
    await route.fulfill({ contentType: 'text/event-stream', body })
  })
  return <K extends EventType>(type: K, data: ServerEvent<K>['data'], namespace: string) =>
    deliver(`retry: 60000\nid: 1\nevent: ${type}\ndata: ${JSON.stringify({ type, at: new Date().toISOString(), namespace, data })}\n\n`)
}
