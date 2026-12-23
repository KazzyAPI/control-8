import { useState } from 'react'
import { useNavigate } from 'react-router'
import * as commands from '../api/commands'
import { FormDialog, TextInput } from '../components/ui'
import { slugError, slugOf } from '../domain/validate'
import { useAct } from '../hooks/useAct'

/** Creates a product and opens it. It starts with nothing in it. */
export function NewProductDialog({ onClose }: { onClose: () => void }) {
  const act = useAct()
  const navigate = useNavigate()
  const [name, setName] = useState('')
  const slug = slugOf(name)
  const create = () =>
    act(commands.createProduct({ slug, name: name.trim() }), {
      done: `${name.trim()} created`,
      refresh: [['products']],
      next: () => navigate(`/p/${slug}`),
    })
  return (
    <FormDialog title="New product" icon="add" submit="Create product" error={slugError(slug, 'The name')} onSubmit={create} onClose={onClose}>
      <TextInput label="Name" hint={slug ? `Recorded as ${slug}` : 'For example Shop. You add environments and apps to it next.'} value={name} onChange={setName} autoFocus />
    </FormDialog>
  )
}
