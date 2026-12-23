import type { Schemas } from '../api/client'
import { settingsCommand } from './settings'

/** A field of the guide: what goes in, and what that looks like. */
export type SignInField = { label: string; example: string; pattern: RegExp }

/** A sign-in provider, the way the setup guide explains it (SET-006). */
export type SignInProvider = {
  /** What the button on the sign-in page says, where everybody knows the name of the provider. */
  button?: string
  /** The company's own address or directory there. Without it, one address serves everybody. */
  place?: SignInField
  /** Who may sign in, for providers where anybody can have an account (AUTH-008). */
  organization?: SignInField
  /** The address that signs the identities. */
  issuer: (place: string) => string
  /** The claim with the groups, where it is not called groups. */
  claim?: string
  /** The provider does not tell upper case from lower case, and Control 8 writes its groups in lower case. */
  lowerCase?: boolean
  /** The page on which to register Control 8. */
  registerAt?: (place: string, organization: string) => string
  /** What to create there. */
  register: string
  /** How the groups of a person get into the sign-in. */
  groups: string
  /** A page that this needs. */
  groupsPage?: { text: string; url: string }
  /** What a group looks like. */
  group: string
}

/** What somebody filled in. */
export type SignInValues = { place: string; organization: string; clientId: string; group: string }

const ADDRESS = /^[\w-]+(\.[\w-]+)+(:\d+)?(\/[\w.-]+)*$/
const PATH = /^[\w.-]+(\/[\w.-]+)*$/
const https = (place: string) => `https://${place}`

const GITHUB = {
  button: 'GitHub',
  organization: { label: 'Organization', example: 'acme', pattern: /^[\w-]+$/ },
  lowerCase: true,
  register: 'Register an OAuth app that belongs to the organization. Any homepage will do.',
  groups: 'Nothing to do for groups: they are the teams of the organization, written organization/team.',
  group: 'acme/platform',
}

const GITLAB = {
  button: 'GitLab',
  register: 'Add an application with the scopes openid, profile and email. Leave Confidential ticked.',
  groups: 'Nothing to do for groups: they are the groups on GitLab, with their whole path.',
  group: 'acme/platform',
}

/** The providers that the guide knows, the most common ones first. The last one stands for every other provider. */
export const PROVIDERS: Record<string, SignInProvider> = {
  Google: {
    button: 'Google',
    organization: { label: 'Workspace domain', example: 'acme.com', pattern: ADDRESS },
    issuer: () => 'https://accounts.google.com',
    registerAt: () => 'https://console.cloud.google.com/auth/clients',
    register: 'Create a client of the type Web application, in a project whose audience is Internal.',
    groups: 'Turn on the Cloud Identity API in the same project. Groups are the addresses of your Google Groups, and the domain is a group of everybody.',
    groupsPage: { text: 'Open the API', url: 'https://console.cloud.google.com/apis/library/cloudidentity.googleapis.com' },
    group: 'platform@acme.com',
  },
  'Microsoft Entra ID': {
    button: 'Microsoft',
    place: { label: 'Directory (tenant) ID', example: '11112222-bbbb-3333-cccc-4444dddd5555', pattern: /^[\da-f]{8}(-[\da-f]{4}){3}-[\da-f]{12}$/i },
    issuer: (tenant) => `https://login.microsoftonline.com/${tenant}/v2.0`,
    registerAt: () => 'https://entra.microsoft.com',
    register: 'Under App registrations, register an app with a redirect URI of the type Web. Under Certificates & secrets, create a client secret and copy its value, not its ID.',
    groups: 'Under Token configuration, add a groups claim for security groups. Entra names a group by its object ID.',
    group: 'the object ID of a group',
  },
  Okta: {
    button: 'Okta',
    place: { label: 'Okta domain', example: 'acme.okta.com', pattern: ADDRESS },
    issuer: https,
    register: 'Create an app integration: OIDC, then Web Application. Assign everybody who may sign in.',
    groups: 'Under Sign On, OpenID Connect ID Token, set the groups claim filter to groups, Matches regex, .*',
    group: 'platform',
  },
  GitHub: {
    ...GITHUB,
    issuer: () => 'https://github.com/login/oauth',
    registerAt: (_, organization) => `https://github.com/organizations/${organization}/settings/applications/new`,
  },
  'GitHub Enterprise': {
    ...GITHUB,
    place: { label: 'Address of GitHub', example: 'github.acme.com', pattern: ADDRESS },
    issuer: (place) => `https://${place}/login/oauth`,
    registerAt: (place, organization) => `https://${place}/organizations/${organization}/settings/applications/new`,
  },
  'GitLab.com': {
    ...GITLAB,
    organization: { label: 'Top-level group', example: 'acme', pattern: PATH },
    issuer: () => 'https://gitlab.com',
    registerAt: (_, group) => `https://gitlab.com/groups/${group}/-/settings/applications`,
  },
  'GitLab, own server': {
    ...GITLAB,
    place: { label: 'Address of GitLab', example: 'gitlab.acme.com', pattern: ADDRESS },
    issuer: https,
    registerAt: (place) => `https://${place}/admin/applications`,
  },
  Auth0: {
    place: { label: 'Auth0 domain', example: 'acme.eu.auth0.com', pattern: ADDRESS },
    issuer: (place) => `https://${place}/`,
    claim: 'https://control-8/groups',
    registerAt: () => 'https://manage.auth0.com',
    register: 'Create an application of the type Regular Web Application.',
    groups: 'Auth0 has roles instead of groups. A post-login action has to send them; docs/ops/sign-in.md has its three lines.',
    group: 'platform',
  },
  'AWS Cognito': {
    place: { label: 'User pool ID', example: 'eu-west-1_AbC123xyz', pattern: /^[a-z\d-]+_\w+$/ },
    issuer: (pool) => `https://cognito-idp.${pool.split('_')[0]}.amazonaws.com/${pool}`,
    claim: 'cognito:groups',
    registerAt: () => 'https://console.aws.amazon.com/cognito',
    register: 'Create an app client of the type Traditional web application, and allow it the scopes openid, email and profile.',
    groups: 'Nothing to do for groups: they are the groups of the user pool.',
    group: 'platform',
  },
  Keycloak: {
    place: { label: 'Address of the realm', example: 'id.acme.com/realms/acme', pattern: ADDRESS },
    issuer: https,
    register: 'Create an OpenID Connect client with Client authentication turned on.',
    groups: 'In the dedicated scope of the client, add a Group Membership mapper with the claim name groups, and turn Full group path off.',
    group: 'platform',
  },
  Authentik: {
    place: { label: 'Address of the application', example: 'id.acme.com/application/o/control8', pattern: ADDRESS },
    issuer: (place) => `https://${place}/`,
    register: 'Create an application with an OAuth2/OpenID provider of the type Confidential.',
    groups: 'Nothing to do for groups: Authentik sends them with the scope profile.',
    group: 'platform',
  },
  'Another OpenID Connect provider': {
    place: { label: 'Issuer', example: 'id.acme.com', pattern: ADDRESS },
    issuer: https,
    register: 'Register a confidential web application that uses the authorization code flow.',
    groups: 'Send the groups of a person as a claim called groups, in the ID token or in the user info.',
    group: 'platform',
  },
}

