/** An `image:` line in block style, after a list dash, or inside a {flow, mapping}: what comes before the reference, and the reference. */
const IMAGE = /^((?:.*[\s{,])?image:\s*['"]?)([^'"\s#,}]+)/

/** Splits a reference into its name and tag. A colon before the last slash belongs to the address of the registry. */
function split(ref: string): [name: string, tag: string] {
  const plain = unpinned(ref)
  const colon = plain.lastIndexOf(':')
  return colon > plain.lastIndexOf('/') ? [plain.slice(0, colon), plain.slice(colon + 1)] : [plain, '']
}

export const imageName = (ref: string) => split(ref)[0]

export const imageTag = (ref: string) => split(ref)[1]

/** The images a manifest names. */
export const imageRefs = (manifest: string) =>
  manifest.split('\n').flatMap((line) => (line.trim().startsWith('#') ? [] : (IMAGE.exec(line)?.[2] ?? [])))

/** The image an app is known by, or the first one when none of them is. */
export const mainImage = (refs: string[], name?: string | null) => refs.find((ref) => imageName(ref) === name) ?? refs.at(0)

/** The reference without the digest it is pinned to. */
export const unpinned = (ref: string) => ref.split('@')[0]

/** The start of a digest, which is enough to tell two images apart. */
export const shortDigest = (digest: string) => digest.replace(/^.*sha256:/, '').slice(0, 12)

/** The tag of an image, or the start of its digest. */
export const shortVersion = (ref: string) => imageTag(ref) || (ref.includes('@') ? shortDigest(ref) : 'latest')

/** The manifest with every use of an image moved to a version, or null when it does not use the image. */
export function withVersion(manifest: string, name: string, version: string) {
  let found = false
  const lines = manifest.split('\n').map((line) => {
    const match = IMAGE.exec(line)
    if (!match || imageName(match[2]) !== name) return line
    found = true
    return `${match[1]}${name}:${version}${line.slice(match[0].length)}`
  })
  return found ? lines.join('\n') : null
}

export function versionError(version: string) {
  const tag = version.trim()
  if (!tag) return 'A version is required'
  if (tag.toLowerCase() === 'latest') return 'latest is not a version'
  return /[\s/:]/.test(tag) ? 'A version is a single tag' : null
}

export function imageNameError(name: string) {
  const image = name.trim()
  if (!image) return 'An image name is required'
  if (/[\s'"#]/.test(image)) return 'Use a plain image name'
  return image.includes('@') || imageTag(image) || image.toLowerCase() === 'latest' ? 'The image name has no version' : null
}
