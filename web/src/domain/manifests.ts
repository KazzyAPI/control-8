/** The smallest manifest that runs an image: one copy, without a port. */
export const appManifest = (slug: string, image: string) => `apiVersion: apps/v1
kind: Deployment
metadata:
  name: ${slug}
  labels:
    app: ${slug}
spec:
  replicas: 1
  selector:
    matchLabels:
      app: ${slug}
  template:
    metadata:
      labels:
        app: ${slug}
    spec:
      containers:
      - name: ${slug}
        image: ${image}
`

const REPLICAS = /^(\s*replicas:\s*)(\d+)/m

/** How many copies a manifest asks for, or null when it does not say. */
export function replicaCount(manifest: string) {
  const match = REPLICAS.exec(manifest)
  return match && Number(match[2])
}

/** The manifest with another number of copies in its first `replicas`, or null when it has none. */
export const withReplicas = (manifest: string, copies: number) => (REPLICAS.test(manifest) ? manifest.replace(REPLICAS, `$1${copies}`) : null)
