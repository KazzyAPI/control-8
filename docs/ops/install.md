# Installing Control 8

Image: `ghcr.io/kazzyapi/control-8:<tag>` (for amd64 and arm64, non-root, uid/gid 10001, read-only root filesystem, data in `/var/lib/control8`). One replica only (ARC-014): SQLite on a single volume.

## Secrets you generate first

```sh
# Break-glass password hash (reads the password from stdin; paste into C8_BREAKGLASS_HASH)
printf '%s' 'a long passphrase' | docker run -i --rm ghcr.io/kazzyapi/control-8:<tag> hash-password

# Static API token: prints the plaintext (give it to the CI job, shown once) and its sha256 (goes into C8_TOKENS)
docker run --rm ghcr.io/kazzyapi/control-8:<tag> gen-token
```

`C8_TOKENS` is a JSON list in the Secret, hashes only, `expires_at` at most 365 days out:

```json
[{"name": "ci-shop", "owner_sub": "<the owner at the sign-in provider>", "namespace": "shop", "role": "operator",
  "sha256": "<gen-token sha256>", "expires_at": "2027-06-30T00:00:00Z"}]
```

`owner_sub` is how the sign-in provider knows the owner. **People** shows yours under Configured tokens. The owner must have signed in with their company account once, and the token can do no more than they can. Revoke it by removing the entry and rolling out.

## In-cluster (Kubernetes)

