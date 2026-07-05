pipeline {
  agent any

  options {
    buildDiscarder(logRotator(numToKeepStr: '20'))
    disableConcurrentBuilds()
  }

  parameters {
    choice(name: 'DEPLOY_ENV', choices: ['dev', 'uat', 'prod'], description: 'Kubernetes overlay/environment to deploy.')
    booleanParam(name: 'PUSH_IMAGE', defaultValue: false, description: 'Push Docker images to REGISTRY. Enable for real server/cluster deploys.')
    booleanParam(name: 'MOCK_DEPLOY', defaultValue: true, description: 'Use kubectl dry-run instead of applying to a real cluster.')
    string(name: 'REGISTRY', defaultValue: 'localhost:5000', description: 'Docker registry host, e.g. ghcr.io/my-org or registry.example.com.')
    string(name: 'IMAGE_NAMESPACE', defaultValue: 'agnos-devops-test', description: 'Image namespace/repository prefix inside the registry.')
  }

  environment {
    GOFLAGS = '-mod=mod'
    RENDER_DIR = ".jenkins/render"
  }

  stages {
    stage('Init') {
      steps {
        script {
          env.VERSION = env.GIT_COMMIT ?: 'local'
          env.SHORT_SHA = env.GIT_COMMIT ? env.GIT_COMMIT.take(12) : 'local'
          env.IMAGE_TAG = "${params.DEPLOY_ENV}-${env.BUILD_NUMBER}-${env.SHORT_SHA}"
          env.API_IMAGE = "${params.REGISTRY}/${params.IMAGE_NAMESPACE}/api:${env.IMAGE_TAG}"
          env.WORKER_IMAGE = "${params.REGISTRY}/${params.IMAGE_NAMESPACE}/worker:${env.IMAGE_TAG}"
          env.KUBE_NAMESPACE = "agnos-${params.DEPLOY_ENV}"
        }
        sh '''
          set -eu
          echo "Deploy environment: ${DEPLOY_ENV}"
          echo "API image: ${API_IMAGE}"
          echo "Worker image: ${WORKER_IMAGE}"
          echo "Mock deploy: ${MOCK_DEPLOY}"
        '''
      }
    }

    stage('Tool Check') {
      steps {
        sh '''
          set -eu
          go version
          docker version
          kubectl version --client=true
        '''
      }
    }

    stage('Lint & Test') {
      steps {
        sh '''
          set -eu
          test -z "$(gofmt -l .)" || (gofmt -l . && echo "run gofmt -w ." && exit 1)
          go vet ./...
          go test -race -coverprofile=coverage.out ./...
        '''
      }
      post {
        always {
          archiveArtifacts artifacts: 'coverage.out', allowEmptyArchive: true
        }
      }
    }

    stage('Validate Kubernetes Manifests') {
      steps {
        sh '''
          set -eu
          for env_name in dev uat prod; do
            kubectl kustomize "deploy/k8s/overlays/${env_name}" > /dev/null
          done
        '''
      }
    }

    stage('Build Images') {
      steps {
        sh '''
          set -eu
          docker build -f build/api.Dockerfile \
            --build-arg VERSION="${VERSION}" \
            -t "${API_IMAGE}" .
          docker build -f build/worker.Dockerfile \
            --build-arg VERSION="${VERSION}" \
            -t "${WORKER_IMAGE}" .
        '''
      }
    }

    stage('Security Scan') {
      steps {
        sh '''
          set -eu
          if command -v trivy >/dev/null 2>&1; then
            trivy image --severity HIGH,CRITICAL --exit-code 0 "${API_IMAGE}"
            trivy image --severity HIGH,CRITICAL --exit-code 0 "${WORKER_IMAGE}"
          else
            echo "Trivy is not installed on this Jenkins agent; skipping optional scan."
          fi
        '''
      }
    }

    stage('Push Images') {
      when {
        expression { return params.PUSH_IMAGE }
      }
      steps {
        withCredentials([usernamePassword(credentialsId: 'docker-registry-creds', usernameVariable: 'REGISTRY_USER', passwordVariable: 'REGISTRY_PASSWORD')]) {
          sh '''
            set -eu
            echo "${REGISTRY_PASSWORD}" | docker login "${REGISTRY}" -u "${REGISTRY_USER}" --password-stdin
            docker push "${API_IMAGE}"
            docker push "${WORKER_IMAGE}"
            docker logout "${REGISTRY}"
          '''
        }
      }
    }

    stage('Render Manifests') {
      steps {
        sh '''
          set -eu
          rm -rf "${RENDER_DIR}"
          mkdir -p "${RENDER_DIR}"
          kubectl kustomize "deploy/k8s/overlays/${DEPLOY_ENV}" > "${RENDER_DIR}/rendered.yaml"
          awk '
            $1 == "image:" && $2 ~ /^agnos\\/api:/ {
              sub(/image:.*/, "image: " ENVIRON["API_IMAGE"])
              print
              next
            }
            $1 == "image:" && $2 ~ /^agnos\\/worker:/ {
              sub(/image:.*/, "image: " ENVIRON["WORKER_IMAGE"])
              print
              next
            }
            { print }
          ' "${RENDER_DIR}/rendered.yaml" > "${RENDER_DIR}/rendered-pinned.yaml"
          echo "Rendered manifests for ${DEPLOY_ENV}:"
          grep -E 'image: |kind: |name: ' "${RENDER_DIR}/rendered-pinned.yaml" | head -80
        '''
      }
      post {
        always {
          archiveArtifacts artifacts: '.jenkins/render/*.yaml', allowEmptyArchive: true
        }
      }
    }

    stage('Deploy') {
      steps {
        script {
          if (params.MOCK_DEPLOY) {
            sh '''
              set -eu
              kubectl apply --dry-run=client -f "${RENDER_DIR}/rendered-pinned.yaml"
              echo "MOCK_DEPLOY=true: validated manifests only. No cluster changes were applied."
            '''
          } else {
            withCredentials([file(credentialsId: 'kubeconfig', variable: 'KUBECONFIG_FILE')]) {
              sh '''
                set -eu
                export KUBECONFIG="${KUBECONFIG_FILE}"
                kubectl apply -f "${RENDER_DIR}/rendered-pinned.yaml"
                kubectl -n "${KUBE_NAMESPACE}" rollout status deploy/api --timeout=180s
                kubectl -n "${KUBE_NAMESPACE}" rollout status deploy/worker --timeout=180s
                kubectl -n "${KUBE_NAMESPACE}" get deploy,pods,hpa,pdb -o wide
              '''
            }
          }
        }
      }
    }
  }

  post {
    success {
      echo "Pipeline finished successfully for ${params.DEPLOY_ENV}. API image: ${env.API_IMAGE}, Worker image: ${env.WORKER_IMAGE}"
    }
    failure {
      echo "Pipeline failed. Check the stage logs above for the first error."
    }
    always {
      sh '''
        docker image ls "${REGISTRY}/${IMAGE_NAMESPACE}/api" || true
        docker image ls "${REGISTRY}/${IMAGE_NAMESPACE}/worker" || true
      '''
    }
  }
}
