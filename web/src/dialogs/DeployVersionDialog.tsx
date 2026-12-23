import Button from '@mui/material/Button'
import Typography from '@mui/material/Typography'
import { useQueries, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import type { Schemas } from '../api/client'
import * as queries from '../api/queries'
import { prepareFirstVersion, prepareVersion } from '../api/workflows'
import { FormDialog, Loading, Modal, Notice, PhraseInput, phraseError, SelectInput, TextInput, TierBadge } from '../components/ui'
import { requestAccessPath } from '../domain/access'
import { imageName, imageRefs, imageTag, versionError } from '../domain/images'
import { automatic, releaseText } from '../domain/state'
import { useAct } from '../hooks/useAct'
import { useProdAccess } from '../hooks/useProdAccess'
import { useRelease } from '../hooks/useRelease'

/** Where an app that is not in Git goes: an environment of its product, or a namespace outside every product. */
export type DeployPlace = { namespace: string; tier: Schemas['EnvironmentTier']; environment?: Schemas['Environment'] }

type DeployVersionProps = { app: Schemas['Asset']; place: DeployPlace; stack?: Schemas['Stack']; onClose: () => void }

/** How many revisions are searched for a version that was there before. */
const REMEMBERED = 10

/** Deploys a version of an app that is not in Git. Everything but the version stays as in its last revision (D-154). */
export function DeployVersionDialog({ app, place, stack, onClose }: DeployVersionProps) {
  const targets = useQuery(queries.targets)
  const list = useQuery({ ...queries.revisions({ namespace: place.namespace, slug: stack?.slug ?? '' }), enabled: !!stack })
  const bodies = useQueries({ queries: stack ? (list.data?.items ?? []).slice(0, REMEMBERED).map(({ number }) => queries.revision(stack, number)) : [] })
  const waiting = targets.isPending || (stack && list.isPending) || bodies.some(({ isPending }) => isPending)
  if (waiting) {
    return (
      <Modal title={`Deploy ${app.name}`} icon="deploy" onClose={onClose}>
        <Loading />
      </Modal>
    )
  }
  return (
    <VersionForm
      app={app}
      place={place}
      stack={stack}
      clusters={targets.data?.items ?? []}
      revisions={bodies.flatMap(({ data }) => data ?? [])}
      onClose={onClose}
    />
  )
}

type VersionFormProps = DeployVersionProps & { clusters: Schemas['Target'][]; revisions: Schemas['Revision'][] }

function VersionForm({ app, place, stack, clusters, revisions, onClose }: VersionFormProps) {
  const act = useAct()
  const release = useRelease()
  const { namespace, tier, environment } = place
  const newest = revisions.at(0)
  const refs = revisions.flatMap(({ manifests_input }) => imageRefs(manifests_input ?? ''))
  const image = app.image_repo ?? (refs[0] ? imageName(refs[0]) : '')
  const current = imageTag(refs.find((ref) => imageName(ref) === image) ?? '')

  const [cluster, setCluster] = useState(stack?.target ?? environment?.target ?? clusters.at(0)?.name ?? '')
  const [text, setText] = useState(current === 'latest' ? '' : current)
  const [typed, setTyped] = useState('')
  const version = text.trim()
  const wrong = versionError(version)
  const onChecks = automatic(stack ?? environment ?? { release_mode: null }, newest?.safety_profile ?? 'managed_rollout')
  const access = useProdAccess({ namespace, target: cluster, environment_tier: tier, automatic: onChecks })
  const phrase = tier === 'prod' ? namespace : undefined

  const where = (
    <>
      <Typography>
        {app.name} in {environment?.name ?? namespace} <TierBadge tier={tier} />
      </Typography>
      {image && <Typography component="code">{image}</Typography>}
      {tier === 'prod' && <Typography>{releaseText(onChecks)}</Typography>}
    </>
  )
  const obstacle = (!image && 'This app has no image name, so a version cannot be deployed.') || (!cluster && 'This server has no cluster configured.')
  if (obstacle || !access.allowed) {
    return (
      <Modal
        title={`Deploy ${app.name}`}
        icon="deploy"
        onClose={onClose}
        actions={
          !obstacle &&
          access.state === 'none' && (
            <Button variant="contained" href={requestAccessPath({ namespace, target: cluster })}>
              Request prod access
            </Button>
          )
        }
      >
        {where}
        {obstacle && <Notice tone="warning">{obstacle}</Notice>}
        {access.state === 'pending' && <Notice>Your access request is waiting for approval.</Notice>}
      </Modal>
    )
  }

  const prepare = () => {
    if (stack) return prepareVersion(stack, revisions, image, version)
    const first = { app: app.slug, image: `${image}:${version}` }
    return prepareFirstVersion(environment ? { ...first, product: app.product, environment: environment.name } : { ...first, namespace, target: cluster })
  }
  return (
    <FormDialog
      title={`Deploy ${app.name}`}
      icon="deploy"
      submit={`Deploy ${version || 'version'}`}
      error={wrong ?? phraseError(typed, phrase)}
      onSubmit={() => act(prepare(), { refresh: [['inventory'], ['revisions', namespace]], next: release })}
      onClose={onClose}
    >
      {where}
      {!stack && !environment && clusters.length > 1 && (
        <SelectInput label="Cluster" value={cluster} options={clusters.map(({ name }) => ({ value: name, text: name }))} onChange={setCluster} />
      )}
      <TextInput label="Version" hint="The image name stays. latest is not a version." error={version && wrong} mono value={text} onChange={setText} />
      {phrase && <PhraseInput phrase={phrase} purpose="deploy" value={typed} onChange={setTyped} />}
    </FormDialog>
  )
}
