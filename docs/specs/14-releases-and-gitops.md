# 14 — Automatic releases, image scanning, apps in Git

Decisions D-158 to D-162. Implementation: `internal/api/checks.go`, `internal/api/gitops.go`, `internal/scan`, `internal/gitops`, `internal/redact`.

## Releasing to production

Every prod environment has a `release_mode`.

| Mode | What lets a prod apply through |
|---|---|
| `approval` (default) | An active access grant and a second person (09, D-153). When a scanner is configured, the checks below run as well |
| `automatic` | Every check below passes. No grant, no approver |

| Check | Passes when |
|---|---|
| `policy` | The revision passes the policy as it is now, not only as it was when the revision was made |
| `pinned` | Every image is `repo:tag@sha256:…`. Control 8 pins prod revisions itself when they are created |
| `scan` | The scanner reports nothing at or above `block_severity` for exactly those digests |
| `rollback` | The profile is `managed_rollout`, so a failed rollout goes back to the previous revision on its own |

- **REL-001** With `automatic`, a product operator releases a `managed_rollout` revision with no grant and no approver. The audit event carries `release_mode: automatic` in place of a grant.
- **REL-002** A prod revision is pinned when it is created. A tag that cannot be resolved is 422 `image_unresolved`.
- **REL-003** The checks run at request time **and** when the worker starts. Each result is stored on the deployment.
- **REL-004** A failed check creates no deployment row: 422 `image_vulnerable`, 422 `image_not_pinned` or 503 `scan_unavailable`, each with `checks`. No answer, a slow answer or a partial answer blocks. Break-glass does not skip the checks.
- **REL-005** Something that changes between request and start (a new finding, a stricter policy, the mode turned off) fails the deployment before anything is applied.
- **REL-007** For `image_vulnerable` the requester may send `scan_exception` with a reason. The deployment then waits for a second person (product admin or approver, never the requester). The exception covers the severity counts that person saw; more findings at any severity block again. A missing report cannot be excepted.
- **REL-008** A protected database change (POL-R9) needs a second person in either mode.
- **REL-009** Only `global_admin` turns `automatic` on, and only with a scanner configured. A product admin may turn it off.
- **REL-010** A workload declared as a database stays protected in later revisions that do not declare it, and when it is removed.
- An `as_is` revision, a teardown and a stack outside a product environment always follow `approval`. Going back to the previous revision after a failed rollout is never blocked by a scan.
- **POL-R17** `block_severity`: `any` (default), `low`, `medium`, `high`, `critical`. A namespace can only make it stricter. `any` includes findings without a rating.

## Scanner

`C8_SCANNER_URL`, `C8_SCANNER_TOKEN`, `C8_SCANNER_TIMEOUT` (30s for all images of a release). Control 8 sends, with `Authorization: Bearer <token>`:

```json
POST {"image": "ghcr.io/acme/cart:1.4@sha256:…"}
200  {"image": "ghcr.io/acme/cart:1.4@sha256:…", "vulnerabilities": {"critical": 0, "high": 0, "medium": 2, "low": 5, "unknown": 0}}
```

The four severities are required, and `image` must be the one that was asked about. Redirects are not followed. The refusal says why there is no report: the scanner is still busy, could not be reached, or what was wrong with its answer.

**Trivy** comes with Control 8 (D-181): `control8 trivy-adapter`, which `deploy/kubernetes/scanner.yaml` runs with Trivy's own program. It answers only with `C8_SCANNER_TOKEN`, scans one image at a time, and finishes a scan that nobody waits for any more, so that the next question is quick. When Trivy fails, or its report has another format or is about another image, it answers with an error and never with zero findings. A distribution without security support counts as one unknown finding, because its new vulnerabilities are not recorded. It renews the list of vulnerabilities in the background. Snyk, Grype, Harbor or ECR connect through a small adapter with the shape above.

## Apps in Git

`C8_GIT_ARCHIVE_URL` (the branch as `.tar.gz`), `C8_GIT_TOKEN` (read-only), `C8_GIT_POLL` (1m), `C8_GIT_WEB_URL` (where people browse the branch, for links). Control 8 only reads.

```
apps/<product>/<app>/app.yaml     the app: name, image, bindings, environments
apps/<product>/<app>/*.yaml       plain manifests, listed per environment
```

```yaml
name: Cart
image: ghcr.io/acme/cart            # no tag
accessLevel: prod                   # how far this app may go; non-prod when left out
bindings:
  - {group: cart-devs, role: operator}   # viewer or operator, on the product
environments:
  dev:  {manifests: [cart.yaml]}
  prod: {manifests: [cart.yaml, cart-prod.yaml], safety_profile: managed_rollout, database_services: [StatefulSet/db]}
pipelines:                          # optional: who may release a version without a person
  - {repository: acme/cart, ref: refs/heads/main, environments: [dev]}
```

