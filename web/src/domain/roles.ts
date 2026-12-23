import type { Schemas } from '../api/client'

type Role = Schemas['Role']

/** What a role in a product lets somebody do, in the words of the UI. */
export const ROLE_TEXT: Record<Role, string> = {
  viewer: 'Can look',
  operator: 'Can release',
  admin: 'Can manage',
  global_admin: 'Everything, everywhere',
}

/** The roles that a group can get, with what they allow. */
export const ROLE_HELP: Record<Role, string> = {
  viewer: 'Read only.',
  operator: 'Deploy and request access.',
  admin: 'Deploy, approve and manage.',
  global_admin: 'Everything, everywhere.',
}

export const ROLES: Role[] = ['viewer', 'operator', 'admin', 'global_admin']
