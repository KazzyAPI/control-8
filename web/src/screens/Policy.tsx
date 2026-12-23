import Box from '@mui/material/Box'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import type { Schemas } from '../api/client'
import * as commands from '../api/commands'
import * as queries from '../api/queries'
import { AdminPage } from '../components/AdminPage'
import { Loaded } from '../components/Loaded'
import { CheckList, CollapsibleCard, Columns, Form, SectionCard, SelectInput, TextInput, Toggle, type Option } from '../components/ui'
import { linesOf } from '../domain/validate'
import { useAct } from '../hooks/useAct'

type Rules = Schemas['PolicyRules']

/** The rules that are lists, edited as one entry per line. */
const LISTS = {
  allowed_registries: { label: 'Allowed registries', hint: 'Images must come from one of these registry prefixes.' },
  required_labels: { label: 'Required labels', hint: 'Every workload must carry these labels.' },
  allowed_k8s_namespaces: { label: 'Allowed Kubernetes namespaces', hint: 'Stacks may only target these Kubernetes namespaces.' },
  allowed_bind_prefixes: { label: 'Allowed bind prefixes (Docker)', hint: 'Host paths a workload may mount.' },
} as const

type ListName = keyof typeof LISTS

const PROFILES: Option<Schemas['SafetyProfile']>[] = [
  { value: 'managed_rollout', text: 'Managed rollout' },
  { value: 'as_is', text: 'As-is' },
]

const SEVERITIES: Option<Rules['block_severity']>[] = [
  { value: 'any', text: 'Any known vulnerability' },
  { value: 'low', text: 'Low and above' },
  { value: 'medium', text: 'Medium and above' },
  { value: 'high', text: 'High and above' },
  { value: 'critical', text: 'Critical only' },
]

/** The rules that hold everywhere. */
export const Policy = () => (
  <AdminPage title="Policy" subtitle="Every revision is checked against these rules before it can be deployed. A namespace can only be stricter.">
    {() => <PolicyLoader />}
  </AdminPage>
)

const PolicyLoader = () => <Loaded query={useQuery(queries.globalPolicy)}>{(rules) => <PolicyForm saved={rules} />}</Loaded>

/** Edits the rules. Saving replaces all of them, so those without a field here are sent back as they were. */
function PolicyForm({ saved }: { saved: Rules }) {
  const act = useAct()
  const [rules, setRules] = useState(saved)
  const [texts, setTexts] = useState<Record<ListName, string>>({
    allowed_registries: saved.allowed_registries.join('\n'),
    required_labels: saved.required_labels.join('\n'),
    allowed_k8s_namespaces: saved.allowed_k8s_namespaces.join('\n'),
    allowed_bind_prefixes: saved.allowed_bind_prefixes.join('\n'),
  })
  const change = (part: Partial<Rules>) => setRules({ ...rules, ...part })
  const save = () =>
    act(
      commands.replaceGlobalPolicy({
        ...rules,
        allowed_registries: linesOf(texts.allowed_registries),
        required_labels: linesOf(texts.required_labels),
        allowed_k8s_namespaces: linesOf(texts.allowed_k8s_namespaces),
        allowed_bind_prefixes: linesOf(texts.allowed_bind_prefixes),
      }),
      { done: 'Policy saved', refresh: [['policy']] },
    )
  const list = (name: ListName) => (
    <TextInput
      label={`${LISTS[name].label} (one per line)`}
      hint={LISTS[name].hint}
      lines={2}
      mono
      value={texts[name]}
      onChange={(text) => setTexts({ ...texts, [name]: text })}
    />
  )
  return (
    <Form label="Global policy" submit="Save policy" error={null} onSubmit={save}>
      <Columns>
        <SectionCard title="Images and labels" icon="shield">
          <Box sx={{ display: 'grid', gap: 2, pt: 1 }}>
            {list('allowed_registries')}
            {list('required_labels')}
            <SelectInput
              label="Vulnerabilities that block a production release"
              hint="Applies when a scanner is connected. If the scanner cannot be reached, the release is blocked."
              value={rules.block_severity}
              options={SEVERITIES}
              onChange={(block_severity) => change({ block_severity })}
            />
          </Box>
        </SectionCard>
        <SectionCard title="Ways to deploy" icon="rollback">
          <CheckList
            label="Allowed safety profiles"
            hint="None selected means any."
            value={rules.allowed_safety_profiles}
            options={PROFILES}
            onChange={(allowed_safety_profiles) => change({ allowed_safety_profiles })}
          />
          <Toggle
            label="Protected database changes need approval"
            hint="Revisions that touch a database workload wait for an approver."
            value={rules.protected_db_approval}
            onChange={(protected_db_approval) => change({ protected_db_approval })}
          />
          <Toggle
            label="Allow privileged containers"
            hint="Off is safer; privileged containers can escape their sandbox."
            value={rules.allow_privileged}
            onChange={(allow_privileged) => change({ allow_privileged })}
          />
        </SectionCard>
      </Columns>
      <CollapsibleCard title="Advanced" icon="settings">
        <Box sx={{ display: 'grid', gap: 2, pt: 1 }}>
          {list('allowed_k8s_namespaces')}
          {list('allowed_bind_prefixes')}
        </Box>
      </CollapsibleCard>
    </Form>
  )
}
