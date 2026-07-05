# Jenkins Deployment Guide บน Ubuntu Server

เอกสารนี้อธิบายวิธีเปลี่ยน CI/CD ของโปรเจคนี้ให้ deploy ผ่าน Jenkins ที่ติดตั้งอยู่บน Ubuntu server

ไฟล์ pipeline ที่เพิ่มเข้ามา:

```text
Jenkinsfile
```

แนวคิดหลัก:

```text
Git repository
  |
  v
Jenkins Pipeline
  |-- lint & test
  |-- validate Kubernetes manifests
  |-- build Docker images
  |-- optional Trivy scan
  |-- optional push images
  |-- render manifests with pinned images
  |-- deploy to Kubernetes or dry-run
```

---

## 1. Jenkins จะทำอะไรในโปรเจคนี้

Pipeline ใน `Jenkinsfile` แบ่งเป็น stages:

| Stage | หน้าที่ |
|---|---|
| `Init` | สร้าง image tag และ image name จาก environment/build number/commit |
| `Tool Check` | ตรวจว่า Jenkins agent มี `go`, `docker`, `kubectl` |
| `Lint & Test` | รัน `gofmt`, `go vet`, `go test -race` |
| `Validate Kubernetes Manifests` | render kustomize overlays ของ dev/uat/prod |
| `Build Images` | build Docker image ของ API และ Worker |
| `Security Scan` | scan image ด้วย Trivy ถ้า server ติดตั้งไว้ |
| `Push Images` | push image เข้า registry ถ้าเปิด `PUSH_IMAGE=true` |
| `Render Manifests` | render manifest และแทน image เป็น tag ที่ build ล่าสุด |
| `Deploy` | `kubectl apply` จริง หรือ `dry-run` ถ้า `MOCK_DEPLOY=true` |

---

## 2. สิ่งที่ต้องมีบน Ubuntu Server

บน server ที่รัน Jenkins ต้องมี:

```text
Jenkins
Java 21+
Git
Go
Docker
kubectl
Trivy optional
Kubernetes access optional, ถ้าจะ deploy จริง
Docker registry optional, ถ้าจะ push image
```

หมายเหตุ: Jenkins official docs ปัจจุบันระบุว่า Jenkins ต้องใช้ Java 21 หรือใหม่กว่า และติดตั้งบน Debian/Ubuntu ผ่าน `apt` ได้จาก Jenkins repository

Official docs:

```text
https://www.jenkins.io/doc/book/installing/linux/
```

---

## 3. ติดตั้ง Jenkins บน Ubuntu

ตัวอย่างนี้ใช้ Jenkins LTS repository

### 3.1 ติดตั้ง Java 21

```bash
sudo apt update
sudo apt install -y fontconfig openjdk-21-jre
java -version
```

### 3.2 เพิ่ม Jenkins apt repository

```bash
sudo mkdir -p /etc/apt/keyrings
sudo wget -O /etc/apt/keyrings/jenkins-keyring.asc \
  https://pkg.jenkins.io/debian-stable/jenkins.io-2026.key

echo "deb [signed-by=/etc/apt/keyrings/jenkins-keyring.asc] https://pkg.jenkins.io/debian-stable binary/" \
  | sudo tee /etc/apt/sources.list.d/jenkins.list > /dev/null

sudo apt update
sudo apt install -y jenkins
```

### 3.3 Start Jenkins

```bash
sudo systemctl enable jenkins
sudo systemctl start jenkins
sudo systemctl status jenkins
```

Jenkins default port:

```text
8080
```

เปิด firewall ถ้าใช้ UFW:

```bash
sudo ufw allow 8080/tcp
sudo ufw status
```

### 3.4 Unlock Jenkins ครั้งแรก

เปิด browser:

```text
http://<server-ip>:8080
```

เอา initial password จาก:

```bash
sudo cat /var/lib/jenkins/secrets/initialAdminPassword
```

แล้วเลือก:

```text
Install suggested plugins
```

---

## 4. ติดตั้ง tools ที่ pipeline ต้องใช้

### 4.1 Git

```bash
sudo apt install -y git
git --version
```

### 4.2 Go

ถ้า Ubuntu repo มี version ที่ต้องการ:

