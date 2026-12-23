import Button from '@mui/material/Button'
import Stack from '@mui/material/Stack'
import ToggleButton from '@mui/material/ToggleButton'
import ToggleButtonGroup from '@mui/material/ToggleButtonGroup'
import { useQuery } from '@tanstack/react-query'
import { useEffect, useRef, useState, type RefObject } from 'react'
import type { Schemas } from '../api/client'
import * as queries from '../api/queries'
import { AuditList } from '../components/AuditList'
import { Loaded } from '../components/Loaded'
import { Icon, Page, SectionCard, TextInput, Tip } from '../components/ui'

type AuditEvent = Schemas['AuditEvent']

const FILTERS: Record<keyof queries.AuditFilter, string> = { namespace: 'Namespace', action: 'Action', actor_id: 'Actor id', grant_id: 'Grant id' }
const NAMES = Object.keys(FILTERS) as (keyof queries.AuditFilter)[]
const OUTCOMES: AuditEvent['outcome'][] = ['success', 'denied', 'failed']

/** Live events reach every audit list whatever it is narrowed down to, so the filter counts here as well. */
const matches = (event: AuditEvent, filter: queries.AuditFilter, outcome: string | null) =>
  (!filter.namespace || event.namespace === filter.namespace) &&
  (!filter.action || event.action === filter.action) &&
  (!filter.actor_id || event.actor_id === filter.actor_id) &&
  (!filter.grant_id || event.target_id === filter.grant_id) &&
  (!outcome || event.outcome === outcome)

/** Moves the focus to a field with the "/" key, unless somebody is typing. */
function useSlash(field: RefObject<HTMLInputElement | null>) {
  useEffect(() => {
    const listen = (event: KeyboardEvent) => {
      if (event.key !== '/' || (event.target instanceof Element && event.target.matches('input, textarea, select'))) return
      event.preventDefault()
      field.current?.focus()
    }
    window.addEventListener('keydown', listen)
    return () => window.removeEventListener('keydown', listen)
  }, [field])
}

/** Every change anybody made, newest first and live. Pausing holds the list still at the newest event seen, and counts what comes after. */
export function Audit() {
  const [filter, setFilter] = useState(queries.NO_FILTER)
  const [outcome, setOutcome] = useState<string | null>(null)
  const [pausedAt, setPausedAt] = useState<number | null>(null)
  const first = useRef<HTMLInputElement>(null)
  useSlash(first)
  const query = useQuery(queries.audit(filter))
  const events = query.data?.items.filter((event) => matches(event, filter, outcome)) ?? []
  const shown = pausedAt === null ? events : events.filter(({ id }) => id <= pausedAt)
  const held = events.length - shown.length
  const paused = pausedAt !== null

  return (
    <Page
      title="Audit"
      subtitle={
        <>
          Every state-changing action, newest first, live. Press <kbd>/</kbd> to filter.
        </>
      }
    >
      <SectionCard
        title="Events"
        icon="audit"
        actions={
          <>
            <span role="status">{paused && `${held} new event${held === 1 ? '' : 's'}`}</span>
            <ToggleButtonGroup exclusive size="small" aria-label="Filter by outcome" value={outcome} onChange={(_, picked: string | null) => setOutcome(picked)}>
              {OUTCOMES.map((it) => (
                <ToggleButton key={it} value={it} sx={{ py: 0.25 }}>
                  {it}
                </ToggleButton>
              ))}
            </ToggleButtonGroup>
            <Tip tip={paused ? 'Show the new events' : 'Hold the list still while you read; new events are counted.'}>
              <Button
                aria-pressed={paused}
                color={paused ? 'warning' : 'primary'}
                startIcon={<Icon name={paused ? 'play' : 'pause'} />}
                onClick={() => setPausedAt(paused ? null : (query.data?.items.at(0)?.id ?? 0))}
              >
                {paused ? 'Resume' : 'Pause'}
              </Button>
            </Tip>
          </>
        }
      >
        <Stack component="form" aria-label="Audit filters" direction={{ xs: 'column', sm: 'row' }} spacing={1.5} sx={{ pt: 1 }} onSubmit={(event) => event.preventDefault()}>
          {NAMES.map((name, index) => (
            <TextInput
              key={name}
              label={FILTERS[name]}
              inputRef={index ? undefined : first}
              value={filter[name]}
              onChange={(value) => setFilter({ ...filter, [name]: value.trim() })}
            />
          ))}
        </Stack>
        <Loaded query={query}>{() => <AuditList events={shown} hint="Try clearing a filter." />}</Loaded>
      </SectionCard>
    </Page>
  )
}
