import CssBaseline from '@mui/material/CssBaseline'
import { ThemeProvider } from '@mui/material/styles'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter } from 'react-router'
import { App } from './App'
import { queryDefaults } from './events/useEventStream'
import { applyMode, MODE_KEY, theme } from './theme'

const root = document.getElementById('root')
if (!root) throw new Error('index.html has no #root')

applyMode()
const client = new QueryClient({ defaultOptions: { queries: queryDefaults(false) } })

createRoot(root).render(
  <StrictMode>
    <ThemeProvider theme={theme} modeStorageKey={MODE_KEY} defaultMode="system" noSsr>
      <CssBaseline enableColorScheme />
      <QueryClientProvider client={client}>
        <BrowserRouter>
          <App />
        </BrowserRouter>
      </QueryClientProvider>
    </ThemeProvider>
  </StrictMode>,
)