```bash
sudo apt install -y golang-go
go version
```

ถ้าอยากคุม version Go เอง แนะนำติดตั้งจาก official Go tarball แล้วตั้ง `PATH` ให้ user `jenkins`

ตรวจว่า Jenkins มองเห็น Go:

```bash
sudo -u jenkins go version
```

### 4.3 Docker

ติดตั้ง Docker ตามวิธีที่เหมาะกับ server ของคุณ จากนั้นเพิ่ม user `jenkins` เข้า group `docker`

```bash
sudo usermod -aG docker jenkins
sudo systemctl restart jenkins
```

ตรวจ:

```bash
sudo -u jenkins docker version
sudo -u jenkins docker ps
```

ถ้า `permission denied` แปลว่า Jenkins ยังไม่มีสิทธิ์ใช้ Docker socket หรือยังไม่ได้ restart session/service

### 4.4 kubectl

ติดตั้ง `kubectl` แล้วตรวจ:

```bash
kubectl version --client
sudo -u jenkins kubectl version --client
```

### 4.5 Trivy optional

Pipeline จะ scan image ด้วย Trivy ถ้ามี command `trivy`

ถ้าไม่ได้ติดตั้ง pipeline จะ skip stage นี้อัตโนมัติ

ตรวจ:

```bash
trivy version
sudo -u jenkins trivy version
```

---

## 5. Jenkins Credentials ที่ต้องสร้าง

ไปที่:

```text
Manage Jenkins -> Credentials -> System -> Global credentials
```

### 5.1 Docker registry credentials

ใช้เมื่อเปิด parameter:

```text
PUSH_IMAGE=true
```

สร้าง credential:

```text
Kind: Username with password
ID: docker-registry-creds
Username: registry username
Password: registry password/token
```

ตัวอย่าง registry:

```text
Docker Hub
GHCR
Harbor
GitLab Container Registry
private registry
```

### 5.2 Kubernetes kubeconfig

ใช้เมื่อเปิด:

```text
MOCK_DEPLOY=false
```

สร้าง credential:

```text
Kind: Secret file
ID: kubeconfig
File: kubeconfig ที่ Jenkins ใช้ deploy เข้า cluster
```

ข้อควรระวัง:

- kubeconfig นี้ควรมีสิทธิ์เท่าที่จำเป็น
- ควรจำกัด namespace ได้ยิ่งดี
- อย่าใช้ admin kubeconfig ถ้าไม่จำเป็น

---

## 6. สร้าง Jenkins Pipeline Job

### วิธีที่แนะนำ: Multibranch Pipeline

1. เข้า Jenkins
2. กด `New Item`
3. เลือก `Multibranch Pipeline`
4. ใส่ repo URL
5. ตั้ง credentials สำหรับ Git ถ้า repo เป็น private
6. ตั้ง `Build Configuration`

```text
Mode: by Jenkinsfile
Script Path: Jenkinsfile
```

7. กด `Scan Repository Now`

### วิธีง่าย: Pipeline ธรรมดา

1. เข้า Jenkins
2. กด `New Item`
3. เลือก `Pipeline`
4. ใน Pipeline definition เลือก:

```text
Pipeline script from SCM
SCM: Git
Repository URL: <repo-url>
Script Path: Jenkinsfile
```

---

## 7. Parameters ใน Jenkinsfile

Pipeline นี้มี parameters:

| Parameter | Default | ความหมาย |
|---|---|---|
| `DEPLOY_ENV` | `dev` | เลือก overlay: `dev`, `uat`, `prod` |
| `PUSH_IMAGE` | `false` | push image เข้า registry หรือไม่ |
| `MOCK_DEPLOY` | `true` | dry-run deploy หรือ deploy จริง |
| `REGISTRY` | `localhost:5000` | Docker registry host |
| `IMAGE_NAMESPACE` | `agnos-devops-test` | path/namespace ของ image |

ตัวอย่าง image ที่ pipeline สร้าง:

```text
localhost:5000/agnos-devops-test/api:dev-15-a1b2c3d4e5f6
localhost:5000/agnos-devops-test/worker:dev-15-a1b2c3d4e5f6
```

รูปแบบ tag:

