import { createContext } from 'react'
import type { Problem, Schemas } from '../api/client'

/** Sends a refused release again, with the reason why its vulnerabilities are acceptable (REL-007). */
export type AskException = (reason: string) => Promise<Schemas['Deployment']>

/** A release that the checks refused. */
export type BlockedRelease = { problem: Problem; ask?: AskException }

/** Shows why a release was refused. */
export const BlockedContext = createContext<(blocked: BlockedRelease) => void>(() => {})
