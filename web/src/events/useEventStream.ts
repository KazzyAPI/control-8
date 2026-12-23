import { useQueryClient, type DefaultOptions } from '@tanstack/react-query'
import { useCallback, useEffect, useRef, useState } from 'react'
import { ApiError } from '../api/client'
import { me } from '../api/queries'
import { connecting, step, type Connection, type Signal } from './connection'
import { applyEvent, EVENT_TYPES, type ServerEvent } from './dispatch'

const REOPEN_MS = 2000
const POLL_MS = 30_000

/** How queries behave. Events keep them fresh while the stream is up; without it they are read again every 30 s. A refusal is final. */
export const queryDefaults = (live: boolean): DefaultOptions['queries'] => ({
  retry: (failures, error) => failures < 1 && !(error instanceof ApiError && (error.problem.status ?? 0) < 500),
  staleTime: live ? Infinity : 0,
  refetchInterval: live ? false : POLL_MS,
})

/**
 * Keeps the one event stream of this tab open while somebody can see the tab (UI-020, UI-021, D-184). The browser reconnects by itself
 * after a short drop. When it gives up, because the server refused, the session may be over, so that is asked again; then the stream is
 * opened again and continues after the last event. After any gap everything on screen is read again.
 */
export function useEventStream() {
  const client = useQueryClient()
  const [connection, setConnection] = useState<Connection>(() => connecting(Date.now()))
  const reopen = useRef(() => {})

  useEffect(() => {
    let source: EventSource | undefined
    let timer: ReturnType<typeof setTimeout> | undefined
    let lastEvent = ''
    let missed = false

    const signal = (what: Signal) => setConnection((now) => step(now, what, Date.now()))
    const setLive = (live: boolean) => client.setDefaultOptions({ queries: queryDefaults(live) })
    const close = () => {
      clearTimeout(timer)
      source?.close()
    }
    const receive = (message: MessageEvent<string>) => {
      lastEvent = message.lastEventId || lastEvent
      const event = JSON.parse(message.data) as ServerEvent
      applyEvent(client, event)
      if (event.type !== 'session.ended') return
      close()
      signal('session_ended')
    }
    const open = () => {
      close()
      const stream = new EventSource(`/api/v1/events${lastEvent && `?last_event_id=${lastEvent}`}`)
      source = stream
      stream.onopen = () => {
        setLive(true)
        if (missed) void client.invalidateQueries()
        missed = false
        signal('open')
      }
      stream.onerror = () => {
        missed = true
        setLive(false)
        signal('error')
        if (stream.readyState !== EventSource.CLOSED) return
        void client.invalidateQueries({ queryKey: me.queryKey })
        timer = setTimeout(open, REOPEN_MS)
      }
      EVENT_TYPES.forEach((type) => stream.addEventListener(type, receive))
    }

    const follow = () => {
      if (document.visibilityState !== 'hidden') {
        signal('shown')
        open()
        return
      }
      close()
      lastEvent = ''
      missed = true
      signal('hidden')
    }

    reopen.current = open
    follow()
    document.addEventListener('visibilitychange', follow)
    return () => {
      document.removeEventListener('visibilitychange', follow)
      close()
    }
  }, [client])

  return { connection, retry: useCallback(() => reopen.current(), []) }
}
