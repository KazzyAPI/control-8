import Alert from '@mui/material/Alert'
import Portal from '@mui/material/Portal'
import Snackbar from '@mui/material/Snackbar'
import Stack from '@mui/material/Stack'
import { createContext, useCallback, useContext, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { Hidden } from './Page'

type Toast = { id: number; text: string; tone: 'success' | 'error' }
type Toaster = {
  /** Shows a message for some seconds. */
  toast: (text: string, tone?: Toast['tone']) => void
  /** Tells people who use a screen reader what changed on its own. */
  say: (text: string) => void
}

const SHOWN_MS = 8000
const QUIET_MS = 5000

const ToastContext = createContext<Toaster>({ toast: () => {}, say: () => {} })

export const useToast = () => useContext(ToastContext)

/**
 * Holds the messages of the app: errors interrupt, everything else waits, and announcements are at most one per 5 s (UI-031). A dialog
 * hides the rest of the page from screen readers, so every new message makes itself heard again: it is often about that very dialog.
 */
export function ToastProvider({ children }: { children: ReactNode }) {
  const [toasts, setToasts] = useState<Toast[]>([])
  const [said, setSaid] = useState('')
  const next = useRef(0)
  const lastSaid = useRef(-Infinity)
  const box = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => box.current?.removeAttribute('aria-hidden'), [toasts, said])

  const drop = (id: number) => setToasts((all) => all.filter((toast) => toast.id !== id))
  const toast = useCallback<Toaster['toast']>((text, tone = 'success') => {
    const id = next.current++
    setToasts((all) => [...all, { id, text, tone }])
  }, [])
  const say = useCallback((text: string) => {
    if (Date.now() - lastSaid.current < QUIET_MS) return
    lastSaid.current = Date.now()
    setSaid(text)
  }, [])

  return (
    <ToastContext.Provider value={useMemo(() => ({ toast, say }), [toast, say])}>
      {children}
      <Portal>
        <div ref={box}>
          <Stack spacing={1} sx={{ position: 'fixed', right: 16, bottom: 16, zIndex: 'snackbar', maxWidth: 'calc(100vw - 32px)' }}>
            {toasts.map(({ id, text, tone }) => (
              <Snackbar key={id} open autoHideDuration={SHOWN_MS} onClose={(_, reason) => reason === 'timeout' && drop(id)} sx={{ position: 'static', transform: 'none' }}>
                <Alert severity={tone} variant="filled" role={tone === 'error' ? 'alert' : 'status'} closeText="Dismiss" onClose={() => drop(id)} sx={{ width: 360 }}>
                  {text}
                </Alert>
              </Snackbar>
            ))}
          </Stack>
          <Hidden>
            <span role="status">{said}</span>
          </Hidden>
        </div>
      </Portal>
    </ToastContext.Provider>
  )
}
