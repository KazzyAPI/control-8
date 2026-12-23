# Sending app logs to your log provider

Control 8 does not read or store logs. `deploy/kubernetes/logs.yaml` is an optional collector (Fluent Bit, one pod per node) that sends the output of every app Control 8 deployed to one provider. Each line carries `product`, `app`, `environment`, `namespace`, `pod` and `container`.

```sh
kubectl create namespace control8-logs
kubectl -n control8-logs create secret generic control8-logs --from-literal=PROVIDER=loki --from-literal=HOST=loki.monitoring --from-literal=PORT=3100 --from-literal=TLS=off
kubectl apply -f deploy/kubernetes/logs.yaml
```

| `PROVIDER` | Also set | Checked |
|---|---|---|
| `datadog` | `HOST` (`http-intake.logs.datadoghq.com`, or your site's), `API_KEY` | config only |
| `loki` (Grafana) | `HOST`, `PORT`, `TLS` (`on`/`off`), `USER`, `PASSWORD` if it asks for them | what it receives |
| `elasticsearch`, `opensearch` | `HOST`, `PORT`, `TLS`, `USER`, `PASSWORD` | what it receives |
| `splunk` | `HOST`, `PORT`, `TLS`, `API_KEY` (HEC token) | what it receives |
| `cloudwatch` | `REGION`, `GROUP`; AWS access through the ServiceAccount's IAM role, or `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY` | config only |
| `otlp` (OpenTelemetry) | `HOST`, `PORT`, `TLS`, `AUTHORIZATION` (such as `Bearer ...`) if needed | on a cluster |
| `http` (any JSON endpoint) | `HOST`, `PORT`, `TLS`, `URI`, `AUTHORIZATION` if needed | on a cluster |

"What it receives" was checked with a stand-in, not with the product. To change provider, change the Secret and run `kubectl -n control8-logs rollout restart ds/control8-logs`.

- Already have a collector? Skip this file and use the pod labels `control-8/product`, `control-8/app` and `control-8/environment`.
- An app that was running before gets these labels, and starts to be collected, with its next release. Adding them alone never restarts anything.
- Logs can hold personal data and secrets. Control 8 does not filter them.
- The collector runs as root to read the node's log files, without capabilities. A namespace that enforces the `restricted` pod security level refuses it. A network policy keeps other pods away from it.
- Its image is the newest Fluent Bit (5.2.2, checked 2026-12-23). Scanners report about 180 vulnerabilities in the Debian libraries inside it (11 critical, mostly curl), and Debian has a fix for none of them. If that is not acceptable for you, leave this file out and use your own collector.

## A Logs button on each app

Set `C8_LOGS_URL` to a search at your provider. `{product}`, `{app}`, `{environment}` and `{namespace}` are filled in:

```
C8_LOGS_URL: https://app.datadoghq.com/logs?query=%40product%3A{product}%20%40app%3A{app}%20%40environment%3A{environment}
```
