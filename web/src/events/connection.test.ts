import { expect, it } from 'vitest'
import { connecting, indicator, staleness, step } from './connection'

it('UI-022, UI-023: the stream goes live, drops and recovers', () => {
  const live = step(connecting(0), 'open', 1000)
  expect(indicator(live, 1000)).toBe('Connected')

  const dropped = step(live, 'error', 2000)
  expect(staleness(dropped, 6000)).toBe('none')
  expect(staleness(dropped, 7001)).toBe('amber')
  expect(indicator(dropped, 7001)).toBe('Reconnecting…')
  expect(staleness(dropped, 32001)).toBe('red')
  expect(indicator(dropped, 32001)).toBe('Offline')

  const again = step(dropped, 'error', 33000)
  expect(staleness(again, 33000)).toBe('red')
  const back = step(again, 'open', 34000)
  expect(staleness(back, 99000)).toBe('none')
  expect(back.lastLive).toBe(34000)
})

it('UI-023: a stream that never opens is stale after five seconds', () => {
  expect(staleness(connecting(0), 5001)).toBe('amber')
})

it('UI-020: a hidden tab is no outage, and starts afresh when it is shown', () => {
  const hidden = step(step(connecting(0), 'open', 1000), 'hidden', 5000)
  expect(staleness(hidden, 999_000)).toBe('none')
  const shown = step(hidden, 'shown', 999_000)
  expect(staleness(shown, 1_004_000)).toBe('none')
  expect(staleness(shown, 1_004_001)).toBe('amber')
  expect(shown.lastLive).toBe(5000)
  expect(step(step(connecting(0), 'hidden', 10), 'shown', 20).lastLive).toBeNull()
})

it('UI-025: an ended session stays ended', () => {
  const ended = step(connecting(0), 'session_ended', 10)
  expect(step(ended, 'open', 20).status).toBe('ended')
  expect(indicator(ended, 10)).toBe('Offline')
})
