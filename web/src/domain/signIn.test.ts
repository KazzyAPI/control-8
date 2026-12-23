import { expect, it } from 'vitest'
import { auditEvent } from '../test/fixtures'
import { fieldError, lastSignIn, PROVIDERS, registrationPage, signInCommand, type SignInValues } from './signIn'

const values = (part: Partial<SignInValues> = {}): SignInValues => ({ place: '', organization: '', clientId: 'c8', group: 'platform', ...part })

const settingsOf = (command: string | null) => (JSON.parse(/configmap control8-config -p '(.*)' &&/.exec(command ?? '')?.[1] ?? '{}') as { data: Record<string, string | null> }).data

const ISSUERS = {
  Google: 'https://accounts.google.com',
  'Microsoft Entra ID': 'https://login.microsoftonline.com/11112222-bbbb-3333-cccc-4444dddd5555/v2.0',
  Okta: 'https://acme.okta.com',
  GitHub: 'https://github.com/login/oauth',
  'GitHub Enterprise': 'https://github.acme.com/login/oauth',
  'GitLab.com': 'https://gitlab.com',
  'GitLab, own server': 'https://gitlab.acme.com',
  Auth0: 'https://acme.eu.auth0.com/',
  'AWS Cognito': 'https://cognito-idp.eu-west-1.amazonaws.com/eu-west-1_AbC123xyz',
  Keycloak: 'https://id.acme.com/realms/acme',
  Authentik: 'https://id.acme.com/application/o/control8/',
  'Another OpenID Connect provider': 'https://id.acme.com',
}

it('SET-006: every provider has a test', () => expect(Object.keys(PROVIDERS)).toEqual(Object.keys(ISSUERS)))

it.each(Object.entries(ISSUERS))('SET-006: %s is set up with its own example', (name, issuer) => {
  const provider = PROVIDERS[name]
  const { place, organization } = provider
  const filled = values({ place: place?.example ?? '', organization: organization?.example ?? '' })
  const settings = settingsOf(signInCommand(provider, filled))
  expect(settings).toMatchObject({ C8_OIDC_ISSUER: issuer, C8_OIDC_CLIENT_ID: 'c8', C8_OIDC_ORGANIZATION: organization?.example ?? null, C8_OIDC_SCOPES: null })
  expect(settings.C8_OIDC_GROUPS_CLAIM).toBe(provider.claim ?? null)
  expect(signInCommand(provider, { ...filled, clientId: ' ' })).toBeNull()
  expect(signInCommand(provider, { ...filled, group: '' })).toBeNull()
  if (place) expect(signInCommand(provider, { ...filled, place: '' })).toBeNull()
  if (organization) expect(signInCommand(provider, { ...filled, organization: '' })).toBeNull()
  if (provider.registerAt) expect(registrationPage(provider, filled)).toMatch(/^https:\/\/[\w.]+(\/|$)/)
  if (place || organization) expect(registrationPage(provider, values())).toBeNull()
})

it('AUTH-008: where anybody can have an account, the guide asks for the organization', () => {
  expect(Object.keys(PROVIDERS).filter((name) => PROVIDERS[name].organization)).toEqual(['Google', 'GitHub', 'GitHub Enterprise', 'GitLab.com'])
})

it('SET-006: what people paste is tidied up, and what cannot be right is refused with an example', () => {
  const { Okta: okta, GitHub: github } = PROVIDERS
  expect(settingsOf(signInCommand(okta, values({ place: ' https://acme.okta.com/ ' }))).C8_OIDC_ISSUER).toBe('https://acme.okta.com')
  expect(settingsOf(signInCommand(github, values({ organization: 'Acme', group: 'Acme/Platform' }))).C8_BOOTSTRAP_ADMIN_GROUP).toBe('acme/platform')
  for (const place of ['acme', 'http://acme.okta.com', 'acme.okta.com/a b', "acme.okta.com'; id"]) {
    expect(okta.place && fieldError(okta.place, place)).toBe('Write it like acme.okta.com')
    expect(signInCommand(okta, values({ place }))).toBeNull()
  }
  const tenant = PROVIDERS['Microsoft Entra ID'].place
  expect(tenant && fieldError(tenant, 'acme.onmicrosoft.com')).toMatch(/^Write it like 1111/)
  expect(tenant && fieldError(tenant, '')).toBeNull()
})

it('SET-006: the last sign-in is a successful one with a company account', () => {
  const login = auditEvent({ action: 'auth.login', details: { groups: ['platform'] } })
  expect(lastSignIn()).toBeNull()
  expect(lastSignIn([auditEvent(), { ...login, outcome: 'denied' }])).toBeNull()
  expect(lastSignIn([auditEvent({ action: 'auth.logout' }), login])).toEqual({ name: 'Ann', at: login.at, groups: ['platform'] })
  expect(lastSignIn([{ ...login, details: {}, actor_display: null }])).toEqual({ name: 'Somebody', at: login.at, groups: [] })
})
