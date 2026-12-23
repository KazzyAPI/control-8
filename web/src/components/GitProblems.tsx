import Box from '@mui/material/Box'
import { useQuery } from '@tanstack/react-query'
import type { Schemas } from '../api/client'
import * as queries from '../api/queries'
import { Notice } from './ui'

type Problem = Schemas['GitStatus']['items'][number]

/** Says that the repository cannot be read, and which of the apps have a problem in their YAML. */
export function GitProblems({ concerns }: { concerns: (app: Problem) => boolean }) {
  const { data } = useQuery(queries.gitops)
  const broken = data?.items.filter((app) => app.error && concerns(app)) ?? []
  return (
    <>
      {data?.error && (
        <Notice tone="error" role="alert" title="The repository could not be read">
          {data.error}. Your apps keep running as they are.
        </Notice>
      )}
      {broken.length > 0 && (
        <Notice tone="error" role="alert" title={broken.length === 1 ? 'One app has a problem in its YAML' : `${broken.length} apps have a problem in their YAML`}>
          <Box component="ul" sx={{ m: 0, pl: 2.5 }}>
            {broken.map(({ path, error }) => (
              <li key={path}>
                <code>{path}</code>: {error}
              </li>
            ))}
          </Box>
        </Notice>
      )}
    </>
  )
}
