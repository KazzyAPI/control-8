import { expect, it } from 'vitest'
import { MANIFEST } from '../test/fixtures'
import { appManifest, replicaCount, withReplicas } from './manifests'

it('the first manifest of an app runs one copy of its image', () => {
  expect(appManifest('api', 'ghcr.io/org/api:1')).toContain('        image: ghcr.io/org/api:1\n')
  expect(replicaCount(appManifest('api', 'r/api:1'))).toBe(1)
})

it('scaling changes the number of copies and nothing else', () => {
  expect(replicaCount(MANIFEST)).toBe(2)
  expect(withReplicas(MANIFEST, 4)).toBe(MANIFEST.replace('replicas: 2', 'replicas: 4'))
  expect(withReplicas(MANIFEST, 0)).toContain('replicas: 0')
  expect(replicaCount('kind: ConfigMap\n')).toBeNull()
  expect(withReplicas('kind: ConfigMap\n', 4)).toBeNull()
})
