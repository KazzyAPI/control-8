import { useState } from 'react'
import * as commands from '../api/commands'
import { FormDialog, SelectInput, TextInput } from '../components/ui'
import { imageNameError } from '../domain/images'
import { slugError, slugOf } from '../domain/validate'
import { useAct } from '../hooks/useAct'

/** Records an app in a namespace outside every product, also one that Argo CD runs. */
export function NewAssetDialog({ namespace, onClose }: { namespace: string; onClose: () => void }) {
  const act = useAct()
  const [name, setName] = useState('')
  const [owner, setOwner] = useState<'control8' | 'argo'>('control8')
  const [image, setImage] = useState('')
  const slug = slugOf(name)
  const wrongImage = image.trim() ? imageNameError(image) : null
  const create = () =>
    act(commands.createAsset(namespace, { slug, name: name.trim(), managed_by: owner, ...(image.trim() && { image_repo: image.trim() }) }), {
      done: `${name.trim()} recorded`,
      refresh: [['assets', namespace], ['applications']],
    })
  return (
    <FormDialog title="New asset" icon="app" submit="Create asset" error={slugError(slug, 'The name') ?? wrongImage} onSubmit={create} onClose={onClose}>
      <TextInput label="Name" hint={slug ? `Recorded as ${slug}` : 'An app or service'} value={name} onChange={setName} autoFocus />
      <SelectInput
        label="Managed by"
        hint={owner === 'argo' ? 'Control 8 shows it and never changes it.' : undefined}
        value={owner}
        options={[
          { value: 'control8', text: 'Control 8' },
          { value: 'argo', text: 'Argo CD' },
        ]}
        onChange={setOwner}
      />
      <TextInput
        label="Image name (optional)"
        hint="Without a version. It cannot change once it is set."
        error={wrongImage}
        placeholder="ghcr.io/org/app"
        mono
        value={image}
        onChange={setImage}
      />
    </FormDialog>
  )
}
