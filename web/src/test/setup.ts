import { cleanup, configure } from '@testing-library/react'
import { afterEach } from 'vitest'
import { FakeServer, FakeStream } from './server'

/** A busy computer may stop for a moment. Only a test that fails gets slower by this. */
const PATIENCE_MS = 5000
configure({ asyncUtilTimeout: PATIENCE_MS })

let server = new FakeServer()

/** Puts a server behind every request of the test. */
export function use(next: FakeServer) {
  server = next
  return next
}

Object.assign(globalThis, {
  fetch: (request: Request) => server.answer(request),
  EventSource: FakeStream,
})

afterEach(() => {
  cleanup()
  use(new FakeServer())
  FakeStream.open.forEach((stream) => stream.close())
  sessionStorage.clear()
  localStorage.clear()
})
