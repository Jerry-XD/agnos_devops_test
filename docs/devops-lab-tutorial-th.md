# DevOps Lab Tutorial: คู่มืออธิบายโปรเจคและวิธีใช้งานแบบละเอียด

เอกสารนี้อธิบายโปรเจค `agnos_devops_test` ตั้งแต่ภาพรวม แนวคิด DevOps ที่ใช้ โครงสร้างไฟล์ วิธีรันบนเครื่อง วิธี build Docker วิธี deploy บน Kubernetes ด้วย kind วิธีดู monitoring และวิธีอธิบาย failure scenarios

เป้าหมายของโปรเจคนี้ไม่ใช่การทำ business logic ให้ซับซ้อน แต่เป็นการทำระบบรอบแอปให้มีลักษณะใกล้ production เช่น reliability, security, CI/CD, observability และการ recover จาก failure

---

## 1. ภาพรวมของโปรเจค

โปรเจคนี้ประกอบด้วย service หลัก 2 ตัว

1. API Service
   - เป็น HTTP API เขียนด้วย Go
   - มี endpoint สำหรับ health check, readiness check, records และ metrics
   - ใช้ structured JSON logs
   - expose Prometheus metrics

2. Background Worker Service
   - เป็น process ที่ทำงานเบื้องหลัง
   - ทำ job ตามรอบเวลาเพื่อ update timestamp ของ records ที่สร้างในวันนี้
   - มี health check และ metrics เช่นเดียวกับ API

ภาพรวมการทำงาน:

```text
Developer
   |
   v
Jenkins
   | lint/test
   | build image
   | security scan
   | deploy mock
   v
Container Images
   |
   v
Kubernetes
   |-- API Deployment
   |-- Worker Deployment
   |-- Service
   |-- HPA
   |-- PDB
   v
Prometheus
   |-- scrape /metrics
   |-- evaluate alert rules
```

---

## 2. โครงสร้างไฟล์สำคัญ

```text
.
├── cmd
│   ├── api
│   │   └── main.go                  # entrypoint ของ API service
│   └── worker
│       └── main.go                  # entrypoint ของ background worker
├── internal
│   ├── config
│   │   └── config.go                # อ่าน configuration จาก environment variables
│   ├── logging
│   │   └── logging.go               # structured JSON logger
│   ├── metrics
│   │   └── metrics.go               # Prometheus metrics
│   └── store
│       ├── store.go                 # in-memory records store
│       └── store_test.go            # unit tests ของ store
├── build
│   ├── api.Dockerfile               # multi-stage Dockerfile สำหรับ API
│   └── worker.Dockerfile            # multi-stage Dockerfile สำหรับ Worker
├── deploy
│   └── k8s
│       ├── base                     # Kubernetes manifests กลาง
│       └── overlays
│           ├── dev                  # config สำหรับ DEV
│           ├── uat                  # config สำหรับ UAT
│           └── prod                 # config สำหรับ PROD
├── monitoring
│   ├── prometheus.yml               # Prometheus scrape config
│   ├── prometheus-rules.yaml        # alert rules
│   ├── grafana                      # Grafana datasource/dashboard provisioning
│   └── k8s
│       ├── prometheus.yaml          # Prometheus deployment สำหรับ kind
│       └── grafana.yaml             # Grafana deployment สำหรับ kind
├── Jenkinsfile                      # Jenkins pipeline สำหรับ deploy จาก Ubuntu server
├── docs
│   ├── failure-scenarios.md         # คำตอบ failure scenarios
│   └── devops-lab-tutorial-th.md    # เอกสารฉบับนี้
├── Makefile                         # รวมคำสั่งใช้งานบ่อย
├── kind-config.yaml                 # config สำหรับสร้าง kind cluster
└── README.md                        # สรุปโปรเจค
```

---

## 3. API Service

ไฟล์หลัก:

```text
cmd/api/main.go
```

API service มี endpoint หลักดังนี้

| Method | Path | ใช้ทำอะไร |
|---|---|---|
| GET | `/health` | liveness check บอกว่า process ยังทำงานอยู่ |
| GET | `/ready` | readiness check บอกว่าพร้อมรับ traffic หรือไม่ |
| GET | `/records` | แสดง records จำลองใน memory |
| GET | `/metrics` | Prometheus metrics endpoint |

### 3.1 `/health`

ใช้สำหรับ Kubernetes liveness probe

ถ้า endpoint นี้ตอบ `200 OK` แปลว่า container ยังไม่ตายและ process ยังตอบสนองได้

ตัวอย่าง response:

```json
{
  "status": "ok"
}
```

