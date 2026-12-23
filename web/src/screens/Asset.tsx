import Link from '@mui/material/Link'
import { useQuery } from '@tanstack/react-query'
import { useParams } from 'react-router'
import * as queries from '../api/queries'
import { Loaded } from '../components/Loaded'
import { StackTable } from '../components/StackTable'
import { Facts, Notice, Page, SectionCard, Tag } from '../components/ui'

/** One asset of a namespace, and the stacks that run it. */
export function Asset() {
  const { ns = '', asset: slug = '' } = useParams()
  const stacks = useQuery(queries.inventory).data?.items.filter((stack) => stack.namespace === ns && stack.asset === slug)
  return (
    <Loaded page query={useQuery(queries.asset(ns, slug))}>
      {(asset) => (
        <Page title={asset.name} subtitle={asset.description ?? `Asset ${slug} in ${ns}`} badges={<Tag label={asset.managed_by} />}>
          {asset.managed_by === 'argo' && (
            <Notice title="Register-only">Argo owns this asset. Control 8 shows it but never applies changes to it.</Notice>
          )}
          <SectionCard title="Details" icon="app">
            <Facts
              facts={{
                'Managed by': asset.managed_by,
                Owner: asset.owner,
                'Image repository': asset.image_repo && <code>{asset.image_repo}</code>,
                Namespace: <Link href={`/n/${ns}`}>{ns}</Link>,
              }}
            />
          </SectionCard>
          <StackTable stacks={stacks} />
        </Page>
      )}
    </Loaded>
  )
}
