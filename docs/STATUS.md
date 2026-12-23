# Control 8: what is built, and what was checked

Built: everything up to M17c in the [roadmap](specs/07-roadmap.md), and what the owner asked for on top of it. That is automatic production releases with a vulnerability scan, apps in Git, versions from the UI and from pipelines, taking over apps that already run, sign-in with every provider, a setup guide, log forwarding, and the UI in Material (MUI). The [decision log](specs/README.md) has the reasons (D-153 to D-184).

## Checked by CI

On every pull request, on `main` and once a week: Go unit tests with the race detector, Go tests against a kind cluster, UI unit tests, browser tests with an accessibility check, known vulnerabilities in every Go and npm package, the release image installed from `deploy/kubernetes` with `scripts/smoke.sh` run against it, and a build of that image for ARM.

## Checked by hand

On a developer's Mac, 2026-12-23 and 24, with the real binary and a real browser against a kind cluster (Kubernetes 1.37).

| What | How |
|---|---|
| Twelve kinds of people: releases, approvals, exceptions, pipelines, Git, taking over an app, and every address in the API for each of them (D-166) | They sign in through a stand-in provider |
| Setup guide, from an empty installation to a first app that Git deployed | With a stand-in Git host; the connect command also against a public repository on GitHub |
| Sign-in (D-180): the guide's command, a refused stranger, the wrong group, a provider that does not answer | In a cluster, with stand-ins that are as strict as GitLab and GitHub Enterprise. Unit tests imitate the answers of each provider in [sign-in.md](ops/sign-in.md) |
| Scanner (D-181): a clean image goes to production by itself, `alpine:3.14.0`, `alpine:3.14.10` and `nginx:1.21.0` are blocked | In a cluster, with the real Trivy |
| Installation from `deploy/kubernetes` with the rights of its service account, and from `deploy/compose.yaml`: sign-in, a restart, the data is still there | With the same program in a quicker build of the image, on ARM. CI installs the one from the `Dockerfile`, on Kubernetes only and on amd64 |
| Log lines | They arrive over OTLP and HTTP. Loki, Elasticsearch, OpenSearch and Splunk got them as stand-ins; for Datadog and CloudWatch only the configuration was checked |
| `staticcheck` and `gosec` | Clean; the `gosec` notes that are left were read and are harmless |

## Not checked

- A real company sign-in with any provider. The settings follow the documentation of each.
- A token from a real GitHub Actions run, a private repository, a real log provider, a scanner other than Trivy.
- The release workflow, which publishes the image when a `v*` tag is pushed. There is no tag yet, so **no image is published yet**.
- An upgrade of an installation that was used for a long time.

## Accepted, so know about them

- Whoever has their own kubeconfig for production goes around Control 8. Pair it with the rights in [prod-rbac.md](ops/prod-rbac.md).
- A static token keeps the groups its owner had at their last sign-in until it expires (AUTH-032).
- While the policy lists no `allowed_registries`, a release to production looks its image up at whatever registry the image names. With a list, only those are contacted.
- In approval mode an image update to production needs a grant, not a second person (D-153).
- `/readyz` names the clusters without a sign-in (ARC-013).
- The Fluent Bit image of the optional log collector has known holes without a fix ([logs.md](ops/logs.md)).
- The Kubernetes driver calls every refusal by the cluster `forbidden_by_rbac`, also a write into a namespace that is being deleted.
- One replica on SQLite (ARC-014): Control 8 is away for some seconds during an upgrade. The apps keep running.

## Not built

- By design: Helm and Kustomize, Postgres and several replicas, streaming the output of a deployment.
- Later in the roadmap: a sign-in provider for development (M17d), deploy plans (M17e), the migration assistant (M17b), discovery and findings (M19, M20), and the Docker track with Parachute (D1 to D3).

## Open questions for the owner

1. Push a `v0.1.0` tag, so that the first image is published?
2. One approver for a production grant, as now, or two?
3. What comes next: more of the Kubernetes roadmap, or the Docker track?