แนวคิดสำคัญ:

- Liveness probe ควรเช็คแค่ว่า process ยังมีชีวิต
- ไม่ควรผูกกับ dependency ที่อาจช้า เช่น database หรือ external API
- ถ้า liveness เข้มเกินไป อาจทำให้ pod restart ถี่โดยไม่จำเป็น

### 3.2 `/ready`

ใช้สำหรับ Kubernetes readiness probe

ถ้า endpoint นี้ตอบ `200 OK` แปลว่า pod พร้อมรับ traffic จาก Service แล้ว

ตอน shutdown API จะตั้งค่า readiness เป็น false ก่อน เพื่อให้ Kubernetes หยุดส่ง traffic เข้า pod นั้น จากนั้นจึง graceful shutdown server

แนวคิดสำคัญ:

- Liveness = ยังมีชีวิตไหม
- Readiness = พร้อมรับ traffic ไหม
- สองอย่างนี้ไม่เหมือนกัน

### 3.3 `/records`

ใช้ดู records จำลองจาก in-memory store

ใน lab นี้ store เป็น memory ของแต่ละ process ไม่ใช่ database จริง จุดประสงค์คือให้ business logic เล็กที่สุด เพื่อให้เน้น DevOps setup

ในระบบจริงควรเปลี่ยนเป็น database เช่น PostgreSQL

### 3.4 `/metrics`

Prometheus จะมา scrape endpoint นี้

ตัวอย่าง metrics ที่เกี่ยวข้อง:

```text
http_requests_total
http_request_duration_seconds
```

metrics เหล่านี้ใช้คำนวณ:

- request rate
- error rate
- latency p95

---

## 4. Background Worker Service

ไฟล์หลัก:

```text
cmd/worker/main.go
```

Worker ทำงานเป็น loop ตาม interval ที่กำหนดด้วย environment variable:

```text
WORKER_INTERVAL
```

หน้าที่ของ worker:

```text
Update timestamp ของ records ที่ CreatedAt เป็นวันนี้
```

ใน code จะเรียก:

```go
db.TouchToday()
```

ซึ่งอยู่ใน:

```text
internal/store/store.go
```

### 4.1 Worker health endpoint

Worker expose HTTP server เช่นกัน เพื่อให้ Kubernetes และ Prometheus ตรวจสอบได้

Endpoint:

| Method | Path | ใช้ทำอะไร |
|---|---|---|
| GET | `/health` | liveness check |
| GET | `/ready` | readiness check หลัง worker เคย run สำเร็จแล้ว |
| GET | `/metrics` | Prometheus metrics |

### 4.2 Worker metrics

metrics สำคัญ:

```text
worker_runs_total
worker_last_success_timestamp_seconds
worker_records_updated
```

ใช้ตอบคำถามเช่น:

- worker ยังทำงานอยู่ไหม
- worker run ล่าสุดเมื่อไหร่
- run ล่าสุด update record กี่รายการ
- worker stalled หรือไม่

---

## 5. Configuration ด้วย Environment Variables

ไฟล์หลัก:

```text
internal/config/config.go
```

โปรเจคนี้อ่าน config จาก environment variables

| Env var | ความหมาย | ค่า default |
|---|---|---|
| `APP_ENV` | environment เช่น dev, uat, prod | `dev` |
| `SERVICE_NAME` | ชื่อ service ใน log/metrics | ชื่อ service ที่ส่งเข้า function |
| `HTTP_PORT` | port ที่ HTTP server listen | `8080` |
| `LOG_LEVEL` | log level | `info` |
| `WORKER_INTERVAL` | รอบการทำงานของ worker | `30s` |
| `SHUTDOWN_TIMEOUT` | timeout ตอน graceful shutdown | `15s` |

ตัวอย่างการรัน API แบบ local:

```bash
APP_ENV=dev LOG_LEVEL=debug HTTP_PORT=8080 go run ./cmd/api
```

ตัวอย่างการรัน worker แบบ local:

```bash
APP_ENV=dev LOG_LEVEL=debug WORKER_INTERVAL=5s go run ./cmd/worker
```

### ทำไมต้องใช้ env vars

เพราะ image เดียวกันควร deploy ได้ทุก environment โดยเปลี่ยนเฉพาะ config ภายนอก

ตัวอย่าง:

```text
DEV  ใช้ LOG_LEVEL=debug และ WORKER_INTERVAL=15s
UAT  ใช้ LOG_LEVEL=info  และ WORKER_INTERVAL=30s
PROD ใช้ LOG_LEVEL=info  และ WORKER_INTERVAL=60s
```

---

## 6. Structured JSON Logs

