import Link from '@mui/material/Link'
import { useQuery } from '@tanstack/react-query'
import { useParams } from 'react-router'
import * as queries from '../api/queries'
import { Loaded } from '../components/Loaded'
import { StarterFiles } from '../components/StarterFiles'
import { Notice, Page, SectionCard } from '../components/ui'
import { useSession } from '../hooks/useSession'

/** Adds an app as YAML, or says what is missing for that. */
export function NewApp() {
  const { product = '' } = useParams()
  const admin = useSession().global_admin
  const enabled = useQuery(queries.gitops).data?.enabled
  const environments = useQuery(queries.environments(product))
  const byHand = <Link href={`/p/${product}/environments`}>add one by hand</Link>
  return (
    <Page title="Add an app" subtitle={enabled && 'Fill this in, add the files to your repository, and merge. The app then deploys on its own.'}>
      {enabled === false && (
        <Notice title="No repository is connected">
          {admin ? <Link href="/setup">Connect GitHub</Link> : 'Ask an admin to connect GitHub'}
          {admin && ' to add apps as YAML'}, or {byHand}.
        </Notice>
      )}
      {enabled && (
        <Loaded query={environments}>
          {({ items }) =>
            items.length ? (
              <SectionCard title="The app" icon="app">
                <StarterFiles key={product} product={product} environments={items} />
              </SectionCard>
            ) : (
              <Notice>
                This product has no environments yet. Add one under <Link href={`/p/${product}/environments`}>Environments</Link>.
              </Notice>
            )
          }
        </Loaded>
      )}
    </Page>
  )
}
