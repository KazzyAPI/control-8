import { expect, it } from 'vitest'
import { baseOf, foldDiff, imageChanges } from './diff'

const HEADER = '--- revision 1\n+++ revision 2\n@@ -1,9 +1,9 @@\n'

it('a diff shows what changed with a little around it, and folds the rest', () => {
  const lines = foldDiff(`${HEADER} a\n b\n c\n d\n-old\n+new\n~hidden: changed\n e\n f\n g\n`)
  expect(lines.map(({ mark, text }) => mark + text)).toEqual(['…', ' c', ' d', '-old', '+new', '~hidden: changed', ' e', ' f', '…'])
  expect(foldDiff(`${HEADER} a\n b\n`)).toEqual([])
  expect(foldDiff('')).toEqual([])
})

it('D-157: a new version is told apart from a changed setting', () => {
  expect(imageChanges(`${HEADER}-  image: r/api:1\n+  image: r/api:2\n replicas: 1\n`)).toEqual([{ from: 'r/api:1', to: 'r/api:2' }])
  expect(imageChanges(`${HEADER} image: r/api:1\n-replicas: 1\n+replicas: 2\n`)).toEqual([])
  expect(imageChanges(`${HEADER}-image: r/api:1\n+image: r/other:1\n`)).toEqual([])
})

it('a revision is compared with the one it was made from, or the one before', () => {
  expect(baseOf({ number: 5, base_revision: 2 })).toBe(2)
  expect(baseOf({ number: 5, base_revision: null })).toBe(4)
  expect(baseOf({ number: 1, base_revision: null })).toBeNull()
})
