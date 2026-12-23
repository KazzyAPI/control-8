import Autocomplete from '@mui/material/Autocomplete'
import ListItemText from '@mui/material/ListItemText'
import TextField from '@mui/material/TextField'
import Typography from '@mui/material/Typography'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useParams } from 'react-router'
import type { Schemas } from '../api/client'
import * as commands from '../api/commands'
import * as queries from '../api/queries'
import { Loaded } from '../components/Loaded'
import { ConfirmButton, DataTable, DialogButton, EmptyState, FormDialog, Icon, Page, SectionCard, SelectInput, TextInput, type Column, type Option } from '../components/ui'
import { can } from '../domain/access'
import { ROLE_TEXT } from '../domain/roles'
import { useAct } from '../hooks/useAct'
import { useSession } from '../hooks/useSession'

type Member = Schemas['ProductMember']
type User = Schemas['User']
type Role = Schemas['Role']

/** Who is in a product, who may release and who approves production (MEM-004 to MEM-007). */
export function Team() {
  const { product = '' } = useParams()
  const members = useQuery(queries.members(product))
  const record = useQuery(queries.products).data?.items.find(({ slug }) => slug === product)
  return (
    <Loaded page query={members}>
      {({ items }) => <TeamPage slug={product} product={record} members={items} />}
    </Loaded>
  )
}

type TeamProps = { slug: string; product?: Schemas['Product']; members: Member[] }

/** Admins of a product manage everybody but its admins and owners; owners and global admins manage everybody. */
function TeamPage({ slug, product, members }: TeamProps) {
  const me = useSession()
  const act = useAct()
  const name = product?.name ?? slug
  const manages = can(me, 'admin', { product: slug })
  const managesAll = me.global_admin || !!product?.owners.some(({ id }) => id === me.id)
  const owners = members.filter(({ via }) => via === 'owner')
  const refresh = [['members', slug], ['products']]

  const mayChange = (member: Member) => manages && member.via === 'user' && (managesAll || member.role !== 'admin')
  const mayRemove = (member: Member) => (member.via === 'owner' ? managesAll && owners.length > 1 : mayChange(member))
  const setRole = (user: User, role: Role) =>
    act(commands.setMember(slug, user.id, role), { done: `${user.display_name}: ${ROLE_TEXT[role].toLowerCase()}`, refresh })
  const add = (user: User, role: Role | 'owner') =>
    role === 'owner' ? act(commands.addOwner(slug, user.id), { done: `${user.display_name} is an owner`, refresh }) : setRole(user, role)

  const roles: Option<Role>[] = (['viewer', 'operator', ...(managesAll ? (['admin'] as const) : [])] as const).map((role) => ({ value: role, text: ROLE_TEXT[role] }))
  const columns: Column<Member>[] = [
    { key: 'who', header: 'Person', rowHeader: true, cell: ({ user }) => user.display_name },
    {
      key: 'role',
      header: 'Role',
      cell: (member) => {
        if (member.via === 'owner') return 'Owner'
        if (!mayChange(member)) return ROLE_TEXT[member.role]
        const { user, role } = member
        return <SelectInput hiddenLabel label={`Role of ${user.display_name}`} value={role} options={roles} onChange={(to) => void setRole(user, to)} />
      },
    },
    { key: 'via', header: 'Comes from', hideBelow: 'sm', cell: ({ via, group }) => (via === 'group' ? `Group ${group}` : 'Added here') },
    {
      key: 'remove',
      align: 'right',
      cell: (member) => {
        if (!mayRemove(member)) return null
        const { user, via } = member
        const remove = via === 'owner' ? commands.removeOwner : commands.removeMember
        return (
          <ConfirmButton
            variant="text"
            aria-label={`Remove ${user.display_name}`}
            confirm={{
              title: `Remove ${user.display_name}`,
              description:
                via === 'owner'
                  ? `They are no longer an owner of ${name}, and no longer approve its releases.`
                  : `They lose their role on ${name}, and any production access they have to it ends now.`,
              submit: 'Remove',
              onConfirm: () => act(remove(slug, user.id), { done: `${user.display_name} removed`, refresh }),
            }}
          >
            Remove
          </ConfirmButton>
        )
      },
    },
  ]

  return (
    <Page
      title={`Team of ${name}`}
      subtitle="Only these people see this product."
      actions={
        manages && (
          <DialogButton
            variant="contained"
            startIcon={<Icon name="add" />}
            dialog={(close) => <AddPerson roles={roles} owner={managesAll} onAdd={add} onClose={close} />}
          >
            Add a person
          </DialogButton>
        )
      }
    >
      <DataTable
        label={`People in ${name}`}
        columns={columns}
        rows={members}
        rowKey={({ user, via, group, role }) => [user.id, via, group, role].join()}
        empty={
          <EmptyState icon="team" hint="People who come in through a group show up here after they sign in once.">
            Nobody has signed in yet
          </EmptyState>
        }
      />
      <SectionCard
        title="Who approves production"
        icon="shield"
        actions={
          managesAll &&
          product && (
            <DialogButton dialog={(close) => <ApproverDialog product={product} onClose={close} />}>Change group</DialogButton>
          )
        }
      >
        <Typography>
          The owners
          {product?.approver_group && (
            <>
              , and everyone in the group <strong>{product.approver_group}</strong>
            </>
          )}
          . Nobody approves their own release.
        </Typography>
      </SectionCard>
    </Page>
  )
}

