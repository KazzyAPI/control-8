import Box from '@mui/material/Box'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import type { Schemas } from '../api/client'
import * as commands from '../api/commands'
import * as queries from '../api/queries'
import { AdminPage } from '../components/AdminPage'
import { Loaded } from '../components/Loaded'
import { ConfirmButton, DataTable, EmptyState, Form, SectionCard, SelectInput, Tag, TextInput, Tip, type Column } from '../components/ui'
import { ROLE_HELP, ROLES } from '../domain/roles'
import { moment } from '../domain/time'
import { requiredError } from '../domain/validate'
import { useAct } from '../hooks/useAct'
import { useOutsideNamespaces } from '../hooks/useAllEnvironments'
import { useSession } from '../hooks/useSession'

type Binding = Schemas['RoleBinding']

/** Who has which role, outside of what the products themselves set. */
export const People = () => (
  <AdminPage title="People" subtitle="Who can do what. Roles come from groups of your sign-in provider; tokens are set up in the cluster.">
    {() => (
      <>
        <Box sx={{ display: 'grid', gap: 1.5, alignItems: 'start', gridTemplateColumns: { lg: 'minmax(0, 2fr) minmax(0, 1fr)' } }}>
          <Bindings />
          <SectionCard title="Add role binding" icon="add">
            <NewBinding />
          </SectionCard>
        </Box>
        <Approvers />
        <Tokens />
      </>
    )}
  </AdminPage>
)

/** Where a binding applies. */
function placeOf({ product, namespace }: Pick<Binding, 'product' | 'namespace'>) {
  if (product) return `Product ${product}`
  return namespace ? `Namespace ${namespace}` : 'Everything'
}

function Bindings() {
  const act = useAct()
  const columns: Column<Binding>[] = [
    { key: 'who', header: 'Group', rowHeader: true, cell: (it) => it.idp_group || it.user },
    { key: 'where', header: 'Applies to', cell: placeOf },
    {
      key: 'role',
      header: 'Role',
      cell: (it) => (
        <Tip tip={ROLE_HELP[it.role]}>
          <Tag label={it.role} />
        </Tip>
      ),
    },
    {
      key: 'delete',
      align: 'right',
      cell: (it) => {
        const who = it.idp_group || it.user
        return (
          <ConfirmButton
            variant="text"
            aria-label={`Delete binding ${who} ${it.role}`}
            confirm={{
              title: `Delete binding for ${who}`,
              description: `They lose the ${it.role} role on ${placeOf(it).toLowerCase()}.`,
              submit: 'Delete binding',
              onConfirm: () => act(commands.removeRoleBinding(it.id), { done: 'Role binding deleted', refresh: [['role-bindings']] }),
            }}
          >
            Delete
          </ConfirmButton>
        )
      },
    },
  ]
  return (
    <DataTable
      label="Role bindings"
      columns={columns}
      rows={useQuery(queries.roleBindings).data?.items}
      rowKey={(it) => it.id}
      empty={
        <EmptyState icon="team" hint="Bind a group of your sign-in provider to a role.">
          No role bindings.
        </EmptyState>
      }
    />
  )
}

/** Everything, a product or a namespace, as one value of a select. */
type Place = '' | `p:${string}` | `n:${string}`

const slugIn = (place: Place, kind: 'p' | 'n') => (place.startsWith(`${kind}:`) ? place.slice(2) : null)

function NewBinding() {
  const act = useAct()
  const products = useQuery(queries.products).data?.items.filter(({ builtin }) => !builtin) ?? []
  const namespaces = useQuery(queries.namespaces).data?.items ?? []
  const [group, setGroup] = useState('')
  const [place, setPlace] = useState<Place>('')
  const [role, setRole] = useState<Schemas['Role']>('viewer')
  const misplaced = role === 'global_admin' && place ? 'global_admin applies everywhere' : null
  const add = () =>
    act(commands.addRoleBinding({ idp_group: group.trim(), role, product: slugIn(place, 'p'), namespace: slugIn(place, 'n') }), {
      done: 'Role binding added',
      refresh: [['role-bindings']],
      next: () => setGroup(''),
    })
  return (
    <Form label="Add role binding" submit="Add binding" error={requiredError(group, 'Group') ?? misplaced} onSubmit={add}>
      <TextInput label="IdP group" value={group} onChange={setGroup} />
      <SelectInput
        label="Applies to"
        hint="People only see the products they have a role on."
        value={place}
        onChange={setPlace}
        options={[
          { value: '', text: 'Everything' },
          { group: 'Products', options: products.map(({ slug, name }) => ({ value: `p:${slug}`, text: name })) },
          { group: 'Namespaces', options: namespaces.map(({ slug }) => ({ value: `n:${slug}`, text: slug })) },
        ]}
      />
      <SelectInput label="Role" hint={ROLE_HELP[role]} value={role} onChange={setRole} options={ROLES.map((it) => ({ value: it, text: it }))} />
    </Form>
  )
}

function Approvers() {
  return (
    <SectionCard title="Approvers outside a product" icon="approvals" subtitle="For apps that are in no product. A product sets its own under Team.">
      <Loaded query={useOutsideNamespaces()}>
        {(namespaces) => (
          <Box sx={{ display: 'grid', gap: 1.5, gridTemplateColumns: { lg: '1fr 1fr' } }}>
            {namespaces
              .filter(({ environment_tier: tier }) => tier === 'prod')
              .map((namespace) => (
                <ApproverGroup key={namespace.slug} namespace={namespace} label={namespace.slug} />
              ))}
          </Box>
        )}
      </Loaded>
    </SectionCard>
  )
}

/** Sets which group approves production for a namespace outside every product. */
export function ApproverGroup({ namespace, label }: { namespace: Schemas['Namespace']; label: string }) {
  const act = useAct()
  const [group, setGroup] = useState(namespace.approver_group ?? '')
  const save = () =>
    act(commands.updateNamespace(namespace.slug, { approver_group: group.trim() }), {
      done: `Approver group: ${group.trim()}`,
      refresh: [['namespaces'], ['namespace', namespace.slug]],
    })
  return (
    <Form inline label={`Approver group of ${namespace.slug}`} submit="Save" error={requiredError(group, 'A group')} onSubmit={save}>
      <TextInput label={label} value={group} onChange={setGroup} />
    </Form>
  )
}

const TOKENS: Column<Schemas['Token']>[] = [
  { key: 'name', header: 'Name', rowHeader: true, cell: (token) => token.name },
  { key: 'owner', header: 'Owner', cell: (token) => token.owner_name ?? `${token.owner_sub} (has to sign in first)` },
  { key: 'where', header: 'Namespace', cell: (token) => token.namespace ?? 'all' },
  { key: 'role', header: 'Role', cell: (token) => <Tag label={token.role} /> },
  { key: 'expires', header: 'Expires', cell: (token) => moment(token.expires_at) },
]

/** The tokens that the cluster configures. Whoever adds one has to know how the sign-in provider calls its owner (AUTH-031). */
function Tokens() {
  const { subject } = useSession()
  return (
    <SectionCard
      flush
      title="Configured tokens"
      icon="key"
      subtitle={`Read only: tokens are set up in the cluster, with C8_TOKENS.${subject ? ` To own one yourself, use this as owner_sub: ${subject}` : ''}`}
    >
      <DataTable
        label="Tokens"
        columns={TOKENS}
        rows={useQuery(queries.tokens).data?.items}
        rowKey={(token) => token.id}
        empty={<EmptyState icon="key">No tokens configured.</EmptyState>}
      />
    </SectionCard>
  )
}
