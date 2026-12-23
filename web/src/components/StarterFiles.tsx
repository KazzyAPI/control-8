import Box from '@mui/material/Box'
import Typography from '@mui/material/Typography'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import type { Schemas } from '../api/client'
import * as queries from '../api/queries'
import { imageNameError, versionError } from '../domain/images'
import { environmentOptions } from '../domain/names'
import { newFileUrl, starterFiles, type NewApp } from '../domain/repository'
import { slugError, slugOf } from '../domain/validate'
import { CheckList, CopyBlock, ExternalButton, Instructions, TextInput, Toggle } from './ui'

type StarterFilesProps = { product: string; environments: Schemas['Environment'][] }

/** Writes the files of a new app, to be merged into the repository (SET-004). */
export function StarterFiles({ product, environments }: StarterFilesProps) {
  const web = useQuery(queries.gitops).data?.web_url
  const [app, setApp] = useState<Omit<NewApp, 'prod'>>({
    name: '',
    image: '',
    version: '',
    group: '',
    adopt: false,
    environments: environments
      .filter(({ effective_tier: tier }) => tier !== 'prod')
      .slice(0, 1)
      .map(({ name }) => name),
  })
  const change = (part: Partial<NewApp>) => setApp({ ...app, ...part })
  const slug = slugOf(app.name)
  const wrongImage = imageNameError(app.image)
  const wrongVersion = app.version && versionError(app.version)
  const complete = !slugError(slug) && !wrongImage && !wrongVersion && app.environments.length > 0
  const prod = environments.some(({ name, effective_tier: tier }) => tier === 'prod' && app.environments.includes(name))
  return (
    <>
      <Box sx={{ display: 'grid', gap: 2, gridTemplateColumns: { sm: '1fr 1fr' } }}>
        <TextInput label="App name" hint="The folder is named after it" placeholder="Cart" value={app.name} onChange={(name) => change({ name })} />
        <TextInput
          label="Image"
          hint="Without a version"
          error={app.image && wrongImage}
          placeholder="ghcr.io/acme/cart"
          value={app.image}
          onChange={(image) => change({ image })}
        />
        <TextInput
          label="Version (optional)"
          hint="With a tag, a merge sets the version. Leave it empty to release from here or a pipeline."
          error={wrongVersion}
          placeholder="1.0.0"
          value={app.version}
          onChange={(version) => change({ version })}
        />
        <TextInput
          label="Team that may deploy (optional)"
          hint="A group from your sign-in provider"
          placeholder="cart-devs"
          value={app.group}
          onChange={(group) => change({ group })}
        />
      </Box>
      <CheckList label="Environments" value={app.environments} options={environmentOptions(environments)} onChange={(names) => change({ environments: names })} />
      <Toggle
        label="This app already runs in the cluster"
        hint="Takes over what runs there, without a restart. An admin first adds an environment for its namespace."
        value={app.adopt}
        onChange={(adopt) => change({ adopt })}
      />
      {complete && app.adopt && (
        <Typography>
          First add the YAML you applied it with, as{' '}
          <code>
            apps/{product}/{slug}/{slug}.yaml
          </code>
          . It must say what runs now. If it does not, Control 8 names each difference and changes nothing.
        </Typography>
      )}
      {complete && (
        <Instructions
          steps={starterFiles(product, { ...app, prod }).map((file) => {
            const url = newFileUrl(web, file)
            return (
              <>
                <span>
                  Add <code>{file.path}</code>
                </span>
                <CopyBlock label={file.path} text={file.text} />
                {url && <ExternalButton href={url}>Create on GitHub</ExternalButton>}
              </>
            )
          })}
        />
      )}
    </>
  )
}