`deploy/kubernetes/` holds the Namespace, ServiceAccount, ConfigMap, Secret, PVC, Service and Deployment (`control8.yaml`) and the ClusterRole/Binding (`rbac.yaml`). Two more files are optional: `scanner.yaml` ([vulnerability scanner](#vulnerability-scanner)) and `logs.yaml` ([logs](logs.md)). CI applies exactly these files on kind and runs `scripts/smoke.sh` against them.

1. Edit the ConfigMap in `control8.yaml`: `C8_PUBLIC_URL` (the external URL users open) and `C8_TARGETS`. How people sign in can go there too ([sign-in.md](sign-in.md)), or be set up later on the Setup page. The sample target `home` is the cluster Control 8 runs in (`kube_auth: in_cluster`, uses the ServiceAccount and `rbac.yaml`).
2. Put secrets in the Secret, never the ConfigMap: `C8_BREAKGLASS_HASH`, `C8_OIDC_CLIENT_SECRET`, `C8_TOKENS`, `C8_WEBHOOK_SECRET`, `C8_REGISTRY_AUTH`, and `C8_KUBECONFIG_<NAME>` for each remote target (referenced by `kubeconfig_env`). Prefer creating the Secret out of band (`kubectl create secret ...`) over committing values.
3. Pin the image to a release tag (or digest) in the Deployment, then:

```sh
kubectl apply -f deploy/kubernetes/rbac.yaml -f deploy/kubernetes/control8.yaml
kubectl -n control8 rollout status deployment/control8
kubectl -n control8 port-forward svc/control8 8000:8000   # or expose via Ingress
```

The Service is ClusterIP; exposing it (Ingress, Gateway) is yours to add. Terminate TLS there and set `C8_PUBLIC_URL` to the https URL.

**Addresses must be https.** Control 8 does not start when `C8_PUBLIC_URL`, `C8_OIDC_ISSUER`, `C8_WEBHOOK_URL`, `C8_SCANNER_URL`, `C8_GIT_ARCHIVE_URL`, `C8_GIT_WEB_URL`, `C8_LOGS_URL` or `C8_PIPELINE_ISSUER` is plain http, except for `localhost` and in-cluster `.svc` hosts.

Then sign in with the break-glass password and open **Setup**. It connects your sign-in provider, creates the first product and environments, connects GitHub, and writes the YAML of your first app.

## Compose

```sh
$EDITOR deploy/control8.env                          # C8_PUBLIC_URL, C8_TARGETS, C8_OIDC_*, ...
$EDITOR deploy/control8.secrets.env                  # C8_BREAKGLASS_HASH=..., C8_OIDC_CLIENT_SECRET=...
C8_VERSION=<tag> docker compose -f deploy/compose.yaml up -d
```

The port is open on this machine only. Put your reverse proxy on it, or set `C8_BIND` when the proxy runs elsewhere. Both env files are git-ignored and optional. Escape `$` as `$$` in Compose env files (argon2 hashes contain `$`). Compose runs only the control plane; a Kubernetes target needs a `C8_KUBECONFIG_*` secret.

## Reverse proxy

- `/api/v1/events` is Server-Sent Events: **disable response buffering** and use a long read timeout. nginx: `proxy_buffering off; proxy_read_timeout 1h; proxy_http_version 1.1;` (Control 8 also sends `X-Accel-Buffering: no`, and a heartbeat every 15 s). Traefik and Caddy stream by default; for Caddy add `flush_interval -1` if you see delays.
- Forward `Host`; do not rewrite paths. Let the proxy append the client to `X-Forwarded-For` (nginx: `$proxy_add_x_forwarded_for`): the limit on wrong break-glass passwords counts per client.
- Control 8 sets its own CSP, HSTS, `nosniff`, `Referrer-Policy: no-referrer` and `X-Frame-Options: DENY`; do not override them.

## Signing in, roles and approvers

[sign-in.md](sign-in.md) has the settings for Google, Microsoft Entra ID, Okta, GitHub, GitLab, Auth0, Cognito, Keycloak, Authentik and other OpenID Connect providers.

`C8_BOOTSTRAP_ADMIN_GROUP` makes the first group global admin. Everything after that happens in Control 8: **People** gives a group a role for everything, a product or a namespace, and a product's **Team** page names its owners and approver group. Prod namespaces outside products need an `approver_group` as well.

## Vulnerability scanner

With a scanner, every production release is scanned first, and blocked if the scanner finds something or does not answer. **No scanner yet?** `scanner.yaml` runs [Trivy](https://trivy.dev) next to Control 8. Give it the same image tag as Control 8, then:

```sh
kubectl -n control8 patch secret control8-secrets -p "{\"stringData\":{\"C8_SCANNER_TOKEN\":\"$(openssl rand -hex 32)\"}}"
kubectl -n control8 patch configmap control8-config -p '{"data":{"C8_SCANNER_URL":"http://control8-scanner.control8.svc:8080"}}'
kubectl -n control8 delete deployment control8-scanner --ignore-not-found
kubectl apply -f deploy/kubernetes/scanner.yaml
kubectl -n control8 rollout restart deployment/control8
```

- The commands can be run again, for example after a change to `scanner.yaml`. That sets a new token.
- Private images need a registry login; `scanner.yaml` has the command.
- The first scan of a large image can take longer than `C8_SCANNER_TIMEOUT` (30s). The release is then refused, the scan goes on, and the next try is quick. Releases from Git try again by themselves.
- Trivy needs the internet for its list of vulnerabilities and for images, and up to 4 GB of disk on its node. It looks at the image for the platform of that node.
- An image on a distribution that gets no security fixes any more counts as one finding of unknown severity, even if nothing else is wrong with it.
- To count only vulnerabilities that have a fix, turn on `TRIVY_IGNORE_UNFIXED` in `scanner.yaml`.

**Another scanner** (Snyk, Grype, Harbor, ECR): set `C8_SCANNER_URL` and `C8_SCANNER_TOKEN` to a small adapter that answers [this request](../specs/14-releases-and-gitops.md#scanner).

The severity that blocks is set under Policy. To let operators release without a grant or an approver, a global admin opens the product's prod environment and turns on automatic release.

## Apps in Git

Set `C8_GIT_ARCHIVE_URL` and `C8_GIT_WEB_URL` (ConfigMap) and `C8_GIT_TOKEN` (Secret, read-only access to that one repository).

| Host | `C8_GIT_ARCHIVE_URL` |
|---|---|
| GitHub | `https://api.github.com/repos/<org>/<repo>/tarball/main` |
| GitLab | `https://<host>/api/v4/projects/<id>/repository/archive.tar.gz?sha=main` |
| Gitea | `https://<host>/api/v1/repos/<org>/<repo>/archive/main.tar.gz` |

Create the product and its environments in Control 8 first, then add `apps/<product>/<app>/app.yaml` ([layout](../specs/14-releases-and-gitops.md#apps-in-git)). Whoever can merge can release, so protect the branch and require a review.

## Pipelines, existing apps, logs

- **GitHub Actions** releases versions without a stored secret: open the app and choose GitHub Actions. The runner must reach `C8_PUBLIC_URL`, over HTTPS. GitHub Enterprise: set `C8_PIPELINE_ISSUER`. GitLab, Jenkins and others: a token from `control8 gen-token` with role `operator`, sent to `PUT /api/v1/products/<product>/applications/<app>/environments/<env>/release` with `{"version": "1.2.3"}`.
- **An app that already runs**: add an environment for its namespace (Environments, Add environment, Existing namespace), then add the app with "This app already runs in the cluster" ticked. The YAML must match what runs; if not, the release page lists what differs and nothing changes. Apps managed by Helm, Argo CD or Flux are refused until that tool lets go of them.
- **Logs**: [logs.md](logs.md).

## Upgrading

Roll out the new image; the database migrates itself when it starts. Back up the volume first. Releases before D-177 accepted two things that are now refused:

- Plain http addresses (above): Control 8 exits and names the variable.
- Manifests with settings that weaken the container sandbox or the cluster network (POL-R7 in [05](../specs/05-auth-and-policy.md#rule-evaluation-per-revision)). What runs keeps running; the next release of such an app is refused and says why. A global admin can allow such settings under Policy (`allow_privileged`); a namespace can take that back for itself, not grant it.

Re-apply `rbac.yaml` as well: Control 8 no longer asks for the right to delete volume claims.

## Verify

`scripts/smoke.sh` (needs `curl`, `jq`, `kubectl`): `C8_URL=http://localhost:8000 C8_SMOKE_PASSWORD=<break-glass password> scripts/smoke.sh`. It deploys a ConfigMap and a pause Deployment to a non-prod namespace on target `home`, checks the `control-8/*` labels with kubectl, checks that a prod deploy waits for a second person, then tears down. Run it only against a throwaway cluster.

Back up the `/var/lib/control8` volume (SQLite, WAL: snapshot the volume or stop the pod first). Prod hardening: [prod-rbac.md](prod-rbac.md).