ไฟล์หลัก:

```text
internal/logging/logging.go
```

โปรเจคนี้ใช้ `log/slog` ของ Go เพื่อสร้าง JSON logs

ตัวอย่าง log:

```json
{
  "time": "2026-07-03T10:00:00Z",
  "level": "INFO",
  "msg": "worker job completed",
  "service": "worker",
  "env": "dev",
  "records_updated": 3,
  "duration_ms": 1
}
```

ข้อดีของ JSON logs:

- search ง่าย
- filter ตาม field ได้ เช่น `service=api`
- ส่งเข้า log platform ได้ง่าย เช่น Loki, Datadog, Cloud Logging
- ไม่ต้อง parse text ด้วย regex เยอะ

---

## 7. Prometheus Metrics

ไฟล์หลัก:

```text
internal/metrics/metrics.go
```

API metrics:

```text
http_requests_total
http_request_duration_seconds
```

Worker metrics:

```text
worker_runs_total
worker_last_success_timestamp_seconds
worker_records_updated
```

### 7.1 Request latency

metric:

```text
http_request_duration_seconds
```

ใช้ดูว่า request ใช้เวลานานแค่ไหน และสามารถคำนวณ p95 latency ได้

ตัวอย่าง PromQL:

```promql
histogram_quantile(0.95, sum(rate(http_request_duration_seconds_bucket[5m])) by (le, service))
```

### 7.2 Error rate

metric:

```text
http_requests_total
```

ใช้คำนวณสัดส่วน request ที่เป็น 5xx

ตัวอย่าง PromQL:

```promql
sum(rate(http_requests_total{status=~"5.."}[5m])) by (service)
/
sum(rate(http_requests_total[5m])) by (service)
```

### 7.3 Worker stalled

metric:

```text
worker_last_success_timestamp_seconds
```

ใช้ดูว่า worker run สำเร็จล่าสุดเมื่อไหร่

ตัวอย่าง PromQL:

```promql
time() - worker_last_success_timestamp_seconds > 300
```

แปลว่า worker ไม่สำเร็จมานานเกิน 300 วินาที

---

## 8. Docker Containerization

ไฟล์ Dockerfile:

```text
build/api.Dockerfile
build/worker.Dockerfile
```

Dockerfile ทั้งสองเป็น multi-stage build

### 8.1 Multi-stage build คืออะไร

แนวคิด:

```text
Stage 1: build binary ด้วย golang image
Stage 2: copy binary ไปไว้ใน runtime image ขนาดเล็ก
```

ข้อดี:

- image เล็กลง
- ไม่มี source code ใน final image
- ไม่มี compiler ใน final image
- ลด attack surface
- deploy ได้เร็วขึ้น

### 8.2 Runtime image

โปรเจคนี้ใช้:

```text
gcr.io/distroless/static:nonroot
```

ข้อดี:

- ไม่มี shell
- ไม่มี package manager
- รันด้วย non-root user
- เหมาะกับ production มากกว่า image ที่มี tool เยอะเกินจำเป็น

### 8.3 Build image ด้วย Makefile

```bash
make docker-build
```

คำสั่งนี้ build ทั้ง API และ Worker

ค่า default:

```text
ENV=dev
API image    = agnos/api:dev
Worker image = agnos/worker:dev
```

ถ้าต้องการ build สำหรับ environment อื่น:

```bash
make docker-build ENV=uat
make docker-build ENV=prod
```

---

## 9. Kubernetes

Kubernetes manifests อยู่ที่:

```text
deploy/k8s
```

โปรเจคนี้ใช้ Kustomize แบ่งเป็น:

```text
base      = manifest กลาง
overlays  = config เฉพาะ environment
```

### 9.1 Base manifests

```text
deploy/k8s/base
```

ไฟล์สำคัญ:

| ไฟล์ | ใช้ทำอะไร |
|---|---|
| `api-deployment.yaml` | สร้าง API pods |
| `worker-deployment.yaml` | สร้าง Worker pods |
| `api-service.yaml` | expose API ภายใน cluster |
| `api-hpa.yaml` | autoscale API |
| `api-pdb.yaml` | ป้องกัน voluntary disruption ทำ API หายหมด |
| `worker-pdb.yaml` | PDB สำหรับ worker |
| `configmap.yaml` | env vars กลาง |
| `kustomization.yaml` | รวม resources ทั้งหมด |

### 9.2 API Deployment

ไฟล์:

```text
deploy/k8s/base/api-deployment.yaml
```

สิ่งสำคัญที่มี:

```yaml
replicas: 2
```

เริ่มต้นมี API 2 pods เพื่อ high availability

