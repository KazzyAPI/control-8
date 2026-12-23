import type { Schemas } from '../api/client'
import { imageName, imageRefs } from './images'

/** The revision that another one is compared with: the one it was made from, or the one before it. The first one has none. */
export const baseOf = ({ base_revision: base, number }: Pick<Schemas['Revision'], 'base_revision' | 'number'>) => base ?? (number > 1 ? number - 1 : null)

/** A line of a diff: added, removed, a hidden value that changed, unchanged, or a gap where unchanged lines are left out. */
export type DiffLine = { mark: '+' | '-' | '~' | ' ' | '…'; text: string }

const CONTEXT = 2

const isMark = (sign: string): sign is DiffLine['mark'] => ['+', '-', '~', ' '].includes(sign)

/** The lines of a unified diff, without its headers. */
function linesOf(diff: string): DiffLine[] {
  return diff.split('\n').flatMap((line) => {
    const mark = line.charAt(0)
    return /^(---|\+\+\+|@@) /.test(line) || !isMark(mark) ? [] : [{ mark, text: line.slice(1).trimEnd() }]
  })
}

/** The changed lines with a few around them; the rest folds into gaps. Empty when nothing changed. */
export function foldDiff(diff: string): DiffLine[] {
  const lines = linesOf(diff)
  const changed = lines.flatMap(({ mark }, index) => (mark === ' ' ? [] : [index]))
  const near = new Set(changed.flatMap((index) => Array.from({ length: 2 * CONTEXT + 1 }, (_, offset) => index - CONTEXT + offset)))
  return lines.flatMap((line, index): DiffLine[] => {
    if (near.has(index)) return [line]
    return changed.length && (index === 0 || near.has(index - 1)) ? [{ mark: '…', text: '' }] : []
  })
}

/** The images that a diff moves from one version to another. */
export function imageChanges(diff: string) {
  const refs = (mark: DiffLine['mark']) => linesOf(diff).flatMap((line) => (line.mark === mark ? imageRefs(line.text) : []))
  const added = refs('+')
  return refs('-').flatMap((from) => {
    const to = added.find((ref) => imageName(ref) === imageName(from) && ref !== from)
    return to ? [{ from, to }] : []
  })
}
