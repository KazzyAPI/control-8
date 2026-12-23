import { useState, type FormEvent } from 'react'

/** Sends a form unless something is wrong with it, and says what is wrong only once somebody has tried. */
export function useSubmit(error: string | null, send: () => Promise<unknown>) {
  const [tried, setTried] = useState(false)
  const [busy, setBusy] = useState(false)
  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setTried(true)
    if (error || busy) return
    setBusy(true)
    try {
      await send()
    } finally {
      setBusy(false)
    }
  }
  return { submit: (event: FormEvent) => void submit(event), busy, error: tried ? error : null }
}