```yaml
strategy:
  type: RollingUpdate
  rollingUpdate:
    maxUnavailable: 0
    maxSurge: 1
```

แปลว่า rollout version ใหม่โดยไม่ลดจำนวน pod ที่ available ลง

```yaml
resources:
  requests:
    cpu: 50m
    memory: 64Mi
  limits:
    cpu: 250m
    memory: 128Mi
```

requests ใช้ให้ scheduler รู้ว่าต้องจอง resource เท่าไหร่  
limits ใช้จำกัดไม่ให้ container ใช้ resource เกิน

```yaml
livenessProbe:
  httpGet:
    path: /health
    port: http
```

ถ้า liveness fail Kubernetes จะ restart container

```yaml
readinessProbe:
  httpGet:
    path: /ready
    port: http
```

ถ้า readiness fail pod จะถูกถอดออกจาก Service endpoint ชั่วคราว

```yaml
securityContext:
  allowPrivilegeEscalation: false
  readOnlyRootFilesystem: true
  capabilities:
    drop: ["ALL"]
```

ช่วย harden container ให้ปลอดภัยขึ้น

### 9.3 Worker Deployment

ไฟล์:

```text
deploy/k8s/base/worker-deployment.yaml
```

Worker แยก Deployment จาก API เพื่อให้ scale, restart, deploy และ monitor แยกกันได้

เหตุผลที่ควรแยก API กับ Worker:

- API เป็น request/response
- Worker เป็น background job
- resource pattern ไม่เหมือนกัน
- scaling strategy ไม่เหมือนกัน
- failure mode ไม่เหมือนกัน

### 9.4 Service

ไฟล์:

```text
deploy/k8s/base/api-service.yaml
```

Service ใช้เป็น stable endpoint ให้ traffic เข้า API pods

แม้ pod จะเปลี่ยนชื่อหรือถูก recreate, Service ยังใช้ชื่อเดิมได้

### 9.5 HPA

ไฟล์:

```text
deploy/k8s/base/api-hpa.yaml
```

HPA = Horizontal Pod Autoscaler

หน้าที่:

```text
เพิ่มหรือลดจำนวน API pods ตาม CPU/Memory utilization
```

ตัวอย่าง config:

```yaml
metrics:
  - type: Resource
    resource:
      name: cpu
      target:
        type: Utilization
        averageUtilization: 70
```

แปลว่า ถ้า CPU เฉลี่ยเกิน 70% ให้ scale up

### 9.6 PDB

PDB = PodDisruptionBudget

ใช้ป้องกันไม่ให้ voluntary disruption เช่น node drain ทำให้ pod หายมากเกินไปในครั้งเดียว

API PDB:

```yaml
minAvailable: 1
```

แปลว่าอย่างน้อยต้องเหลือ API pod ที่ available 1 pod

---

## 10. DEV, UAT, PROD Overlays

Kustomize overlays อยู่ที่:

```text
deploy/k8s/overlays/dev
deploy/k8s/overlays/uat
deploy/k8s/overlays/prod
```

### 10.1 DEV

ไฟล์:

```text
deploy/k8s/overlays/dev/kustomization.yaml
```

DEV เน้นประหยัด resource และ debug ง่าย

ค่าหลัก:

```text
APP_ENV=dev
LOG_LEVEL=debug
WORKER_INTERVAL=15s
API replicas=1
HPA maxReplicas=3
```

### 10.2 UAT

ไฟล์:

```text
deploy/k8s/overlays/uat/kustomization.yaml
```

UAT ใช้ทดสอบก่อน production ขนาดเล็กกว่า prod

ค่าหลัก:

```text
APP_ENV=uat
LOG_LEVEL=info
WORKER_INTERVAL=30s
API minReplicas=2
HPA maxReplicas=5
```

### 10.3 PROD

ไฟล์:

```text
deploy/k8s/overlays/prod/kustomization.yaml
```

PROD เน้น high availability

ค่าหลัก:

```text
APP_ENV=prod
LOG_LEVEL=info
WORKER_INTERVAL=60s
API minReplicas=3
API maxReplicas=20
Worker replicas=2
topology spread = DoNotSchedule
```

---

## 11. Monitoring ด้วย Prometheus และ Grafana

ไฟล์หลัก:

```text
monitoring/prometheus.yml
monitoring/prometheus-rules.yaml
monitoring/k8s/prometheus.yaml
monitoring/k8s/grafana.yaml
monitoring/grafana
```

### 11.1 Prometheus scrape config

Prometheus จะ scrape pod ที่มี annotation:

