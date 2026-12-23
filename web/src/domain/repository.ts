import type { Schemas } from '../api/client'
import { appManifest } from './manifests'
import { settingsCommand } from './settings'
import { slugOf } from './validate'

/** The GitHub repository that holds the YAML of the apps, and the branch that counts. */
export type Repository = { name: string; branch: string }

/** The file of an app that says where it runs, who may release it, and what it is called. */
export const APP_FILE = 'app.yaml'

const GITHUB = 'https://github.com/'

/** These names end up in a shell command, so only plain ones get through. */
export function repositoryError({ name, branch }: Repository) {
  if (!/^[A-Za-z0-9][\w.-]*\/[\w.-]+$/.test(name)) return 'Use the form organisation/repository'
  return /^[A-Za-z0-9][\w./-]*$/.test(branch) ? null : 'Use a plain branch name'
}

/** GitHub's page for a new private repository, filled in. */
export function newRepositoryUrl({ name }: Repository) {
  const [owner, repository] = name.split('/')
  return `${GITHUB}new?${new URLSearchParams({ owner, name: repository, visibility: 'private' })}`
}

/** GitHub's page for a token that can only read, filled in. */
export const newTokenUrl = ({ name }: Repository) =>
  `${GITHUB}settings/personal-access-tokens/new?${new URLSearchParams({
    name: 'Control 8',
    description: 'Read-only: app YAML',
    target_name: name.split('/')[0],
    expires_in: '90',
    contents: 'read',
  })}`

/** Connects a repository. */
export const connectCommand = ({ name, branch }: Repository) =>
  settingsCommand('token', 'C8_GIT_TOKEN', {
    C8_GIT_ARCHIVE_URL: `https://api.github.com/repos/${name}/tarball/${branch}`,
    C8_GIT_WEB_URL: `${GITHUB}${name}/tree/${branch}`,
  })

/** What the starter files are made from. `adopt` takes over an app that runs already (D-171). */
export type NewApp = { name: string; image: string; version: string; group: string; environments: string[]; prod: boolean; adopt: boolean }

/** A file for the repository. */
export type RepositoryFile = { path: string; text: string }

/** The files of a new app. The manifest comes first: alone it is ignored, so the app only appears once it is complete (SET-004). */
export function starterFiles(product: string, app: NewApp): RepositoryFile[] {
  const slug = slugOf(app.name)
  const image = app.image.trim()
  const version = app.version.trim()
  const group = app.group.trim()
  const lines = [
    '# One folder per app. Merging a change to it is a release.',
    `name: ${JSON.stringify(app.name.trim())}`,
    `image: ${image}`,
    `accessLevel: ${app.prod ? 'prod' : 'non-prod'} # prod is what lets this app into production`,
    ...(group ? ['bindings:', `  - {group: ${JSON.stringify(group)}, role: operator}`] : []),
    'environments:',
    ...app.environments.flatMap((name) => [
      `  ${name}:`,
      `    manifests: [${slug}.yaml]`,
      ...(app.adopt ? ['    adopt: true # take over what already runs, without a restart'] : []),
    ]),
  ]
  const folder = `apps/${product}/${slug}`
  const own = { path: `${folder}/${APP_FILE}`, text: `${lines.join('\n')}\n` }
  return app.adopt ? [own] : [{ path: `${folder}/${slug}.yaml`, text: appManifest(slug, version ? `${image}:${version}` : image) }, own]
}

/** GitHub's page for a new file, filled in, or null for another host: there the text has to be copied. */
export const newFileUrl = (web: string | null | undefined, { path, text }: RepositoryFile) =>
  web?.startsWith(GITHUB) ? `${web.replace('/tree/', '/new/')}?filename=${encodeURIComponent(path)}&value=${encodeURIComponent(text)}` : null

/** GitHub's editor for the file of an app; for another host its folder. */
export function editUrl(web: string | null | undefined, folder: string) {
  if (!web) return null
  return web.startsWith(GITHUB) ? `${web.replace('/tree/', '/edit/')}/${folder}/${APP_FILE}` : `${web}/${folder}`
}

/** The lines that put an app into one more environment. */
export const environmentLines = (app: Pick<Schemas['Asset'], 'slug'>, { name, effective_tier: tier }: Pick<Schemas['Environment'], 'name' | 'effective_tier'>) =>
  `${tier === 'prod' ? 'accessLevel: prod\n' : ''}environments:\n  ${name}:\n    manifests: [${app.slug}.yaml]\n`

/** The lines that let the workflows of a repository release an app (D-170). */
export const pipelineLines = (repository: string, environments: string[]) =>
  `pipelines:\n  - {repository: ${repository}, environments: [${environments.join(', ')}]}\n`

/**
 * A GitHub Actions workflow that releases the commit it runs for. The job signs in with the identity GitHub gives this run, with a new
 * token for each call because they live for minutes. Values from GitHub reach the script through its environment, never as code.
 */
export const workflow = (origin: string, product: string, app: string, environments: string[]) => `name: Release
on:
  push:
    branches: [main]
permissions:
  contents: read
  id-token: write # lets this job prove who it is; no secret to store
jobs:
  release:
    runs-on: ubuntu-latest
    steps:
      # Build and push your image here, tagged with the commit.
      - name: Release with Control 8
        env:
          C8: ${origin}
          VERSION: \${{ github.sha }}
        run: |
          token() { curl -sSf -H "Authorization: Bearer $ACTIONS_ID_TOKEN_REQUEST_TOKEN" "$ACTIONS_ID_TOKEN_REQUEST_URL&audience=$C8" | jq -r .value; }
          for env in ${environments.join(' ')}; do
            url="$C8/api/v1/products/${product}/applications/${app}/environments/$env/release"
            curl -sS --fail-with-body -X PUT -H "Authorization: Bearer $(token)" -H 'Content-Type: application/json' -d "{\\"version\\":\\"$VERSION\\"}" "$url" || exit 1
            for i in $(seq 120); do
              r=$(curl -sS --fail-with-body -H "Authorization: Bearer $(token)" "$url") || exit 1
              state=$(jq -r '"\\(.status)/\\(.deployment_status)"' <<<"$r")
              case "$state" in */queued|*/running) sleep 5;; *) break;; esac
            done
            echo "$env: $state $(jq -r '.message // ""' <<<"$r")"
            case "$state" in synced/*|waiting/pending_approval|waiting/null) ;; *) exit 1;; esac
          done
`
