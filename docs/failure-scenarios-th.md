# Failure Scenarios & Runbook ภาษาไทย

เอกสารนี้เป็นคำตอบสำหรับ failure scenarios ที่โจทย์กำหนด โดยแบ่งเป็น 2 ส่วน:

- **ระบบรับมืออัตโนมัติ:** สิ่งที่ setup นี้เตรียมไว้แล้ว เช่น probe, HPA, PDB, alert
- **สิ่งที่ operator ต้องทำ:** ขั้นตอนที่คนดูแลระบบควรตรวจและแก้ไข

---

## a. API crashes during peak hours

สถานการณ์:

```text
API crash ตอน traffic สูง เช่น ช่วง peak hours
```

### ระบบรับมืออัตโนมัติ

- Kubernetes `livenessProbe` จะตรวจว่า container ยังตอบ `/health` ได้หรือไม่
- ถ้า API process ตายหรือค้างจน liveness fail, Kubernetes จะ restart container
- `readinessProbe` จะถอด pod ที่ไม่พร้อมออกจาก Service endpoint เพื่อไม่ให้รับ traffic
- API มีหลาย replicas โดยเฉพาะ production ที่เริ่มจากอย่างน้อย 3 replicas
- `topologySpreadConstraints` ช่วยกระจาย pod ไปคนละ node ให้มากที่สุด ลดโอกาส service ล่มพร้อมกัน
- `PodDisruptionBudget` ช่วยให้ voluntary disruption เช่น node drain ไม่ทำให้ API pod หายหมด
- `HorizontalPodAutoscaler` ช่วยเพิ่มจำนวน API pods เมื่อ CPU หรือ memory สูง
- Alert ที่เกี่ยวข้อง:
  - `HighErrorRate`
  - `HighRequestLatencyP95`
  - `PodCrashLooping`
  - `DeploymentReplicasMismatch`

### สิ่งที่ operator ต้องทำ

1. เช็คสถานะ deployment และ pods

```bash
kubectl -n agnos-prod get deploy,pods,hpa,pdb -o wide
```

2. ดูว่า pod crash-loop หรือไม่

```bash
kubectl -n agnos-prod get pods
kubectl -n agnos-prod describe pod <pod-name>
```

3. ดู logs ของ API

```bash
kubectl -n agnos-prod logs deploy/api --tail=200
```

4. ดู metrics และ alert ใน Prometheus

ตัวอย่าง PromQL:

```promql
job:http_error_ratio:5m
job:http_request_latency_p95:5m
increase(kube_pod_container_status_restarts_total[15m])
```

5. แยกสาเหตุ

- ถ้าเป็น load สูงจริง ให้เพิ่ม HPA `maxReplicas` หรือเพิ่ม node capacity
- ถ้าเป็น bug จาก release ใหม่ ให้ rollback
- ถ้าเป็น dependency ภายนอกช้า ให้ตรวจ timeout, retry, circuit breaker และ dependency metrics

Rollback:

```bash
kubectl -n agnos-prod rollout undo deploy/api
kubectl -n agnos-prod rollout status deploy/api
```

---

## b. Worker fails and infinitely retries

สถานการณ์:

```text
Worker fail แล้ว retry ไม่หยุด หรือทำงานซ้ำกับข้อมูลเสีย
```

### ระบบรับมืออัตโนมัติ

- Worker ทำงานตามรอบ `WORKER_INTERVAL` ไม่ใช่ tight loop ที่ retry ถี่ไม่หยุด
- Worker expose `/health`, `/ready`, `/metrics`
- Metric `worker_last_success_timestamp_seconds` ใช้ดูว่า worker run สำเร็จล่าสุดเมื่อไหร่
- ถ้า worker ไม่ success นานเกิน threshold, alert `WorkerStalled` จะ fire
- ถ้ามี error run, metric `worker_runs_total{result="error"}` สามารถใช้กับ alert `WorkerJobFailing`
- Resource requests/limits จำกัดผลกระทบต่อ node
- ถ้า process crash ซ้ำ Kubernetes จะเข้าสู่ CrashLoopBackOff และหน่วง restart อัตโนมัติ

### สิ่งที่ operator ต้องทำ

1. เช็ค worker pod

```bash
kubectl -n agnos-prod get pods -l app.kubernetes.io/name=worker
```

2. ดู logs

```bash
kubectl -n agnos-prod logs deploy/worker --tail=200
```

3. ดู worker metrics

```promql
time() - worker_last_success_timestamp_seconds
rate(worker_runs_total{result="error"}[5m])
worker_records_updated
```

4. ถ้าเจอ poison record หรือข้อมูลที่ทำให้ fail ซ้ำ

- หยุดไม่ให้ retry แบบไม่จำกัด
- เพิ่ม backoff
- เพิ่ม max retry
- แยกข้อมูลเสียไป dead-letter queue หรือ dead-letter table
- ทำให้ job idempotent เพื่อ retry แล้วไม่เกิด side effect ซ้ำ

5. หลังแก้ไขแล้ว redeploy

```bash
kubectl -n agnos-prod rollout restart deploy/worker
kubectl -n agnos-prod rollout status deploy/worker
```

