import { useState } from 'react'
import { useNavigate } from 'react-router'
import * as commands from '../api/commands'
import { FormDialog, TextInput } from '../components/ui'
import { imageNameError } from '../domain/images'
import { slugError, slugOf } from '../domain/validate'
import { useAct } from '../hooks/useAct'

/** Records an app that is not in Git and opens it. Its page is where it gets environments and versions (D-156, D-176). */
export function NewAppDialog({ product, onClose }: { product: string; onClose: () => void }) {
  const act = useAct()
  const navigate = useNavigate()
  const [name, setName] = useState('')
  const [image, setImage] = useState('')
  const slug = slugOf(name)
  const wrongImage = imageNameError(image)
  const create = () =>
    act(commands.createApplication(product, { slug, name: name.trim(), managed_by: 'control8', image_repo: image.trim() }), {
      done: `${name.trim()} recorded`,
      refresh: [['applications', product], ['products']],
      next: () => navigate(`/p/${product}/a/${slug}`),
    })
  return (
    <FormDialog title="New app" icon="add" submit="Record app" error={slugError(slug, 'The name') ?? wrongImage} onSubmit={create} onClose={onClose}>
      <TextInput label="Name" hint={slug ? `Recorded as ${slug}` : 'Nothing is deployed yet.'} value={name} onChange={setName} autoFocus />
      <TextInput
        label="Image"
        hint="The image name, without a version. It cannot change later; you choose a version with each deploy."
        error={image.trim() && wrongImage}
        placeholder="ghcr.io/org/app"
        mono
        value={image}
        onChange={setImage}
      />
    </FormDialog>
  )
}