```yaml
prometheus.io/scrape: "true"
prometheus.io/port: "8080"
prometheus.io/path: "/metrics"
```

API และ Worker deployments ใส่ annotation นี้ไว้แล้ว

### 11.2 Alert rules

ไฟล์:

```text
monitoring/prometheus-rules.yaml
```

Alert ที่มี:

| Alert | เงื่อนไข | ความหมาย |
|---|---|---|
| `HighErrorRate` | 5xx ratio > 5% ต่อเนื่อง 5 นาที | API error สูง |
| `HighRequestLatencyP95` | p95 latency > 500ms ต่อเนื่อง 10 นาที | API ช้า |
| `WorkerStalled` | worker ไม่ success เกิน 300 วินาที | Worker หยุดหรือค้าง |
| `WorkerJobFailing` | worker error rate > 0 | Worker job fail |
| `PodCrashLooping` | container restart บ่อย | Pod crash loop |
| `DeploymentReplicasMismatch` | available replicas ไม่เท่าที่ต้องการ | rollout มีปัญหาหรือ node มีปัญหา |

หมายเหตุ:

- `PodCrashLooping` และ `DeploymentReplicasMismatch` ใช้ kube-state-metrics ใน production
- Prometheus ใน kind setup นี้เป็นแบบ lab-grade ไม่ใช่ HA production stack
- Production จริงควรใช้ kube-prometheus-stack พร้อม Alertmanager และ Grafana

### 11.3 Grafana dashboard

Grafana ใช้สำหรับดู metrics เป็น dashboard โดย datasource จะถูก provision ให้ชี้ไปที่ Prometheus อัตโนมัติ

ไฟล์สำคัญ:

```text
monitoring/grafana/datasources/prometheus.yml
monitoring/grafana/dashboards/dashboard-provider.yml
monitoring/grafana/dashboards/devops-lab.json
monitoring/k8s/grafana.yaml
```

Dashboard ที่เตรียมไว้ชื่อ `Agnos DevOps Lab` ใช้ดู request rate, error ratio, p95 latency, worker last success, records updated และ worker runs

---

## 12. CI/CD ด้วย Jenkins

โปรเจคนี้ใช้ Jenkins เป็น CI/CD pipeline หลัก

Pipeline definition อยู่ที่:

```text
Jenkinsfile
```

ถ้าต้อง deploy จาก Jenkins บน Ubuntu server ให้อ่านคู่มือ Jenkins แยก:

```text
docs/jenkins-deploy-th.md
```

Jenkins pipeline ของโปรเจคนี้ทำ flow หลักคือ lint/test, validate manifests, build image, scan optional, push optional และ deploy real หรือ dry-run

ไฟล์:

```text
Jenkinsfile
```

Pipeline แบ่งเป็น stages หลัก

```text
Init -> Tool Check -> Lint & Test -> Validate Kubernetes Manifests -> Build Images -> Security Scan -> Push Images -> Render Manifests -> Deploy
```

### 12.1 Stage: Init

สร้าง image tag จาก environment, Jenkins build number และ commit SHA

ตัวอย่าง tag:

```text
dev-15-a1b2c3d4e5f6
```

### 12.2 Stage: Tool Check

ตรวจว่า Jenkins agent มี tools ที่ต้องใช้:

```bash
go version
docker version
kubectl version --client=true
```

### 12.3 Stage: Lint & Test

ทำสิ่งต่อไปนี้:

```bash
gofmt
go vet ./...
go test -race -coverprofile=coverage.out ./...
```

- ตรวจ format
- ตรวจ static analysis
- รัน unit tests

### 12.4 Stage: Validate Kubernetes Manifests

validate ว่า Kubernetes manifests render ได้จริงทุก environment:

```bash
kubectl kustomize deploy/k8s/overlays/dev
kubectl kustomize deploy/k8s/overlays/uat
kubectl kustomize deploy/k8s/overlays/prod
```

### 12.5 Stage: Build Images

build Docker image ของ API และ Worker

ตัวอย่าง image:

```text
<registry>/<namespace>/api:<tag>
<registry>/<namespace>/worker:<tag>
```

### 12.6 Stage: Security Scan

ใช้ Trivy scan image ถ้า Jenkins server ติดตั้ง `trivy` ไว้

ตรวจ vulnerability ระดับ:

```text
CRITICAL
HIGH
```

ถ้าไม่ได้ติดตั้ง Trivy pipeline จะ skip stage นี้

### 12.7 Stage: Push Images

ถ้า parameter `PUSH_IMAGE=true` Jenkins จะ login เข้า registry ด้วย credential ID:

```text
docker-registry-creds
```

แล้ว push images:

