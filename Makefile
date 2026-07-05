# Agnos DevOps lab — local workflow.
# Usage: `make help`

SHELL := /bin/bash
CLUSTER ?= agnos
ENV ?= dev
NS := agnos-$(ENV)
API_IMG := agnos/api:$(ENV)
WORKER_IMG := agnos/worker:$(ENV)
VERSION ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)

.DEFAULT_GOAL := help

.PHONY: help
help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) \
	  | awk 'BEGIN{FS=":.*?## "}{printf "  \033[36m%-20s\033[0m %s\n", $$1, $$2}'

## ---- Local dev ----
.PHONY: tidy test lint run-api run-worker
tidy: ## go mod tidy
	go mod tidy

test: ## Run unit tests with race detector
	go test -race ./...

lint: ## Vet + gofmt check
	go vet ./...
	@test -z "$$(gofmt -l .)" || (gofmt -l . && echo "run 'gofmt -w .'" && exit 1)

run-api: ## Run the API locally
	APP_ENV=dev LOG_LEVEL=debug go run ./cmd/api

run-worker: ## Run the worker locally
	APP_ENV=dev LOG_LEVEL=debug WORKER_INTERVAL=5s go run ./cmd/worker

## ---- Docker ----
.PHONY: docker-build
docker-build: ## Build API + worker images for $(ENV)
	docker build -f build/api.Dockerfile    --build-arg VERSION=$(VERSION) -t $(API_IMG) .
	docker build -f build/worker.Dockerfile --build-arg VERSION=$(VERSION) -t $(WORKER_IMG) .

## ---- Kubernetes (kind) ----
.PHONY: kind-up kind-down load deploy undeploy status
kind-up: ## Create the local kind cluster
	kind create cluster --name $(CLUSTER) --config kind-config.yaml

kind-down: ## Delete the kind cluster
	kind delete cluster --name $(CLUSTER)

load: docker-build ## Load images into kind
	kind load docker-image $(API_IMG) --name $(CLUSTER)
	kind load docker-image $(WORKER_IMG) --name $(CLUSTER)

deploy: ## Deploy overlay ENV (dev|uat|prod)
	kubectl apply -k deploy/k8s/overlays/$(ENV)
	kubectl -n $(NS) rollout status deploy/api --timeout=120s
	kubectl -n $(NS) rollout status deploy/worker --timeout=120s

undeploy: ## Remove overlay ENV
	kubectl delete -k deploy/k8s/overlays/$(ENV) --ignore-not-found

status: ## Show workloads for ENV
	kubectl -n $(NS) get deploy,pods,hpa,pdb -o wide

## ---- Monitoring ----
.PHONY: monitoring
monitoring: ## Deploy Prometheus, Grafana, and alert rules into the cluster
	kubectl create namespace monitoring --dry-run=client -o yaml | kubectl apply -f -
	kubectl -n monitoring create configmap prometheus-config \
	  --from-file=prometheus.yml=monitoring/prometheus.yml \
	  --dry-run=client -o yaml | kubectl apply -f -
	kubectl -n monitoring create configmap prometheus-rules \
	  --from-file=rules.yaml=monitoring/prometheus-rules.yaml \
	  --dry-run=client -o yaml | kubectl apply -f -
	kubectl -n monitoring create configmap grafana-datasources \
	  --from-file=prometheus.yml=monitoring/grafana/datasources/prometheus.yml \
	  --dry-run=client -o yaml | kubectl apply -f -
	kubectl -n monitoring create configmap grafana-dashboard-provider \
	  --from-file=dashboard-provider.yml=monitoring/grafana/dashboards/dashboard-provider.yml \
	  --dry-run=client -o yaml | kubectl apply -f -
	kubectl -n monitoring create configmap grafana-dashboard-devops \
	  --from-file=devops-lab.json=monitoring/grafana/dashboards/devops-lab.json \
	  --dry-run=client -o yaml | kubectl apply -f -
	kubectl apply -f monitoring/k8s/prometheus.yaml
	kubectl apply -f monitoring/k8s/grafana.yaml
	kubectl -n monitoring rollout status deploy/prometheus --timeout=120s
	kubectl -n monitoring rollout status deploy/grafana --timeout=120s

## ---- All-in-one ----
.PHONY: up
up: kind-up load deploy monitoring ## Full local bring-up (kind + images + deploy + monitoring)
	@echo "Ready. Try: make port-forward-api"

.PHONY: port-forward-api port-forward-prom port-forward-grafana
port-forward-api: ## Forward API to localhost:8080
	kubectl -n $(NS) port-forward svc/api 8080:80

port-forward-prom: ## Forward Prometheus to localhost:9090
	kubectl -n monitoring port-forward svc/prometheus 9090:9090

port-forward-grafana: ## Forward Grafana to localhost:3000
	kubectl -n monitoring port-forward svc/grafana 3000:3000
