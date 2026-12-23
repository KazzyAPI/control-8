import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useNavigate } from 'react-router'
import * as commands from '../api/commands'
import * as queries from '../api/queries'
import { FormDialog, SelectInput, TextInput } from '../components/ui'
import { slugError } from '../domain/validate'
import { useAct } from '../hooks/useAct'

const CHOOSE = { value: '', text: 'Choose…' }

/** Gives an app a stack in a namespace, and opens it. */
export function NewStackDialog({ namespace, onClose }: { namespace: string; onClose: () => void }) {
  const act = useAct()
  const navigate = useNavigate()
  const assets = useQuery(queries.assets(namespace)).data?.items ?? []
  const targets = useQuery(queries.targets).data?.items ?? []
  const [slug, setSlug] = useState('')
  const [asset, setAsset] = useState('')
  const [picked, setPicked] = useState('')
  const target = picked || (targets.length === 1 ? targets[0].name : '')
  const create = () =>
    act(commands.createStack(namespace, { slug, asset, target }), {
      done: `Stack ${slug} created`,
      refresh: [['inventory']],
      next: () => navigate(`/n/${namespace}/s/${slug}`),
    })
  return (
    <FormDialog
      title="New stack"
      icon="layers"
      submit="Create stack"
      error={slugError(slug) ?? (asset && target ? null : 'Choose an asset and a cluster')}
      onSubmit={create}
      onClose={onClose}
    >
      <TextInput label="Slug" hint="Lowercase letters, digits and dashes" value={slug} onChange={setSlug} autoFocus />
      <SelectInput label="Asset" value={asset} options={[CHOOSE, ...assets.map((it) => ({ value: it.slug, text: it.name }))]} onChange={setAsset} />
      <SelectInput label="Cluster" value={target} options={[CHOOSE, ...targets.map(({ name }) => ({ value: name, text: name }))]} onChange={setPicked} />
    </FormDialog>
  )
}