หมายเหตุสำหรับ lab นี้:

Worker job เป็น stub ที่ update in-memory records จึงไม่มี dependency จริงให้ fail มากนัก แต่ design ของ metrics, probes และ alert ถูกเตรียมไว้สำหรับ worker จริงใน production

---

## c. Bad deployment is released

สถานการณ์:

```text
ปล่อย release ใหม่แล้ว API/Worker มี bug หรือ pod ใหม่ไม่ ready
```

### ระบบรับมืออัตโนมัติ

- Deployment ใช้ rolling update
- API และ Worker ตั้งค่า:

```yaml
maxUnavailable: 0
maxSurge: 1
```

- ถ้า pod ใหม่ไม่ผ่าน readiness probe, pod นั้นจะไม่รับ traffic
- old ReplicaSet ยังอยู่ ทำให้ rollback ได้
- Alert ที่เกี่ยวข้อง:
  - `DeploymentReplicasMismatch`
  - `HighErrorRate`
  - `HighRequestLatencyP95`
  - `PodCrashLooping`

### สิ่งที่ operator ต้องทำ

1. เช็ค rollout status

```bash
kubectl -n agnos-prod rollout status deploy/api
kubectl -n agnos-prod rollout status deploy/worker
```

2. ดู rollout history

```bash
kubectl -n agnos-prod rollout history deploy/api
kubectl -n agnos-prod rollout history deploy/worker
```

3. ถ้า release ใหม่ทำพัง ให้ rollback

```bash
kubectl -n agnos-prod rollout undo deploy/api
kubectl -n agnos-prod rollout undo deploy/worker
```

4. ตรวจว่า rollback สำเร็จ

```bash
kubectl -n agnos-prod rollout status deploy/api
kubectl -n agnos-prod rollout status deploy/worker
kubectl -n agnos-prod get pods
```

5. หลังเหตุการณ์จบ ควรทำ post-incident

- ตรวจว่า test ไหนควรเพิ่ม
- เพิ่ม smoke test หลัง deploy
- เพิ่ม UAT gate ก่อน production
- พิจารณา canary หรือ blue/green deployment
- pin image ด้วย immutable tag หรือ digest

---

## d. Kubernetes node goes down

สถานการณ์:

```text
Kubernetes node ล่ม หายจาก cluster หรือไม่พร้อมรับ workload
```

### ระบบรับมืออัตโนมัติ

- Kubernetes scheduler จะพยายาม reschedule pods ไปยัง node ที่ยัง healthy
- API มีหลาย replicas จึงยังมี pod อื่นรับ traffic ได้
- Production overlay ใช้ topology spread แบบเข้มขึ้น เพื่อกระจาย API pods ข้าม nodes
- Worker ใน production มี 2 replicas เพื่อลดโอกาส worker หยุดทั้งระบบเมื่อ node เดียวล่ม
- PDB ช่วยป้องกัน availability ตอน voluntary disruption เช่น drain node
- Alert ที่เกี่ยวข้อง:
  - `DeploymentReplicasMismatch`
  - `PodCrashLooping`
  - node-related alerts จาก monitoring stack จริง เช่น kube-prometheus-stack

### สิ่งที่ operator ต้องทำ

1. เช็ค node status

```bash
kubectl get nodes -o wide
```

2. เช็ค pods ที่ได้รับผลกระทบ

```bash
kubectl -n agnos-prod get pods -o wide
```

3. ถ้า node ยังขึ้น ๆ ลง ๆ ให้ cordon ก่อน

```bash
kubectl cordon <node-name>
```

4. ถ้าต้องเอา workload ออกจาก node ให้ drain

```bash
kubectl drain <node-name> --ignore-daemonsets --delete-emptydir-data
```

5. รอ cloud autoscaler หรือทีม infra เพิ่ม node ใหม่

6. ตรวจว่า deployment กลับมามี replicas ครบ

```bash
kubectl -n agnos-prod get deploy
kubectl -n agnos-prod rollout status deploy/api
kubectl -n agnos-prod rollout status deploy/worker
```

7. ถ้า capacity ไม่พอ

- เพิ่ม node
- เพิ่ม node group capacity
- ลด resource requests ชั่วคราวถ้าเหมาะสม
- เพิ่ม HPA maxReplicas เมื่อ capacity พร้อม

---

## สรุปสั้นสำหรับส่งงาน

| Scenario | ระบบช่วยอะไร | Operator ทำอะไร |
|---|---|---|
| API crash during peak | liveness restart, readiness remove traffic, HPA scale, multiple replicas, alerts | ดู logs/metrics, เพิ่ม capacity หรือ rollback |
| Worker infinite retry | interval-based run, stalled alert, resource limits, CrashLoopBackOff | เพิ่ม backoff/max retry/dead-letter, แก้ poison record, redeploy |
| Bad deployment | rolling update, readiness gate, old ReplicaSet, alerts | `kubectl rollout undo`, ตรวจ rollout status, เพิ่ม smoke tests |
| Node down | reschedule pods, topology spread, PDB, multiple replicas | cordon/drain, เพิ่ม node capacity, ตรวจ replicas กลับมาครบ |

