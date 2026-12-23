import Button from '@mui/material/Button'
import Typography from '@mui/material/Typography'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import type { Schemas } from '../api/client'
import * as commands from '../api/commands'
import * as queries from '../api/queries'
import { createPlace } from '../api/workflows'
import { CopyBlock, ExternalButton, FormDialog, Modal, PhraseInput, phraseError, SelectInput, TextInput, Toggle } from '../components/ui'
import { environmentOptions } from '../domain/names'
import { APP_FILE, editUrl, environmentLines } from '../domain/repository'
import { requiredError, slugError, slugOf } from '../domain/validate'
import { useAct } from '../hooks/useAct'
import { useSession } from '../hooks/useSession'

type Environment = Schemas['Environment']

type EnvironmentDialogProps = {
  product: string
  /** The app to add the environment for. One from Git also needs a few lines in its YAML. */
  app?: Schemas['Asset']
  /** Environments of the product that the app is not in yet. */
  unused?: Environment[]
  onClose: () => void
}

/**
 * Adds an environment. Development and testing are the team's own to add, in a new namespace. A global admin can also add production,
 * or point at a namespace where something runs already (D-168, D-171).
 */
export function EnvironmentDialog({ product, app, unused = [], onClose }: EnvironmentDialogProps) {
  const [chosen, setChosen] = useState<Environment | null>(null)
  const [created, setCreated] = useState(false)
  if (chosen && app) return <LinesForGit app={app} environment={chosen} created={created} onClose={onClose} />
  const inGit = !!app?.git_path
  return (
    <NewEnvironment
      product={product}
      unused={inGit ? unused : []}
      onChoose={setChosen}
      onCreated={(environment) => {
        setCreated(true)
        if (inGit) setChosen(environment)
        else onClose()
      }}
      onClose={onClose}
    />
  )
}

type LinesProps = { app: Schemas['Asset']; environment: Environment; created: boolean; onClose: () => void }

/** What to add to the YAML of an app, so that it runs in an environment. */
function LinesForGit({ app, environment, created, onClose }: LinesProps) {
  const url = editUrl(useQuery(queries.gitops).data?.web_url, app.git_path ?? '')
  return (
    <Modal
      title="Add an environment"
      icon="add"
      onClose={onClose}
      actions={
        <>
          {url && <ExternalButton href={url}>Edit {APP_FILE}</ExternalButton>}
          <Button variant="contained" onClick={onClose}>
            Done
          </Button>
        </>
      }
    >
      <Typography>
        {created && `${environment.name} is ready. `}Add this to{' '}
        <code>
          {app.git_path}/{APP_FILE}
        </code>{' '}
        and merge. List the same files as in your other environments.
      </Typography>
      <CopyBlock label={`lines for ${APP_FILE}`} text={environmentLines(app, environment)} />
      {environment.effective_tier === 'prod' && (
        <Typography>
          <code>accessLevel: prod</code> is what lets this app into production. The usual production rules still apply.
        </Typography>
      )}
    </Modal>
  )
}

type NewEnvironmentProps = {
  product: string
  unused: Environment[]
  onChoose: (environment: Environment) => void
  onCreated: (environment: Environment) => void
  onClose: () => void
}

function NewEnvironment({ product, unused, onChoose, onCreated, onClose }: NewEnvironmentProps) {
  const act = useAct()
  const admin = useSession().global_admin
  const record = useQuery(queries.products).data?.items.find(({ slug }) => slug === product)
  const clusters = useQuery(queries.targets)
  const targets = (clusters.data?.items ?? []).filter(({ environment_tier: tier }) => admin || tier !== 'prod')
  const [name, setName] = useState('')
  const [wantsProd, setWantsProd] = useState(false)
  const [picked, setPicked] = useState('')
  const [existing, setExisting] = useState('')
  const [group, setGroup] = useState<string | null>(null)
  const [typed, setTyped] = useState('')

  const slug = slugOf(name)
  const own = `${product}-${slug}`
  const namespace = existing.trim() || own
  const target = targets.find((it) => it.name === picked) ?? targets.find((it) => (it.environment_tier === 'prod') === wantsProd) ?? targets.at(0)
  const prod = wantsProd || target?.environment_tier === 'prod'
  const approvers = group ?? record?.approver_group ?? ''
  const tooLong = namespace.length > 32 && 'Choose a shorter name'

  const error =
    slugError(slug, 'The name') ??
    (tooLong || slugError(namespace, 'The namespace')) ??
    (target ? null : clusters.isPending ? 'Still reading the clusters' : 'There is no cluster that you can use') ??
    (prod ? (requiredError(approvers, 'Who approves production') ?? phraseError(typed, product)) : null)

  const create = async () => {
    if (!target) return false
    const place = { name: slug, target: target.name }
    const request =
      prod || existing.trim()
        ? createPlace(product, { ...place, tier: prod ? 'prod' : 'non-prod', namespace, approvers })
        : commands.createEnvironment(product, { ...place, tier: 'non-prod' })
    await act(request, { done: `${slug} is ready`, refresh: [['environments', product], ['namespaces']], next: onCreated })
    return false
  }

  return (
    <FormDialog title="Add an environment" icon="add" submit="Add environment" error={error} onSubmit={create} onClose={onClose}>
      {unused.length > 0 && (
        <SelectInput
          label="Environment"
          value=""
          options={[{ value: '', text: 'New environment' }, ...environmentOptions(unused)]}
          onChange={(chosen) => {
            const environment = unused.find((it) => it.name === chosen)
            if (environment) onChoose(environment)
          }}
        />
      )}
      <TextInput
        label="Name"
        hint={slug ? `Runs in its own namespace, ${namespace}` : 'For example test, qa or perf'}
        error={tooLong}
        value={name}
        onChange={setName}
        autoFocus
      />
      {targets.length > 1 && (
        <SelectInput label="Cluster" value={target?.name ?? ''} options={targets.map((it) => ({ value: it.name, text: it.name }))} onChange={setPicked} />
      )}
      {!admin && <Typography>For development and testing. An admin sets up production.</Typography>}
      {admin && (
        <>
          <TextInput
            label="Existing namespace (optional)"
            hint="To take over what already runs there."
            placeholder={slug && own}
            mono
            value={existing}
            onChange={setExisting}
          />
          <Toggle
            label="Production"
            hint="A release there waits for a second person, until you choose automatic checks."
            value={prod}
            onChange={setWantsProd}
          />
        </>
      )}
      {admin && prod && (
        <>
          <TextInput label="Who approves production" hint="A group from your sign-in provider" value={approvers} onChange={setGroup} />
          <PhraseInput phrase={product} purpose="add production" value={typed} onChange={setTyped} />
        </>
      )}
    </FormDialog>
  )
}
