import { ThemeProvider } from '@mui/material/styles'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { App } from '../App'
import { queryDefaults } from '../events/useEventStream'
import { theme } from '../theme'
import { FakeServer, type Decide, type World } from './server'
import { use } from './setup'

/** Opens the whole app at an address, in front of a server with this world, and waits for the page. */
export async function visit(path: string, world?: Partial<World>, decide?: Decide) {
  const server = use(new FakeServer(world, decide))
  const client = new QueryClient({ defaultOptions: { queries: { ...queryDefaults(true), retry: false } } })
  render(
    <ThemeProvider theme={theme}>
      <QueryClientProvider client={client}>
        <MemoryRouter initialEntries={[path]}>
          <App />
        </MemoryRouter>
      </QueryClientProvider>
    </ThemeProvider>,
  )
  await screen.findByRole('heading', { level: 1 })
  await act(async () => {})
  return server
}

/** A field, a tick or a select that people know by this label. */
export const field = (label: string | RegExp) => screen.getByLabelText<HTMLInputElement>(label)

/** Types into a field, or picks from a select. */
export const fill = (label: string | RegExp, value: string) => fireEvent.change(field(label), { target: { value } })

/** A button by its name. */
export const button = (name: string | RegExp) => screen.getByRole<HTMLButtonElement>('button', { name })

/** Clicks on something and lets the server answer what that asks for. */
export const click = (element: Element) =>
  act(async () => {
    fireEvent.click(element)
    await new Promise((resolve) => setTimeout(resolve))
  })

/** Presses a button. */
export const press = (name: string | RegExp) => click(button(name))

/** The address a link leads to. */
export const address = (name: string | RegExp) => screen.getByRole('link', { name }).getAttribute('href')