/** What was typed, without what people copy along with it. */
const tidy = (text: string) => text.trim().replace(/^https:\/\//, '').replace(/\/+$/, '')

/** Why a value cannot be right. An empty field is not wrong yet. */
export const fieldError = ({ pattern, example }: SignInField, value: string) => (!value.trim() || pattern.test(tidy(value)) ? null : `Write it like ${example}`)

const fits = (field: SignInField | undefined, value: string) => !field || (!!value.trim() && !fieldError(field, value))
const located = ({ place, organization }: SignInProvider, values: SignInValues) => fits(place, values.place) && fits(organization, values.organization)

/** The page on which to register Control 8, or null while its address is not complete. */
export const registrationPage = (provider: SignInProvider, values: SignInValues) =>
  (located(provider, values) && provider.registerAt?.(tidy(values.place), tidy(values.organization))) || null

/** The command that sets the sign-in up, or null while something is missing. It takes out what an earlier provider needed. */
export function signInCommand(provider: SignInProvider, values: SignInValues) {
  const { place, organization, clientId, group } = values
  if (!located(provider, values) || !clientId.trim() || !group.trim()) return null
  return settingsCommand('client secret', 'C8_OIDC_CLIENT_SECRET', {
    C8_OIDC_NAME: provider.button ?? null,
    C8_OIDC_ISSUER: provider.issuer(tidy(place)),
    C8_OIDC_CLIENT_ID: clientId.trim(),
    C8_OIDC_ORGANIZATION: provider.organization ? tidy(organization) : null,
    C8_OIDC_GROUPS_CLAIM: provider.claim ?? null,
    C8_OIDC_SCOPES: null,
    C8_BOOTSTRAP_ADMIN_GROUP: provider.lowerCase ? group.trim().toLowerCase() : group.trim(),
  })
}

/** Who signed in last with a company account, and the groups that the provider sent along. */
export function lastSignIn(events: Schemas['AuditEvent'][] = []) {
  const event = events.find(({ action, outcome }) => action === 'auth.login' && outcome === 'success')
  if (!event) return null
  const { groups } = event.details
  return { name: event.actor_display ?? 'Somebody', at: event.at, groups: Array.isArray(groups) ? groups.map(String) : [] }
}
