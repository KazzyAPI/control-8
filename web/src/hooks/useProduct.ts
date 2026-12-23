import { useQuery } from '@tanstack/react-query'
import * as queries from '../api/queries'
import { UNASSIGNED } from '../domain/access'
import { productName } from '../domain/names'

/** What every page of a product needs: its name, its environments, and what of it runs. The built-in product has no environments. */
export function useProduct(slug: string) {
  const builtin = slug === UNASSIGNED
  const record = useQuery(queries.products).data?.items.find((product) => product.slug === slug)
  const environments = useQuery({ ...queries.environments(slug), enabled: !builtin })
  const inventory = useQuery(queries.inventory)
  return {
    builtin,
    name: record ? productName(record) : slug,
    environments: environments.data?.items ?? [],
    stacks: (inventory.data?.items ?? []).filter((stack) => stack.product === slug && stack.state !== 'removed'),
    ready: !!inventory.data && (builtin || !environments.isPending),
  }
}
