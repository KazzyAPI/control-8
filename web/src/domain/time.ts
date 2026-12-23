type Moment = string | null | undefined

/** A moment as date and time in the person's own format, or a dash. */
export const moment = (iso: Moment) => (iso ? new Date(iso).toLocaleString([], { hour12: false }) : '—')

/** Milliseconds until a moment, never below zero. Without a moment nothing is left. */
export const millisecondsUntil = (iso: Moment, now: number) => (iso ? Math.max(0, Date.parse(iso) - now) : 0)

const two = (n: number) => String(n).padStart(2, '0')

/** A duration as h:mm:ss. */
export function clock(ms: number) {
  const seconds = Math.floor(ms / 1000)
  return `${Math.floor(seconds / 3600)}:${two(Math.floor(seconds / 60) % 60)}:${two(seconds % 60)}`
}

/** What is left of something that ends, in words, or null once it is over (UI-016). */
export function remaining(expires: Moment, now: number) {
  const seconds = Math.floor(millisecondsUntil(expires, now) / 1000)
  if (seconds <= 0) return null
  return seconds >= 60 ? `${Math.ceil(seconds / 60)} min left` : `${seconds} s left`
}
