import { expect, it } from 'vitest'
import { clock, millisecondsUntil, moment, remaining } from './time'

it('UI-016: what is left of a grant, and nothing once it is over', () => {
  const now = Date.parse('2026-12-01T10:00:00Z')
  expect(remaining('2026-12-01T10:52:00Z', now)).toBe('52 min left')
  expect(remaining('2026-12-01T10:00:30Z', now)).toBe('30 s left')
  expect(remaining('2026-12-01T10:00:00Z', now)).toBeNull()
  expect(remaining(null, now)).toBeNull()
  expect(millisecondsUntil('2026-12-01T09:00:00Z', now)).toBe(0)
})

it('a duration as a clock, and a missing moment as a dash', () => {
  expect(clock(3_725_000)).toBe('1:02:05')
  expect(clock(0)).toBe('0:00:00')
  expect(moment(null)).toBe('—')
})
