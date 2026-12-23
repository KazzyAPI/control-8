import Box from '@mui/material/Box'
import Button from '@mui/material/Button'
import Link from '@mui/material/Link'
import Typography from '@mui/material/Typography'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import type { Schemas } from '../api/client'
import * as queries from '../api/queries'
import { fieldError, lastSignIn, PROVIDERS, registrationPage, signInCommand, type SignInField, type SignInProvider, type SignInValues } from '../domain/signIn'
import { moment } from '../domain/time'
import { useSession } from '../hooks/useSession'
import { CodeBlock, CopyBlock, ExternalButton, Facts, Instructions, Notice, Row, SelectInput, TextInput } from './ui'

type Options = Schemas['SignInOptions']

/** Sets up how people sign in (SET-006). The client secret goes from a terminal into the cluster, never through this page. */
export function ConnectSignIn({ options }: { options: Options }) {
  const [again, setAgain] = useState(false)
  const { provider, problem, callback_url: callback } = options
  return (
    <>
      <Typography>People sign in with the accounts your company already has. Their groups there decide who may do what here.</Typography>
      {provider && problem && (
        <Notice tone="error" role="alert" title="Nobody can sign in with this provider now">
          {problem}
        </Notice>
      )}
      {provider && !problem && <Connected provider={provider} />}
      {provider && !problem && !again ? (
        <Row>
          <Button onClick={() => setAgain(true)}>Set it up again</Button>
        </Row>
      ) : (
        <HowToConnect callback={callback} />
      )}
    </>
  )
}

/** Who can manage Control 8, and what the provider said about the last person. That is where a wrong group name shows. */
function Connected({ provider }: { provider: string }) {
  const emergency = useSession().auth_method === 'break_glass'
  const admins = useQuery(queries.roleBindings).data?.items.flatMap(({ role, idp_group: group }) => (role === 'global_admin' && group ? [group] : [])) ?? []
  const last = lastSignIn(useQuery(queries.signIns).data?.items)
  return (
    <>
      <Facts facts={{ 'People sign in with': provider, 'Groups of global admins': admins.join(', '), 'Last sign-in': last && `${last.name}, ${moment(last.at)}` }} />
      {emergency && last && !last.groups.some((group) => admins.includes(group)) && (
        <Notice title={`${last.name} is not a global admin`}>
          {last.groups.length ? 'If that was you, make one of the groups below global admin.' : 'The provider sent no groups for this person.'}
        </Notice>
      )}
      {last && last.groups.length > 0 && (
        <CodeBlock label={`Groups of ${last.name}`} maxHeight="8rem">
          {last.groups.join('\n')}
        </CodeBlock>
      )}
      <Row>
        {emergency && (
          <Button component="a" href="/auth/login" variant="contained">
            Sign in as yourself
          </Button>
        )}
        <Link href="/admin/access">Choose who is a global admin</Link>
      </Row>
    </>
  )
}

const CHOICES = [{ value: '', text: 'Choose…' }, ...Object.keys(PROVIDERS).map((name) => ({ value: name, text: name }))]

function HowToConnect({ callback }: { callback: string }) {
  const [name, setName] = useState('')
  const [values, setValues] = useState<SignInValues>({ place: '', organization: '', clientId: '', group: '' })
  const change = (part: Partial<SignInValues>) => setValues({ ...values, ...part })
  const provider = Object.hasOwn(PROVIDERS, name) ? PROVIDERS[name] : undefined
  const field = (key: 'place' | 'organization', about?: SignInField) =>
    about && (
      <TextInput
        label={about.label}
        hint={`For example ${about.example}`}
        error={fieldError(about, values[key])}
        mono
        value={values[key]}
        onChange={(value) => change({ [key]: value })}
      />
    )
  return (
    <>
      <WrongAddress callback={callback} />
      <Box sx={{ display: 'grid', gap: 2, gridTemplateColumns: { sm: '1fr 1fr' } }}>
        <SelectInput label="Where do people have their account?" value={name} options={CHOICES} onChange={setName} />
        {field('place', provider?.place)}
        {field('organization', provider?.organization)}
      </Box>
      {provider && <Steps provider={provider} callback={callback} values={values} change={change} />}
    </>
  )
}

/** The provider sends people to the address that Control 8 knows as its own, so a wrong one has to be put right first. */
function WrongAddress({ callback }: { callback: string }) {
  const { origin } = new URL(callback)
  if (origin === window.location.origin) return null
  return (
    <Notice tone="warning" title="Control 8 expects people at another address">
      You opened {window.location.origin}, but <code>C8_PUBLIC_URL</code> says {origin}. After signing in, people are sent there. Change it first if that is not where
      they will open Control 8.
    </Notice>
  )
}

type StepsProps = { provider: SignInProvider; callback: string; values: SignInValues; change: (part: Partial<SignInValues>) => void }

function Steps({ provider, callback, values, change }: StepsProps) {
  const { register, groups, groupsPage, group } = provider
  const page = registrationPage(provider, values)
  const command = signInCommand(provider, values)
  return (
    <Instructions
      steps={[
        <>
          <span>{register} Give it this callback address, which some call redirect URI:</span>
          <CopyBlock label="callback address" text={callback} />
          {page && <ExternalButton href={page}>Open the page</ExternalButton>}
        </>,
        <>
          <span>{groups}</span>
          {groupsPage && <ExternalButton href={groupsPage.url}>{groupsPage.text}</ExternalButton>}
        </>,
        <>
          <span>Copy the client ID, and name the group of the people who run Control 8. It becomes global admin, unless a group already is.</span>
          <Box sx={{ display: 'grid', gap: 2, width: 1, gridTemplateColumns: { sm: '1fr 1fr' } }}>
            <TextInput label="Client ID" mono value={values.clientId} onChange={(clientId) => change({ clientId })} />
            <TextInput label="Group of global admins" hint={`For example ${group}`} mono value={values.group} onChange={(value) => change({ group: value })} />
          </Box>
        </>,
        <>
          <span>
            {command
              ? 'Run this in a terminal. It asks for the client secret, stores it in the cluster and restarts Control 8. This page then continues by itself.'
              : 'Run a command in a terminal. It appears here once the fields above are filled in.'}
          </span>
          {command && <CopyBlock label="sign-in command" text={command} />}
        </>,
      ]}
    />
  )
}