```text
<env>-<build_number>-<short_git_sha>
```

ข้อดี:

- trace กลับไปหา Jenkins build ได้
- trace กลับไปหา commit ได้
- ไม่ใช้ mutable tag อย่าง `latest`

---

## 8. การใช้งานแบบ Dry-run ก่อน

เหมาะสำหรับทดสอบ pipeline ครั้งแรก

ตั้ง parameter:

```text
DEPLOY_ENV=dev
PUSH_IMAGE=false
MOCK_DEPLOY=true
REGISTRY=localhost:5000
IMAGE_NAMESPACE=agnos-devops-test
```

ผลลัพธ์:

- รัน test
- build Docker images ใน Jenkins server
- render Kubernetes manifests
- dry-run ด้วย `kubectl apply --dry-run=client`
- ไม่ push image
- ไม่ deploy เข้า cluster จริง

---

## 9. การ Deploy จริงเข้า Kubernetes

สำหรับ deploy จริง ต้องมี:

1. Jenkins ใช้ `kubectl` ได้
2. มี kubeconfig credential ID `kubeconfig`
3. Cluster pull image จาก registry ได้
4. เปิด `PUSH_IMAGE=true`
5. เปิด `MOCK_DEPLOY=false`

ตัวอย่าง parameter:

```text
DEPLOY_ENV=dev
PUSH_IMAGE=true
MOCK_DEPLOY=false
REGISTRY=registry.example.com
IMAGE_NAMESPACE=agnos-devops-test
```

Pipeline จะทำ:

```bash
docker build ...
docker push ...
kubectl kustomize ...
replace rendered image references with the Jenkins build tag
kubectl apply -f .jenkins/render/rendered-pinned.yaml
kubectl rollout status deploy/api
kubectl rollout status deploy/worker
```

---

## 10. ถ้าใช้ kind บน Jenkins Server

ถ้า Kubernetes cluster เป็น kind ที่อยู่บน Jenkins server เดียวกัน มี 2 ทางเลือก

### ทางเลือก A: ใช้ local registry

1. สร้าง local registry เช่น `localhost:5000`
2. ให้ kind cluster pull image จาก registry นี้ได้
3. Jenkins build และ push image เข้า local registry
4. Kubernetes deploy image จาก `localhost:5000/...`

เหมาะกับ flow ที่ใกล้ production กว่า เพราะยังมี registry กลาง

### ทางเลือก B: ใช้ kind load

ใน lab local เดิมใช้:

```bash
kind load docker-image ...
```

แต่ Jenkinsfile ปัจจุบันไม่ได้ทำ `kind load` เพราะออกแบบให้ใช้ registry เป็นหลัก

ถ้าต้องการใช้ `kind load` ให้เพิ่ม stage หลัง build:

```groovy
sh '''
  kind load docker-image "${API_IMAGE}" --name agnos
  kind load docker-image "${WORKER_IMAGE}" --name agnos
'''
```

แล้วตั้ง image ให้ตรงกับ image ที่ load เข้า kind

---

## 11. วิธีดูผลหลัง Deploy

ดู namespace:

```bash
kubectl get ns
```

ดู workload:

```bash
kubectl -n agnos-dev get deploy,pods,hpa,pdb -o wide
```

ดู rollout:

```bash
kubectl -n agnos-dev rollout status deploy/api
kubectl -n agnos-dev rollout status deploy/worker
```

ดู logs:

```bash
kubectl -n agnos-dev logs deploy/api
kubectl -n agnos-dev logs deploy/worker
```

port-forward API:

```bash
kubectl -n agnos-dev port-forward svc/api 8080:80
```

ทดสอบ:

```bash
curl http://localhost:8080/health
curl http://localhost:8080/ready
curl http://localhost:8080/records
```

---

## 12. Rollback

ถ้า deploy แล้วมีปัญหา:

```bash
kubectl -n agnos-dev rollout undo deploy/api
kubectl -n agnos-dev rollout undo deploy/worker
```

ตรวจ:

```bash
kubectl -n agnos-dev rollout status deploy/api
kubectl -n agnos-dev rollout status deploy/worker
```

ดู history:

```bash
kubectl -n agnos-dev rollout history deploy/api
kubectl -n agnos-dev rollout history deploy/worker
```

