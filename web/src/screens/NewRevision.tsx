import Button from '@mui/material/Button'
import Link from '@mui/material/Link'
import { useQuery } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useNavigate, useParams, useSearchParams } from 'react-router'
import { ApiError, type Schemas } from '../api/client'
import * as commands from '../api/commands'
import * as queries from '../api/queries'
import { Loaded } from '../components/Loaded'
import { Columns, Form, Notice, Page, SectionCard, SelectInput, TextInput, Toggle } from '../components/ui'
import { draftOf } from '../domain/draft'
import { linesOf, revisionError, type RevisionForm } from '../domain/validate'
import { useAct } from '../hooks/useAct'

/** A revision that is being written, and the one it started from. */
type Draft = RevisionForm & { base?: number }

const EMPTY: Draft = { profile: '', manifests: '', timeout: '', digests: false, databases: '' }

/** What the server puts in place of a value that looks like a credential (RED-009). */
const HIDDEN = '__C8_HIDDEN__'

const editable = (from: Schemas['Revision']): Draft => ({
  profile: from.safety_profile,
  manifests: from.manifests_input ?? '',
  timeout: String(from.rollout_timeout_seconds),
  digests: from.digest_poll,
  databases: from.database_services.join(', '),
  base: from.number,
})

/** Writes a revision. It starts from the one that was open, or from the draft that somebody left in this tab. */
export function NewRevision() {
  const { ns = '', stack: slug = '' } = useParams()
  const at = { namespace: ns, slug }
  const from = Number(useSearchParams()[0].get('from'))
  const store = draftOf<Draft>(`${ns}/${slug}`)
  const [draft, setDraft] = useState(store.read)
  const revision = useQuery({ ...queries.revision(at, from), enabled: from > 0 && !draft })
  const discard = () => {
    store.clear()
    setDraft(null)
  }
  return (
    <Page
      title="New revision"
      tab={`New revision — ${slug}`}
      subtitle={
        <>
          For <Link href={`/n/${ns}/s/${slug}`}>{slug}</Link>. Checked against policy when you create it; nothing is deployed yet.
        </>
      }
    >
      {draft && <Notice action={<Button onClick={discard}>Start over</Button>}>This is what you wrote here earlier and did not save.</Notice>}
      {from > 0 && !draft ? (
        <Loaded query={revision}>{(revision) => <RevisionEditor at={at} initial={editable(revision)} />}</Loaded>
      ) : (
        <RevisionEditor key={draft ? 'draft' : 'empty'} at={at} initial={draft ?? EMPTY} />
      )}
    </Page>
  )
}

function RevisionEditor({ at, initial }: { at: queries.StackRef; initial: Draft }) {
  const act = useAct()
  const navigate = useNavigate()
  const [form, setForm] = useState(initial)
  const [violations, setViolations] = useState<Schemas['Violation'][]>([])
  const change = (part: Partial<Draft>) => setForm({ ...form, ...part })
  const key = `${at.namespace}/${at.slug}`
  useEffect(() => {
    if (form !== initial) draftOf<Draft>(key).write(form)
  }, [key, form, initial])

  const create = () => {
    setViolations([])
    const request = commands.createRevision(at, {
      safety_profile: form.profile as Schemas['SafetyProfile'],
      manifests: form.manifests,
      digest_poll: form.digests,
      base_revision: form.base,
      rollout_timeout_seconds: form.timeout ? Number(form.timeout) : undefined,
      database_services: linesOf(form.databases.replaceAll(',', '\n')),
    })
    request.catch((error: unknown) => setViolations((error instanceof ApiError && error.problem.violations) || []))
    return act(request, {
      done: 'Revision created',
      refresh: [['revisions', at.namespace, at.slug]],
      next: ({ number }) => {
        draftOf(key).clear()
        return navigate(`/n/${key.replace('/', '/s/')}/revisions/${number}`)
      },
    })
  }

  return (
    <Form label="New revision" submit="Create revision" error={revisionError(form)} onSubmit={create}>
      <Columns>
        <SectionCard title="Manifests" icon="document">
          <TextInput
            label="Manifests (YAML)"
            hint={
              form.manifests.includes(HIDDEN) && `${HIDDEN} stands for a value that looks like a credential. Leave it to keep the value, or type a new one.`
            }
            mono
            lines={16}
            value={form.manifests}
            onChange={(manifests) => change({ manifests })}
          />
        </SectionCard>
        <SectionCard title="How to deploy" icon="shield">
          <SelectInput
            label="Safety profile"
            hint="Managed rollout watches health and rolls back on its own. As-is applies exactly what you wrote."
            value={form.profile}
            options={[
              { value: '', text: 'Choose…' },
              { value: 'managed_rollout', text: 'Managed rollout' },
              { value: 'as_is', text: 'As-is — no safety net' },
            ]}
            onChange={(profile) => change({ profile })}
          />
          <TextInput label="Rollout timeout in seconds (optional)" type="number" value={form.timeout} onChange={(timeout) => change({ timeout })} />
          <TextInput
            label="Database workloads (optional)"
            hint="Separated by commas. Changes to these can need approval."
            value={form.databases}
            onChange={(databases) => change({ databases })}
          />
          <Toggle
            label="Follow image digests"
            hint="Managed rollout only. Reports newer digests; prod stacks never update on their own."
            value={form.digests}
            onChange={(digests) => change({ digests })}
          />
        </SectionCard>
      </Columns>
      {violations.length > 0 && (
        <Notice tone="error" role="alert" title="Policy violations">
          {violations.map(({ rule, service, message }) => (
            <div key={`${rule}/${service}/${message}`}>
              {rule}
              {service && ` (${service})`}: {message}
            </div>
          ))}
        </Notice>
      )}
    </Form>
  )
}
