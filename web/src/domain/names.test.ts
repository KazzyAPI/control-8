import { expect, it } from 'vitest'
import { environment, revision, stack } from '../test/fixtures'
import { environmentOptions, originOf, productName, stackTab } from './names'

it('UI-012: the browser tab of a stack names the tier and the safety profile', () => {
  expect(stackTab(stack())).toBe('web — shop [PROD] [ROLLOUT]')
  expect(stackTab(stack({ environment_tier: 'non-prod', safety_profile: 'as_is' }))).toBe('web — shop [NON-PROD] [AS-IS]')
  expect(stackTab(stack({ safety_profile: null }))).toBe('web — shop [PROD]')
})

it('names for people', () => {
  expect(productName({ builtin: true, name: 'Unassigned' })).toBe('Other apps')
  expect(environmentOptions([environment(), environment({ name: 'live', effective_tier: 'prod' })]).map(({ text }) => text)).toEqual(['dev', 'live (production)'])
  expect(originOf(revision({ origin: 'git', git_commit: 'abcdef1234567' }))).toBe('Git abcdef1')
  expect(originOf(revision())).toBe('Written here')
})