---

## 13. Troubleshooting

### 13.1 Jenkins ใช้ Docker ไม่ได้

อาการ:

```text
permission denied while trying to connect to the Docker daemon socket
```

แก้:

```bash
sudo usermod -aG docker jenkins
sudo systemctl restart jenkins
sudo -u jenkins docker ps
```

### 13.2 Jenkins หา `go` ไม่เจอ

อาการ:

```text
go: command not found
```

แก้:

- ติดตั้ง Go
- ตรวจ `PATH` ของ Jenkins user

```bash
sudo -u jenkins which go
sudo -u jenkins go version
```

ถ้าติดตั้ง Go ไว้ที่ `/usr/local/go/bin/go` ให้เพิ่ม PATH ใน Jenkins service หรือใช้ Jenkins Global Tool Configuration

### 13.3 Jenkins หา `kubectl` ไม่เจอ

อาการ:

```text
kubectl: command not found
```

แก้:

```bash
sudo -u jenkins which kubectl
sudo -u jenkins kubectl version --client
```

### 13.4 Deploy จริงแล้ว Kubernetes pull image ไม่ได้

อาการ:

```text
ImagePullBackOff
ErrImagePull
```

เช็ค:

```bash
kubectl -n agnos-dev describe pod <pod-name>
```

สาเหตุที่พบบ่อย:

- image registry URL ผิด
- tag ไม่มีอยู่จริง
- cluster ไม่มี credential สำหรับ private registry
- Jenkins push image ไป registry ไม่สำเร็จ

วิธีแก้:

- ตรวจ `docker pull <image>` จาก node หรือ environment ที่เข้าถึง registry ได้
- เพิ่ม Kubernetes imagePullSecret
- ตรวจ parameter `REGISTRY` และ `IMAGE_NAMESPACE`

### 13.5 kubeconfig credential ผิด

อาการ:

```text
error: You must be logged in to the server
```

หรือ:

```text
Forbidden
```

แก้:

- ตรวจ credential ID ต้องเป็น `kubeconfig`
- ตรวจว่า kubeconfig ยังไม่หมดอายุ
- ตรวจ RBAC ว่ามีสิทธิ์ apply ใน namespace เป้าหมาย

---

## 14. Jenkins-only CI/CD

โปรเจคนี้ใช้ Jenkins เป็น CI/CD เพียงตัวเดียว โดย pipeline definition อยู่ใน `Jenkinsfile`

ถ้าส่งงาน lab สามารถอธิบายได้ว่า:

```text
CI/CD ใช้ Jenkins บน Ubuntu server ผ่าน Jenkinsfile และสามารถ deploy ไป Kubernetes ได้ผ่าน kubeconfig credential
```

---

## 15. Security Notes

สิ่งที่ควรทำเมื่อใช้ Jenkins จริง:

1. เปิด authentication และ role-based access
2. ใช้ HTTPS ผ่าน reverse proxy เช่น Nginx
3. จำกัด network access เข้า Jenkins UI
4. ไม่เก็บ password/token ใน Jenkinsfile
5. ใช้ Jenkins Credentials ทุกครั้ง
6. จำกัดสิทธิ์ kubeconfig ตาม namespace
7. จำกัดสิทธิ์ registry token ให้ push/pull เฉพาะ repository ที่ต้องใช้
8. ระวังการให้ Jenkins user เข้ากลุ่ม `docker` เพราะเทียบเท่าสิทธิ์สูงบน host

---

## 16. สรุป Flow ที่แนะนำ

สำหรับ lab:

```text
MOCK_DEPLOY=true
PUSH_IMAGE=false
```

สำหรับ deploy จริง:

```text
MOCK_DEPLOY=false
PUSH_IMAGE=true
ใช้ docker-registry-creds
ใช้ kubeconfig
```

สรุปคือ `Jenkinsfile` นี้ทำให้โปรเจคใช้ Jenkins บน Ubuntu server เป็น CI/CD หลัก โดยยังคง requirement เดิมครบ:

- lint and tests
- build container images
- security scan optional
- deploy step real or mocked
- Kubernetes manifests แยก DEV/UAT/PROD
- image tag ตาม build/commit
