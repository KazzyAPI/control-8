import { screen, waitFor } from '@testing-library/react'
import { expect, it } from 'vitest'
import type { Schemas } from '../api/client'
import { signInOptions } from '../test/fixtures'
import { field, press, visit } from '../test/visit'

/** Opens the sign-in page of a server with these options, and waits until the page knows them. */
async function visitLogin(options: Partial<Schemas['SignInOptions']> | null, error = '') {
  await visit(`/login${error && `?error=${error}`}`, { signIn: options ? signInOptions(options) : (null as never) })
  await waitFor(() => expect(screen.queryByText('Loading…')).toBeNull())
}

const company = () => screen.queryByRole('link', { name: /^Sign in with/ })
const password = () => screen.queryByLabelText('Break-glass password')

it('AUTH-009: the company account comes first, and the emergency password on request', async () => {
  await visitLogin({})
  expect(company()?.textContent).toBe('Sign in with Google')
  expect(company()?.getAttribute('href')).toBe('/auth/login')
  expect(password()).toBeNull()
  await press('Use the break-glass password')
  const form = field('Break-glass password').form
  expect([form?.method, form?.getAttribute('action')]).toEqual(['post', '/auth/break-glass'])
})

it('AUTH-009: only what this server has is offered', async () => {
  await visitLogin({ provider: null })
  expect(company()).toBeNull()
  expect(password()).toBeTruthy()
})

it('AUTH-009: without a break-glass password there is only the company account', async () => {
  await visitLogin({ break_glass: false })
  expect(company()).toBeTruthy()
  expect(screen.queryByRole('button', { name: /break-glass/ })).toBeNull()
})

it('AUTH-009: a server that lets nobody in says what is missing', async () => {
  await visitLogin({ provider: null, break_glass: false })
  expect(screen.getByText('Nobody can sign in yet')).toBeTruthy()
})

it('AUTH-009: both ways are there when the server does not say', async () => {
  await visitLogin(null)
  expect(company()?.textContent).toBe('Sign in with your company account')
  expect(screen.getByRole('button', { name: 'Use the break-glass password' })).toBeTruthy()
})

it.each([
  ['invalid_credentials', 'That password is not right.', true],
  ['wrong_organization', 'That account does not belong to your company. Sign in with your work account.', false],
  ['constructor', null, false],
])('SET-005: the page explains %s', async (error, text, typing) => {
  await visitLogin({}, error)
  expect(screen.queryByRole('alert')?.textContent ?? null).toBe(text)
  expect(!!password()).toBe(typing)
})
