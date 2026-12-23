import { expect, it } from 'vitest'
import { imageName, imageNameError, imageRefs, imageTag, mainImage, shortDigest, shortVersion, unpinned, versionError, withVersion } from './images'

it.each([
  '      image: r.io/a/api:1',
  '      - image: r.io/a/api:1',
  '- {name: api, image: "r.io/a/api:1", tty: true}',
  '        image: "r.io/a/api:1" # pinned later',
])('a new version works in every style of YAML and touches nothing else on the line: %s', (line) => {
  expect(withVersion(line, 'r.io/a/api', '2')).toBe(line.replace('api:1', 'api:2'))
})

it('only the named image moves, and an unused one is an error', () => {
  expect(withVersion('image: r/api:1\nimage: r/db:1', 'r/api', '2')).toBe('image: r/api:2\nimage: r/db:1')
  expect(withVersion('image: r/other:1', 'r/api', '2')).toBeNull()
})

it('images are read from the YAML, not from comments or other fields', () => {
  expect(imageRefs('# image: no\n- image: a:1\nimagePullPolicy: Always')).toEqual(['a:1'])
  expect(mainImage(['r/side:1', 'r/api:2'], 'r/api')).toBe('r/api:2')
  expect(mainImage(['r/side:1'], 'r/api')).toBe('r/side:1')
  expect(mainImage([])).toBeUndefined()
})

it('a port is not a tag, and a digest stands in for a missing one', () => {
  expect([imageName('localhost:5000/api'), imageTag('localhost:5000/api')]).toEqual(['localhost:5000/api', ''])
  expect([imageName('r/api:1@sha256:abc'), imageTag('r/api:1@sha256:abc')]).toEqual(['r/api', '1'])
  expect(shortVersion('r/api@sha256:0123456789abcdef')).toBe('0123456789ab')
  expect(shortVersion('r/api')).toBe('latest')
  expect(unpinned('r/api:1@sha256:abc')).toBe('r/api:1')
  expect(shortDigest('r/api@sha256:0123456789abcdef')).toBe('0123456789ab')
})

it('D-154: a version is one tag, and never latest', () => {
  expect(versionError('1.4.2')).toBeNull()
  for (const wrong of ['', ' ', 'latest', 'Latest', '1 2', 'a/b', 'r/api:1']) expect(versionError(wrong)).toBeTruthy()
})

it('an image name has no version', () => {
  expect(imageNameError('localhost:5000/org/api')).toBeNull()
  for (const wrong of ['', 'r/api:1', 'r/api@sha256:abc', 'latest', 'r/api # x', "r/'api"]) expect(imageNameError(wrong)).toBeTruthy()
})
