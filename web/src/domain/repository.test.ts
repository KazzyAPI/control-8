import { expect, it } from 'vitest'
import { connectCommand, editUrl, environmentLines, newFileUrl, newTokenUrl, pipelineLines, repositoryError, starterFiles, workflow, type NewApp } from './repository'

const app = (part: Partial<NewApp> = {}): NewApp => ({
  name: 'Cart',
  image: 'ghcr.io/acme/cart',
  version: '',
  group: '',
  environments: ['dev'],
  prod: false,
  adopt: false,
  ...part,
})

it('SET-003: only plain names reach the command, which is one line', () => {
  const command = connectCommand({ name: 'acme/apps', branch: 'main' })
  expect(command).toContain('https://api.github.com/repos/acme/apps/tarball/main')
  expect(command).not.toContain('\n')
  expect(repositoryError({ name: 'acme/apps', branch: 'main' })).toBeNull()
  for (const name of ['acme', "a/b'; rm -rf ~", 'a/b c', '-a/b', 'a/b/c', 'a/$(id)']) expect(repositoryError({ name, branch: 'main' })).toBeTruthy()
  expect(repositoryError({ name: 'a/b', branch: "x'y" })).toBeTruthy()
  expect(newTokenUrl({ name: 'acme/apps', branch: 'main' })).toContain('target_name=acme&expires_in=90&contents=read')
})

it('SET-004: starter files of an app', () => {
  const files = starterFiles('shop', app({ name: 'My "Cart"', version: '1.0', group: 'devs', environments: ['dev', 'prod'], prod: true }))
  expect(files.map(({ path }) => path)).toEqual(['apps/shop/my-cart/my-cart.yaml', 'apps/shop/my-cart/app.yaml'])
  expect(files[0].text).toContain('image: ghcr.io/acme/cart:1.0\n')
  expect(files[1].text).toContain(`name: "My \\"Cart\\""
image: ghcr.io/acme/cart
accessLevel: prod # prod is what lets this app into production
bindings:
  - {group: "devs", role: operator}
environments:
  dev:
    manifests: [my-cart.yaml]
  prod:`)
  const [untagged, own] = starterFiles('shop', app())
  expect(untagged.text).toContain('image: ghcr.io/acme/cart\n')
  expect(own.text).toContain('accessLevel: non-prod')
})

it('ADO-001: an app that runs already gets no starter manifest, and asks to be taken over', () => {
  const files = starterFiles('shop', app({ adopt: true }))
  expect(files.map(({ path }) => path)).toEqual(['apps/shop/cart/app.yaml'])
  expect(files[0].text).toMatch(/dev:\n {4}manifests: \[cart.yaml\]\n {4}adopt: true/)
})

it('GitHub pages are prefilled, and other hosts get the folder', () => {
  const file = { path: 'apps/a.yaml', text: 'a: 1\n' }
  expect(newFileUrl('https://github.com/acme/apps/tree/main', file)).toBe('https://github.com/acme/apps/new/main?filename=apps%2Fa.yaml&value=a%3A%201%0A')
  expect(newFileUrl('https://git.example/acme/apps/tree/main', file)).toBeNull()
  expect(newFileUrl(null, file)).toBeNull()
  expect(editUrl('https://github.com/a/b/tree/main', 'apps/shop/cart')).toBe('https://github.com/a/b/edit/main/apps/shop/cart/app.yaml')
  expect(editUrl('https://git.example/tree/main', 'apps/shop/cart')).toBe('https://git.example/tree/main/apps/shop/cart')
})

it('D-168, D-170: the lines for app.yaml', () => {
  expect(environmentLines({ slug: 'cart' }, { name: 'prod', effective_tier: 'prod' })).toBe('accessLevel: prod\nenvironments:\n  prod:\n    manifests: [cart.yaml]\n')
  expect(environmentLines({ slug: 'cart' }, { name: 'qa', effective_tier: 'non-prod' })).not.toContain('accessLevel')
  expect(pipelineLines('acme/cart', ['dev', 'qa'])).toBe('pipelines:\n  - {repository: acme/cart, environments: [dev, qa]}\n')
})

it('D-170: the workflow signs in as itself, and nothing from GitHub becomes part of the script', () => {
  const text = workflow('https://c8.test', 'shop', 'cart', ['dev', 'qa'])
  expect(text).toContain('id-token: write')
  expect(text).toContain('VERSION: ${{ github.sha }}')
  expect(text.split('run: |')[1]).not.toContain('${{')
})
