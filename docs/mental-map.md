# Control 8 in one page

Control 8 is the only door onto the cluster. People describe what they want, in Git or in the UI; Control 8 decides whether it may happen, does it, watches it, and writes it down.

```mermaid
flowchart LR
  git[(App repository<br/>apps/product/app)] -->|read every minute| core
  ui[Web UI] -->|/api/v1| core
  ci[CI token] -->|/api/v1| core
  subgraph c8[Control 8: one process, one SQLite file]
    core[API and rules<br/>internal/api] --> gate{Release gate<br/>checks.go}
    gate -->|passed| exec[Worker<br/>one deployment per stack]
    exec --> driver[Kubernetes driver<br/>server-side apply]
    inv[Inventory<br/>health and drift] -->|live events| core
    core --> db[(Revisions, deployments,<br/>grants, audit)]
  end
  gate <-->|exact digest| scanner[Vulnerability scanner]
  driver --> k8s[(Kubernetes)]
  k8s -->|watch| inv
  idp[Sign-in provider<br/>Google, Entra, Okta, GitHub, …] -->|who, which groups| core
  core -->|grant events| hook[Webhook]
```

## The nouns

```mermaid
flowchart LR
  product[Product<br/>owners, approvers, roles] --> app[App<br/>one image name]
  product --> env[Environment<br/>tier, release mode]
  env --> place[Cluster and namespace]
  app --> stack[Stack<br/>this app in this environment]
  env --> stack
  stack --> rev[Revision<br/>never changes]
  rev --> dep[Deployment<br/>one attempt]
```

Where each one is decided: **products, environments, clusters, tiers, release mode** in Control 8. **Apps, their bindings, their manifests** in Git (or in the UI for apps that are not in Git). **Clusters, tokens, credentials** in environment variables only.

## A release, start to finish

```mermaid
flowchart TD
  a[Merge, a version from the UI or a pipeline,<br/>or Deploy in the UI] --> b{Policy allows it?}
  b -->|no| x[Refused, with the rule]
  b -->|yes| c{Prod?}
  c -->|no| run
  c -->|yes| l{App in Git without<br/>accessLevel: prod?}
  l -->|yes| x3[Non-prod only]
  l -->|no| d{Release mode}
  d -->|approval| e[Access grant, then a second person]
  d -->|automatic| f{Pinned, scanned clean,<br/>can roll back?}
  e --> f2{Scan, when a scanner is set}
  f -->|no| x2[Blocked, with the findings]
  f2 -->|no| x2
  x2 -->|exception and reason| p[A second person decides]
  f -->|a database changes| p
  f -->|yes| run
  f2 -->|yes| run
  p --> run[Worker checks everything again]
  run --> h{Healthy in time?}
  h -->|yes| done[Done, audited]
  h -->|no| back[Previous revision restored]
```

## Who can do what

| | Viewer | Operator | Product admin / owner | Global admin |
|---|---|---|---|---|
| See the product's apps | yes | yes | yes | yes |
| Deploy to non-prod, add non-prod environments | | yes | yes | yes |
| Add and remove people | | | yes | yes |
| Release to prod, automatic mode | | yes, if the checks pass | same | same |
| Release to prod, approval mode | | with a grant and a second person | same | same |
| Approve an exception or database change | | | yes, never their own | yes, never their own |
| Turn automatic release on | | | off only | yes |

Break-glass is the emergency login. It skips the grant, not the second person and not the checks.

## Where to look in the code

| Question | Place |
|---|---|
| What may be deployed? | `internal/policy`, `internal/api/checks.go` |
| Who may do it? | `internal/authz`, `internal/api/grants.go` |
| What does Git control? | `internal/gitops`, `internal/api/gitops.go` |
| What touches the cluster? | only `internal/runtime/kubernetes`, called only by the worker, `internal/api/worker.go` |
| How does the UI stay live? | `internal/events`, `web/src/events` |
| What may leave the process? | `internal/redact` |
| Why is it like this? | [specs/README.md](specs/README.md), the decision log |
