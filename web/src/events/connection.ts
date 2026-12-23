/** How the event stream is doing. `paused` is on purpose: nobody sees the tab. `ended` is final: the session is over. */
export type Status = 'connecting' | 'live' | 'paused' | 'reconnecting' | 'ended'

/** The state of the stream: since when it is in this status, and when it last delivered. */
export type Connection = { status: Status; since: number; lastLive: number | null }

/** What can happen to the stream. A tab lets go of it when it is hidden, and takes it up again when it is shown. */
export type Signal = 'open' | 'error' | 'hidden' | 'shown' | 'session_ended'

/** How loudly to say that live updates stopped. */
export type Staleness = 'none' | 'amber' | 'red'

const AMBER_AFTER_MS = 5000
const RED_AFTER_MS = 30000

export const connecting = (now: number): Connection => ({ status: 'connecting', since: now, lastLive: null })

/** The next state of the stream (UI-022, UI-023). An outage keeps the moment it started, however often it is reported. */
export function step(connection: Connection, signal: Signal, now: number): Connection {
  const { status, lastLive } = connection
  if (status === 'ended') return connection
  if (signal === 'session_ended') return { ...connection, status: 'ended', since: now }
  if (signal === 'hidden') return { status: 'paused', since: now, lastLive: status === 'live' ? now : lastLive }
  if (signal === 'shown') return { status: 'connecting', since: now, lastLive }
  if (signal === 'open') return status === 'live' ? connection : { status: 'live', since: now, lastLive: now }
  if (status === 'live') return { status: 'reconnecting', since: now, lastLive: now }
  return { ...connection, status: 'reconnecting' }
}

/** Nothing for a short drop, then amber, and red once the data is likely out of date. */
export function staleness({ status, since }: Connection, now: number): Staleness {
  if (status === 'live' || status === 'paused' || status === 'ended') return 'none'
  const down = now - since
  if (down > RED_AFTER_MS) return 'red'
  return down > AMBER_AFTER_MS ? 'amber' : 'none'
}

/** The word in the app bar. */
export function indicator(connection: Connection, now: number): 'Connected' | 'Reconnecting…' | 'Offline' {
  if (connection.status === 'live') return 'Connected'
  return connection.status === 'ended' || staleness(connection, now) === 'red' ? 'Offline' : 'Reconnecting…'
}