```bash
docker push <api-image>
docker push <worker-image>
```

### 12.8 Stage: Render Manifests

Jenkins จะ render overlay ที่เลือก แล้วแทน image tag ใน manifest เป็น image ที่เพิ่ง build

### 12.9 Stage: Deploy

ถ้า parameter `MOCK_DEPLOY=true` จะ dry-run:

ทำสิ่งต่อไปนี้:

```bash
kubectl apply --dry-run=client -f .jenkins/render/rendered-pinned.yaml
```

ถ้า parameter `MOCK_DEPLOY=false` จะ deploy จริงด้วย kubeconfig credential ID:

```text
kubeconfig
```

แล้วรัน:

```bash
kubectl apply -f .jenkins/render/rendered-pinned.yaml
kubectl rollout status deploy/api -n agnos-<env>
kubectl rollout status deploy/worker -n agnos-<env>
```

---

## 13. วิธีใช้งานแบบ Local

### 13.1 Requirements

ควรมี tool เหล่านี้:

```text
Go
Docker
kubectl
kind
make
```

ตรวจ version:

```bash
go version
docker version
kubectl version --client
kind version
make --version
```

### 13.2 Run tests

```bash
make test
```

หรือ:

```bash
go test -race ./...
```

### 13.3 Run lint

```bash
make lint
```

คำสั่งนี้จะรัน:

```bash
go vet ./...
gofmt -l .
```

### 13.4 Run API

```bash
make run-api
```

หรือ:

```bash
APP_ENV=dev LOG_LEVEL=debug go run ./cmd/api
```

API จะ listen ที่:

```text
http://localhost:8080
```

ทดสอบ:

```bash
curl http://localhost:8080/health
curl http://localhost:8080/ready
curl http://localhost:8080/records
curl http://localhost:8080/metrics
```

### 13.5 Run Worker

เปิด terminal อีกอัน:

```bash
make run-worker
```

หรือ:

```bash
APP_ENV=dev LOG_LEVEL=debug WORKER_INTERVAL=5s go run ./cmd/worker
```

จะเห็น JSON logs ทุกครั้งที่ worker run job

---

## 14. วิธีใช้งาน Docker

### 14.1 Build images

```bash
make docker-build
```

หรือระบุ environment:

```bash
make docker-build ENV=dev
make docker-build ENV=uat
make docker-build ENV=prod
```

### 14.2 ดู images

```bash
docker images | grep agnos
```

### 14.3 Run API container

```bash
docker run --rm -p 8080:8080 \
  -e APP_ENV=dev \
  -e LOG_LEVEL=debug \
  agnos/api:dev
```

ทดสอบ:

```bash
curl http://localhost:8080/health
```

### 14.4 Run Worker container

ถ้าใช้ port เดียวกันกับ API อยู่แล้ว ให้ map ไป host port อื่น เช่น 8081

```bash
docker run --rm -p 8081:8080 \
  -e APP_ENV=dev \
  -e LOG_LEVEL=debug \
  -e WORKER_INTERVAL=5s \
  agnos/worker:dev
```

ทดสอบ worker health:

```bash
curl http://localhost:8081/health
curl http://localhost:8081/metrics
```

---

## 15. วิธีใช้งาน Kubernetes ด้วย kind

### 15.1 สร้าง cluster

```bash
make kind-up
```

คำสั่งนี้ใช้ config:

```text
kind-config.yaml
```

### 15.2 Build และ load images เข้า kind

```bash
make load
```

คำสั่งนี้จะ:

1. build Docker images
2. load images เข้า kind cluster

### 15.3 Deploy DEV environment

```bash
make deploy ENV=dev
```

ตรวจสถานะ:

```bash
make status ENV=dev
```

หรือ:

```bash
kubectl -n agnos-dev get deploy,pods,hpa,pdb -o wide
```

### 15.4 Port-forward API

```bash
make port-forward-api ENV=dev
```

เปิดอีก terminal แล้วทดสอบ:

```bash
curl http://localhost:8080/health
curl http://localhost:8080/ready
curl http://localhost:8080/records
```

### 15.5 Deploy Prometheus และ Grafana

```bash
make monitoring
```

port-forward:

```bash
make port-forward-prom
```

เปิด browser:

```text
http://localhost:9090
```

เปิด Grafana:

```bash
make port-forward-grafana
```

เปิด browser:

```text
http://localhost:3000
```

login ด้วย `admin` / `admin`

ลอง query:

```promql
http_requests_total
http_request_duration_seconds_count
worker_last_success_timestamp_seconds
worker_records_updated
```

### 15.6 All-in-one