function ApproverDialog({ product, onClose }: { product: Schemas['Product']; onClose: () => void }) {
  const act = useAct()
  const [group, setGroup] = useState(product.approver_group ?? '')
  const save = () => act(commands.updateProduct(product.slug, { approver_group: group.trim() }), { done: 'Saved', refresh: [['products']] })
  return (
    <FormDialog title="Who approves production" icon="shield" submit="Save" error={null} onSubmit={save} onClose={onClose}>
      <TextInput label="Group" hint="From your sign-in provider. Leave it empty to let only the owners approve." value={group} onChange={setGroup} autoFocus />
    </FormDialog>
  )
}

type AddPersonProps = { roles: Option<Role>[]; owner: boolean; onAdd: (user: User, role: Role | 'owner') => Promise<boolean>; onClose: () => void }

/** Adds somebody who has signed in at least once: only then does Control 8 know them. */
function AddPerson({ roles, owner, onAdd, onClose }: AddPersonProps) {
  const [text, setText] = useState('')
  const [user, setUser] = useState<User | null>(null)
  const [role, setRole] = useState<Role | 'owner'>('operator')
  const search = text.trim()
  const { data, isFetching } = useQuery({ ...queries.users(search), enabled: search.length > 1 && !user })
  const options: Option<Role | 'owner'>[] = [
    ...roles.map((option) => (option.value === 'admin' ? { ...option, text: 'Can manage: also approves, and adds people' } : option)),
    ...(owner ? [{ value: 'owner' as const, text: 'Owner: also approves production, and adds owners' }] : []),
  ]
  return (
    <FormDialog
      title="Add a person"
      icon="person"
      submit="Add"
      error={user ? null : 'Choose a person'}
      onSubmit={async () => !!user && onAdd(user, role)}
      onClose={onClose}
    >
      <Autocomplete
        options={data?.items ?? []}
        value={user}
        onChange={(_, picked) => setUser(picked)}
        onInputChange={(_, typed) => setText(typed)}
        getOptionLabel={({ display_name }) => display_name}
        getOptionKey={({ id }) => id}
        isOptionEqualToValue={(a, b) => a.id === b.id}
        filterOptions={(found) => found}
        loading={isFetching}
        noOptionsText={search.length > 1 ? 'Nobody by that name has signed in yet.' : 'Type a name'}
        renderOption={({ key, ...props }, { display_name, email }) => (
          <li key={key} {...props}>
            <ListItemText primary={display_name} secondary={email} />
          </li>
        )}
        renderInput={(params) => (
          <TextField
            {...params}
            label="Name or email"
            helperText="Someone who has signed in to Control 8 at least once. For a whole team, use bindings in the app's YAML."
            autoFocus
          />
        )}
      />
      <SelectInput label="Role" value={role} options={options} onChange={setRole} />
    </FormDialog>
  )
}