- **GIT-001** Products, environments, clusters, tiers and `release_mode` are set up in Control 8, not in Git. A merge cannot lower a tier or turn on automatic release.
- **GIT-002** Bindings give `viewer` or `operator` only.
- **GIT-005** On each poll: the app and its bindings are updated, the app is placed in each listed environment, and a changed folder becomes one new revision (`origin: git`, `git_commit`).
- **GIT-006** Non-prod deploys at once. Prod with `automatic` goes through the checks above. Prod with `approval` stores the revision and waits for a person to deploy it.
- **GIT-007** A revision is deployed once. A failed one is not repeated until the files change. A blocked one is tried again on every poll, so it releases itself when the finding is gone.
- **GIT-008** Edits in the UI or API are 409 `git_managed` with a link. Deploying a stored revision by hand stays possible (to go back); Git takes over at the next change. The version of an image without a tag is the exception (GIT-021).
- **GIT-010** An unreadable repository, or one with no app, changes nothing. A broken file affects only its own app.
- **GIT-011** Removing a folder or an environment hands it back to the UI. Nothing is torn down, and the bindings that came from the file are removed.
- **GIT-020** `accessLevel: prod` is what lets the app into a prod environment; otherwise the release is 403 `access_level`, status `locked`. It is checked at the request and when the worker starts, for everybody, and on top of the other prod rules. Removing it, or the environment, stops the next release and leaves what runs. (D-168)
- **GIT-021** An image without a tag in the manifests gets its version from `PUT /api/v1/products/{product}/applications/{app}/environments/{env}/release` or the app page. Everything else still comes from the YAML and every check applies. A tag in the YAML decides again (409 `version_in_git`). Whoever released a version cannot approve its database change. (D-169)
- **GIT-012** Whoever can merge can release. Protect the branch and require review there.

Status: `GET /api/v1/gitops`, limited to products the caller can see. The product and app pages show it (UI-062).

## Pipelines

A GitHub Actions job with `id-token: write` calls the same release endpoint with its own ID token, for audience `C8_PUBLIC_URL`. The app page writes the workflow. `C8_PIPELINE_ISSUER` names another issuer (GitHub Enterprise), or `off`. (D-170)

- **PIPE-001** Issuer, audience, expiry and signature are verified on every call. Anything wrong is the same 401.
- **PIPE-002** `pipelines` in `app.yaml` must list the repository, the ref (default `refs/heads/main`; a trailing `*` matches a prefix) and the environment.
- **PIPE-003** `pull_request` events are refused whatever the file says: their code is not merged.
- **PIPE-004** The audit event records repository, ref, event, actor, commit and run. Prod keeps its rules.

GitHub's runners must reach Control 8; otherwise use self-hosted ones. Other CI systems send an API token (`C8_TOKENS`) to the same endpoint.

## Taking over what already runs

```yaml
environments:
  dev: {manifests: [cart.yaml], adopt: true}
```

- **ADO-001** `adopt` counts only for the first deployment of the app in that environment, and only if at least one of the objects exists. Otherwise it is a normal release. A global admin or product admin first adds an environment for the namespace the app runs in.
- **ADO-002** Everything is checked before the first write; one problem refuses the whole plan. Refused: objects of Argo CD, Flux, Helm or another controller (`tool_managed`), of another app, or with settings owned by something other than kubectl (`ownership_conflict`); a missing object (`not_found`); a Job.
- **ADO-003** The YAML must say what runs. It is completed with the cluster's own defaults by a dry run and compared; differences are listed by the name of the setting, never its value (`spec_change_detected`).
- **ADO-004** Only labels and field ownership are written, without force. `uid` and `generation` must not change, so nothing restarts. Pod labels follow with the next release.

## Logs

- **LOG-001** New pods carry `control-8/product`, `control-8/app` and `control-8/environment`. A workload that is otherwise unchanged is not restarted for them.
- **LOG-002** `C8_LOGS_URL` gives each app a link to its logs. Forwarding: [docs/ops/logs.md](../ops/logs.md). (D-172)

## First-time setup

The Setup page (`/setup`) takes a global admin from an empty install to a first app running from Git. Decision D-163.

- **SET-001** Six steps: cluster, sign-in, product with its environments, GitHub, first app, running. Each reads its state from the server, so setup can be left and resumed. The step after the last finished one is open; any other can be opened, so a step can be skipped. Global admin only.
- **SET-002** Creates the product, its namespaces (`<product>-dev`, `<product>-prod`) and environments through the public API. A second try continues where the first stopped. Production needs an approver group and the typed product name.
- **SET-003** GitHub: links that open GitHub's own pages with the fields filled in, and two commands to run. **The token goes from the terminal into the cluster Secret; Control 8 has no field or endpoint for it.** A repository counts as connected once it has been read, even with no app in it.
- **SET-004** Generates `app.yaml` and a manifest for the first app, to copy or to open in GitHub's "new file" page. Control 8 does not write to Git.
- **SET-005** A sign-in that fails returns to the sign-in page with the reason, not to a JSON body.
- **SET-006** Sign-in: for each provider what to create there, with links, and one command that asks for the client secret in the terminal and restarts Control 8. As in SET-003, no field or endpoint takes the secret. The step is done once somebody has signed in; it shows the groups that the provider sent for the last person, and says so when none of them is global admin. (D-180)