ถ้าต้องการทำทุกอย่างในคำสั่งเดียว:

```bash
make up
```

คำสั่งนี้จะ:

1. สร้าง kind cluster
2. build images
3. load images เข้า kind
4. deploy DEV
5. deploy Prometheus

### 15.7 ลบ environment

ลบเฉพาะ deployment:

```bash
make undeploy ENV=dev
```

ลบ kind cluster:

```bash
make kind-down
```

---

## 16. คำสั่ง Kubernetes ที่ควรรู้

ดู pods:

```bash
kubectl -n agnos-dev get pods
```

ดู deployments:

```bash
kubectl -n agnos-dev get deploy
```

ดู HPA:

```bash
kubectl -n agnos-dev get hpa
```

ดู logs API:

```bash
kubectl -n agnos-dev logs deploy/api
```

ดู logs Worker:

```bash
kubectl -n agnos-dev logs deploy/worker
```

ดูรายละเอียด pod:

```bash
kubectl -n agnos-dev describe pod <pod-name>
```

ดู rollout:

```bash
kubectl -n agnos-dev rollout status deploy/api
kubectl -n agnos-dev rollout history deploy/api
```

rollback:

```bash
kubectl -n agnos-dev rollout undo deploy/api
```

render manifest จาก kustomize:

```bash
kubectl kustomize deploy/k8s/overlays/dev
kubectl kustomize deploy/k8s/overlays/uat
kubectl kustomize deploy/k8s/overlays/prod
```

---

## 17. Failure Scenarios

เอกสารคำตอบอยู่ที่:

```text
docs/failure-scenarios.md
```

สรุปแบบเข้าใจง่าย:

### 17.1 API crashes during peak hours

ระบบช่วยอัตโนมัติ:

- liveness probe restart container
- readiness probe ถอด pod ที่ไม่พร้อมออกจาก traffic
- มีหลาย replicas
- HPA scale out เมื่อ CPU/Memory สูง
- alert เช่น HighErrorRate และ PodCrashLooping แจ้งเตือน

operator ควรทำ:

- ดู logs
- ดู metrics
- เช็คว่าเป็น bug หรือ load สูง
- ถ้าเป็น release ใหม่ทำพัง ให้ rollback
- ถ้าเป็น load จริง ให้เพิ่ม maxReplicas หรือ node capacity

### 17.2 Worker fails and infinitely retries

ระบบช่วยอัตโนมัติ:

- worker ทำงานตาม interval ไม่ใช่ tight loop
- มี WorkerStalled alert
- resource limits จำกัดผลกระทบ
- CrashLoopBackOff ช่วย throttle restart

operator ควรทำ:

- เพิ่ม backoff
- เพิ่ม max retry
- ใช้ dead-letter queue
- แก้ข้อมูลที่เป็น poison record
- ทำให้ job idempotent

### 17.3 Bad deployment is released

ระบบช่วยอัตโนมัติ:

- rolling update ใช้ `maxUnavailable: 0`
- readiness gate กัน pod เสียไม่ให้รับ traffic
- old ReplicaSet ยังอยู่

operator ควรทำ:

```bash
kubectl rollout undo deploy/api -n <namespace>
```

จากนั้นตรวจ:

```bash
kubectl rollout status deploy/api -n <namespace>
```

### 17.4 Kubernetes node downs

ระบบช่วยอัตโนมัติ:

- Kubernetes reschedule pods ไป node อื่น
- topology spread ลดโอกาส pod ทั้งหมดอยู่ node เดียว
- PDB ช่วยตอน voluntary disruption

operator ควรทำ:

- เช็ค node status
- cordon/drain node ที่มีปัญหา
- ให้ autoscaler หรือ cloud provider สร้าง node ใหม่
- ตรวจว่า pods กลับมา available ครบ

---

## 18. จุดที่ควรรู้เวลาอธิบายโปรเจค

ถ้าต้อง present โปรเจคนี้ แนะนำลำดับการอธิบาย:

1. เริ่มจาก requirement
   - ต้องมี API
   - ต้องมี worker
   - ต้อง containerize
   - ต้อง deploy บน Kubernetes
   - ต้องมี CI/CD
   - ต้อง monitor ได้
   - ต้องตอบ failure scenarios ได้

2. อธิบาย architecture
   - API และ Worker แยก process
   - ทั้งคู่ expose health และ metrics
   - Prometheus scrape metrics
   - Kubernetes ดูแล restart, rollout, scaling

3. อธิบาย reliability
   - readiness/liveness/startup probes
   - rolling update
   - multiple replicas
   - HPA
   - PDB
   - topology spread

