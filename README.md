# Agnos DevOps Lab

A production-shaped DevOps setup for a minimal **API** + **background worker**,
focused on reliability, security, CI/CD, and observability. Application logic is
intentionally small; the interesting parts are Docker, Kubernetes, CI/CD, and
monitoring.

- **API** (`cmd/api`) — `GET /health` (liveness), `GET /ready` (readiness),
  `GET /records`, `GET /metrics`.
- **Worker** (`cmd/worker`) — every `WORKER_INTERVAL`, refreshes `UpdatedAt` on
  **today's** records; exposes `/health`, `/ready`, `/metrics`.
- **Language:** Go 1.25 (std `net/http`, `log/slog`, `client_golang`).

- Detailed Thai walkthrough: [`docs/devops-lab-tutorial-th.md`](docs/devops-lab-tutorial-th.md)
- Jenkins deployment guide: [`docs/jenkins-deploy-th.md`](docs/jenkins-deploy-th.md)

## Architecture overview

```text
Client
  |
  v
Kubernetes Service
  |
  v
API Deployment  ---- exposes /health, /ready, /records, /metrics

Worker Deployment ---- periodically updates today's record timestamps

Prometheus ---- scrapes API/worker /metrics and evaluates alert rules

Grafana ---- visualizes API latency, error rate, request rate, and worker health

Jenkins ---- lint/test, build images, optional scan, render manifests, deploy
```

The API and worker are separate Deployments so they can be rolled out, scaled,
restarted, and monitored independently. Kubernetes provides probes, resource
controls, rolling updates, PDBs, topology spread, and HPA for the API.

## Setup instructions

Prerequisites:

- Go
- Docker
- kind
- kubectl
- make

Quick start with local kind:

```bash
make up                 # kind cluster + build/load images + deploy dev + Prometheus
make status ENV=dev
make port-forward-api   # → http://localhost:8080/health
make port-forward-prom      # → http://localhost:9090
make port-forward-grafana   # → http://localhost:3000
```

Deploy a different environment: `make deploy ENV=uat` (or `prod`).
Tear down: `make kind-down`.

Run without Kubernetes for quick local development:

```bash
make run-api      # :8080
make run-worker   # ticks every 5s
make test lint
```

## Usage instructions

After `make port-forward-api`, call the API:

```bash
curl http://localhost:8080/health
curl http://localhost:8080/ready
curl http://localhost:8080/records
curl http://localhost:8080/metrics
```

View logs:

```bash
kubectl -n agnos-dev logs deploy/api
kubectl -n agnos-dev logs deploy/worker
```

Open Prometheus:

```bash
make port-forward-prom
```

Then browse to `http://localhost:9090` and query metrics such as
`http_requests_total` or `worker_last_success_timestamp_seconds`.

Open Grafana:

```bash
make port-forward-grafana
```

Then browse to `http://localhost:3000` and log in with `admin` / `admin`.
The `Agnos DevOps Lab` dashboard is provisioned automatically.

If code changes, rebuild and redeploy:

```bash
make load ENV=dev
make deploy ENV=dev
```

## Failure scenario handling

Failure handling and runbook answers are documented in
[`docs/failure-scenarios.md`](docs/failure-scenarios.md) and
[`docs/failure-scenarios-th.md`](docs/failure-scenarios-th.md), covering:

- API crashes during peak hours
- Worker fails and infinitely retries
- Bad deployment is released
- Kubernetes node goes down

## How each requirement is met

| # | Requirement | Where |
|---|---|---|
| 1 | API `/health` + worker "touch today" job | [`cmd/api`](cmd/api/main.go), [`cmd/worker`](cmd/worker/main.go), [`internal/store`](internal/store/store.go) |
| 2 | Multi-stage Docker, env-var config per env | [`build/*.Dockerfile`](build), [`internal/config`](internal/config/config.go), overlay ConfigMaps |
| 3 | HA, separate deploys, requests/limits, probes, HPA | [`deploy/k8s/base`](deploy/k8s/base), [`overlays`](deploy/k8s/overlays) |
| 4 | CI/CD: lint/test → build → scan → deploy | [`Jenkinsfile`](Jenkinsfile) |
| 5 | JSON logs, latency/error metrics, dashboards, alerts | [`internal/logging`](internal/logging/logging.go), [`internal/metrics`](internal/metrics/metrics.go), [`monitoring`](monitoring) |
| 6 | Failure scenarios | [`docs/failure-scenarios.md`](docs/failure-scenarios.md), [`docs/failure-scenarios-th.md`](docs/failure-scenarios-th.md) |
| 7 | Docker, k8s, Jenkins, Prometheus, kind | throughout |

### 2 — Docker & config

Multi-stage builds compile a static binary in `golang:alpine`, then ship it on
`gcr.io/distroless/static:nonroot` — tiny image, no shell, non-root, read-only
root FS. All config is env vars (`APP_ENV`, `HTTP_PORT`, `LOG_LEVEL`,
`WORKER_INTERVAL`, …) with per-env values in the `dev`/`uat`/`prod` overlay
ConfigMaps.

### 3 — Kubernetes HA

Separate `api` and `worker` Deployments. HA via: multiple replicas + topology
spread across nodes (prod requires it), `maxUnavailable: 0` rolling updates,
PodDisruptionBudgets, resource requests/limits, liveness/readiness/startup
probes, and an **HPA on the API** (CPU 70% / mem 80%, dev 1–3 … prod 3–20).

### 4 — CI/CD

Jenkins: **Init** (image tag from env/build/commit) → **lint/test** (gofmt,
vet, `go test -race`) → **validate kustomize** → **build images** →
**optional Trivy scan** → **optional push** → **render pinned manifests** →
**deploy real or dry-run**.

### 5 — Monitoring

Structured JSON logs to stdout (`slog`). Metrics: `http_request_duration_seconds`
(latency histogram → p95) and `http_requests_total{status}` (→ error rate);
`worker_last_success_timestamp_seconds` and `worker_runs_total` for the worker.
Alerts in [`monitoring/prometheus-rules.yaml`](monitoring/prometheus-rules.yaml):
**HighErrorRate**, **HighRequestLatencyP95**, **WorkerStalled**,
**WorkerJobFailing**, **PodCrashLooping**, **DeploymentReplicasMismatch**.
Grafana is provisioned with Prometheus as a datasource and an
`Agnos DevOps Lab` dashboard under [`monitoring/grafana`](monitoring/grafana).

## Layout

```
cmd/{api,worker}          Go entrypoints
internal/{config,logging,metrics,store}
build/{api,worker}.Dockerfile
deploy/k8s/{base,overlays/{dev,uat,prod}}   kustomize
monitoring/               Prometheus/Grafana config, rules, in-cluster deploy
Jenkinsfile               Jenkins CI/CD pipeline
docs/                     failure runbook
```

## Notes / trade-offs

- The store is in-memory per process (lab stub). A real system shares Postgres;
  the worker's job is already idempotent so it's safe to scale/retry.
- Prometheus and Grafana here are single-replica for kind. Production would use
  kube-prometheus-stack (operator + Alertmanager + Grafana, HA).
- `make up` needs `kind` and `kubectl` installed.
