# Failure Scenarios & Runbook

Short answers to the required scenarios, split into **automatic mitigation**
(already wired into this setup) and **operator action**.

## a. API crashes during peak hours

**Automatic:** liveness probe restarts the crashed container; readiness + PDB
keep traffic on healthy pods; multiple replicas (min 3 in prod) + topology
spread mean one crash ≠ outage; the HPA (CPU/mem, scaleUp window 0s) adds pods
as load rises. `HighErrorRate` and `PodCrashLooping` alerts fire.

**Operator:** confirm it's not crash-looping (if so, see (c)). Check the
`HighErrorRate` alert and structured logs for the panic/stack. If it's a load
problem not a bug, raise HPA `maxReplicas` / node capacity. If a specific
release caused it, roll back (see (c)).

## b. Worker fails and infinitely retries

**Automatic:** the worker's loop is isolated per-tick — a failure is logged and
counted (`worker_runs_total{result="error"}`) without a tight hot-loop, and the
next run waits `WORKER_INTERVAL`. `worker_last_success_timestamp` stops
advancing → `WorkerStalled` fires after 5m; `WorkerJobFailing` fires on error
rate. Resource limits cap blast radius; CrashLoopBackOff throttles restarts.

**Operator:** for a genuinely poison job add **backoff + a max-retry / dead-letter**
so it stops retrying the same bad item (idempotency already makes retries safe).
Fix or skip the offending record, redeploy. Never leave an unbounded retry
against a failing dependency — cap it and alert.

## c. Bad deployment is released

**Automatic:** `RollingUpdate` with `maxUnavailable: 0` + readiness gating means
a version that never becomes Ready won't replace healthy pods — the old
ReplicaSet keeps serving. `DeploymentReplicasMismatch` / `HighErrorRate` alert.

**Operator:** `kubectl rollout undo deploy/api -n <ns>` (or redeploy the previous
image tag/digest — images are pinned immutably per commit). Verify with
`kubectl rollout status`. Longer term: promote through DEV → UAT → PROD, add
smoke tests post-deploy, and consider canary/blue-green.

## d. Kubernetes node goes down

**Automatic:** the scheduler reschedules the node's pods onto healthy nodes;
topology spread (prod: `DoNotSchedule`) ensures replicas weren't all on that
node; PDBs protect availability during drains; ≥2 API and (prod) 2 worker
replicas across ≥3 nodes survive a single-node loss.

**Operator:** confirm the node is truly gone (`kubectl get nodes`), cordon/drain
if it's flapping, and let the cloud autoscaler / a replacement node restore
capacity. Watch that HPA has room (maxReplicas) on the remaining nodes.