4. อธิบาย security
   - distroless image
   - non-root user
   - read-only root filesystem
   - drop Linux capabilities
   - no shell in runtime image
   - Trivy security scan

5. อธิบาย observability
   - JSON logs
   - Prometheus metrics
   - alert rules

6. อธิบาย CI/CD
   - lint/test
   - build images
   - scan
   - deploy mock

7. ปิดด้วย trade-offs
   - store เป็น in-memory เพราะเป็น lab
   - Prometheus เป็น single-replica สำหรับ kind
   - deploy เป็น mock เพราะไม่มี real cluster credential

---

## 19. Trade-offs และสิ่งที่ควรปรับถ้าเป็น Production จริง

โปรเจคนี้เหมาะกับ lab แต่ถ้าเป็น production จริงควรเพิ่มสิ่งต่อไปนี้:

1. Database จริง
   - เช่น PostgreSQL
   - ให้ API และ Worker share data เดียวกัน

2. Migration
   - ใช้ tool เช่น goose, migrate หรือ Atlas

3. Secret management
   - ใช้ Kubernetes Secret, External Secrets หรือ cloud secret manager

4. Real deployment
   - ใช้ kubeconfig secret
   - หรือใช้ GitOps เช่น Argo CD / Flux

5. Production monitoring stack
   - kube-prometheus-stack
   - Alertmanager
   - Grafana dashboard
   - kube-state-metrics

6. Better worker retry control
   - exponential backoff
   - max retry
   - dead-letter queue
   - idempotency key

7. Image pinning by digest
   - deploy ด้วย image digest แทน mutable tag

8. NetworkPolicy
   - จำกัด network access ระหว่าง pods

9. Pod anti-affinity หรือ zone spread
   - เพื่อ high availability ข้าม nodes/zones

10. Smoke test หลัง deploy
   - เช่น curl `/health` หลัง rollout

---

## 20. Checklist เทียบกับโจทย์

| Requirement | สถานะ | หลักฐาน |
|---|---|---|
| API service | ครบ | `cmd/api/main.go` |
| `GET /health` | ครบ | `/health` endpoint |
| Background worker | ครบ | `cmd/worker/main.go` |
| Update timestamp of today records | ครบ | `internal/store/store.go` |
| Multi-stage Docker builds | ครบ | `build/*.Dockerfile` |
| Env vars per DEV/UAT/PROD | ครบ | `deploy/k8s/overlays/*` |
| Separate API/Worker Deployments | ครบ | `deploy/k8s/base/*deployment.yaml` |
| Resource requests/limits | ครบ | deployment manifests |
| Readiness/liveness probes | ครบ | deployment manifests |
| HPA for API | ครบ | `api-hpa.yaml` |
| CI/CD | ครบ | `Jenkinsfile` |
| Lint/tests | ครบ | Jenkins + Makefile |
| Build images | ครบ | Jenkins |
| Security scan | ครบ | Trivy |
| Deploy step | ครบ | mocked dry-run deploy |
| Structured JSON logs | ครบ | `internal/logging` |
| Metrics latency/error rate | ครบ | `internal/metrics` |
| Alerts | ครบ | `monitoring/prometheus-rules.yaml` |
| Failure scenarios | ครบ | `docs/failure-scenarios.md` |

---

## 21. Quick Command Reference

### Local

```bash
make test
make lint
make run-api
make run-worker
```

### Docker

```bash
make docker-build
docker images | grep agnos
```

### Kubernetes kind

```bash
make kind-up
make load
make deploy ENV=dev
make status ENV=dev
make port-forward-api ENV=dev
make monitoring
make port-forward-prom
make port-forward-grafana
make kind-down
```

### Direct kubectl

```bash
kubectl kustomize deploy/k8s/overlays/dev
kubectl -n agnos-dev get pods
kubectl -n agnos-dev logs deploy/api
kubectl -n agnos-dev logs deploy/worker
kubectl -n agnos-dev get hpa
kubectl -n agnos-dev rollout status deploy/api
```

---

## 22. สรุป

โปรเจคนี้เป็น DevOps lab ที่ดี เพราะแม้ application logic จะเล็ก แต่มี production mindset ครบ:

- deploy ได้ด้วย container
- configure ผ่าน environment variables
- แยก DEV/UAT/PROD
- ใช้ Kubernetes probes, resources, HPA, PDB
- มี CI/CD pipeline
- มี security scan
- มี JSON logs
- มี Prometheus metrics และ alerts
- มี runbook สำหรับ failure scenarios

หัวใจของโปรเจคนี้คือ:

```text
Application logic can be minimal, but operation quality should be production-ready.
```
