#!/usr/bin/env bash

export GINKGO_LABELS="${GINKGO_LABELS:-}"
export S390X_GUESTLESS_KERNEL_IMAGE="${S390X_GUESTLESS_KERNEL_IMAGE:-}"
set -exuo pipefail

INSTALLED_NAMESPACE=${INSTALLED_NAMESPACE:-"kubevirt-hyperconverged"}
OUTPUT_DIR=${ARTIFACT_DIR:-"$(pwd)/_out"}
FUNCTEST_IMAGE=${FUNCTEST_IMAGE:-}

source hack/common.sh
source cluster/kubevirtci.sh

export KUBECTL_BINARY="kubectl"

if [ "${JOB_TYPE}" == "stdci" ]; then
    KUBECONFIG=$(kubevirtci::kubeconfig)
    source ./hack/upgrade-stdci-config
    KUBECTL_BINARY="cluster/kubectl.sh"
fi

if [[ ${JOB_TYPE} = "prow" && -n ${FUNCTEST_IMAGE} ]]; then
    KUBECTL_BINARY="oc"
    computed_test_image=${FUNCTEST_IMAGE}
else
    operator_image="$($KUBECTL_BINARY -n "${INSTALLED_NAMESPACE}" get pod -l name=hyperconverged-cluster-operator -o jsonpath='{.items[0] .spec .containers[?(@.name=="hyperconverged-cluster-operator")] .image}')"
    computed_test_image="${operator_image//hyperconverged-cluster-operator/hyperconverged-cluster-functest}"
fi

function cleanup() {
    rv=$?
    if [ "x$rv" != "x0" ]; then
        date -u --rfc-3339=seconds
        echo "Error during upgrade: exit status: $rv"
        CMD=${KUBECTL_BINARY} make dump-state
        echo "*** Upgrade test failed ***"
    fi
    exit $rv
}

trap "cleanup" INT TERM EXIT

# the test image can be overwritten by the caller
FUNC_TEST_IMAGE=${FUNC_TEST_IMAGE:-${computed_test_image}}

echo "Running tests with $FUNC_TEST_IMAGE"

$KUBECTL_BINARY -n "${INSTALLED_NAMESPACE}" create serviceaccount functest \
  --dry-run -o yaml  |$KUBECTL_BINARY apply -f -

$KUBECTL_BINARY create clusterrolebinding functest-cluster-admin \
    --clusterrole=cluster-admin \
    --serviceaccount="${INSTALLED_NAMESPACE}":functest \
    --dry-run -o yaml  |$KUBECTL_BINARY apply -f -

$KUBECTL_BINARY -n "${INSTALLED_NAMESPACE}" delete pod functest --ignore-not-found --wait=true

cat <<EOF | $KUBECTL_BINARY create -f -
apiVersion: v1
kind: Pod
metadata:
  labels:
    run: functest
  name: functest
  namespace: $INSTALLED_NAMESPACE
spec:
  containers:
  - name: functest
    imagePullPolicy: Always
    args:
    - --config-file
    - hack/testFiles/test_config.yaml
    env:
    - name: INSTALLED_NAMESPACE
      value: $INSTALLED_NAMESPACE
    - name: GINKGO_LABELS
      value: "${GINKGO_LABELS}"
    - name: S390X_GUESTLESS_KERNEL_IMAGE
      value: "${S390X_GUESTLESS_KERNEL_IMAGE}"
    image: $FUNC_TEST_IMAGE
    volumeMounts:
      - mountPath: /test/output
        name: output-volume
    securityContext:
      runAsUser: 0
      capabilities:
        add: ["NET_RAW"]
    terminationMessagePolicy: FallbackToLogsOnError
  - name: copy
    imagePullPolicy: Always
    image: $FUNC_TEST_IMAGE
    command: ["/bin/sh"]
    args: [ "-c", "trap : TERM INT; sleep infinity & wait"]
    volumeMounts:
      - mountPath: /test/output
        name: output-volume
    securityContext:
      runAsUser: 0
      capabilities:
        add: ["NET_RAW"]
    terminationMessagePolicy: FallbackToLogsOnError
  volumes:
    - name: output-volume
      emptyDir: { }
  serviceAccount: functest
  restartPolicy: Never
EOF

ITERATION_WAIT_TIME=10
default_timeout_minutes=25
if [[ ${JOB_NAME:-} == *-hco-e2e-operator-sdk-aws ]]; then
  default_timeout_minutes=30
fi
timeout_minutes=${FUNCTEST_TIMEOUT_MINUTES:-$default_timeout_minutes}
if [[ ! $timeout_minutes =~ ^[1-9][0-9]*$ ]]; then
  echo "FUNCTEST_TIMEOUT_MINUTES must be a positive integer" >&2
  exit 1
fi
NUM_WAIT_ITERATIONS=$((timeout_minutes * 60 / ITERATION_WAIT_TIME))

exitCode=""

FUNCTEST_LOG_FILE="${OUTPUT_DIR}/functest-stream.log"
mkdir -p "${OUTPUT_DIR}"

$KUBECTL_BINARY wait pod --timeout=120s --for=condition=Ready -n "${INSTALLED_NAMESPACE}" functest

# Stream functest logs in the background so they are captured even if the pod disappears
($KUBECTL_BINARY -n "${INSTALLED_NAMESPACE}" logs -f pod/functest -c functest > "${FUNCTEST_LOG_FILE}" 2>&1) &
LOG_STREAM_PID=$!

POD_NOT_FOUND=false

for i in $(seq 1 ${NUM_WAIT_ITERATIONS}); do
  get_pod_rc=0
  get_pod_err="$($KUBECTL_BINARY -n "${INSTALLED_NAMESPACE}" get pod/functest -o name 2>&1 >/dev/null)" || get_pod_rc=$?
  if [[ ${get_pod_rc} -ne 0 ]]; then
    if echo "${get_pod_err}" | grep -qi 'NotFound'; then
      echo "ERROR: functest pod disappeared unexpectedly"
      POD_NOT_FOUND=true
      break
    fi
    echo "WARN: transient failure while checking functest pod (rc=${get_pod_rc}): ${get_pod_err}"

    sleep ${ITERATION_WAIT_TIME}
    continue
  fi

  exitCode=$($KUBECTL_BINARY -n "${INSTALLED_NAMESPACE}" get pod/functest -o jsonpath='{.status .containerStatuses[?(@.name=="functest")] .state .terminated .exitCode}')

  if [[ -n ${exitCode} ]]; then
    break
  fi

  echo "Waiting for completion... Iteration:$i"
  sleep ${ITERATION_WAIT_TIME}
done

# Stop the background log stream
kill ${LOG_STREAM_PID} 2>/dev/null || true
wait ${LOG_STREAM_PID} 2>/dev/null || true

if ${POD_NOT_FOUND}; then
  echo "=== Captured functest logs ==="
  cat "${FUNCTEST_LOG_FILE}" 2>/dev/null || echo "No logs captured"
  echo ""
  echo "=== functest pod events ==="
  $KUBECTL_BINARY -n "${INSTALLED_NAMESPACE}" get events --field-selector involvedObject.name=functest --sort-by='.lastTimestamp' || true
  echo "=== Recent namespace events ==="
  $KUBECTL_BINARY -n "${INSTALLED_NAMESPACE}" get events --sort-by='.lastTimestamp' | tail -50 || true
  echo "=== Node status ==="
  $KUBECTL_BINARY get nodes -o wide || true
  echo "=== Node conditions ==="
  for node in $($KUBECTL_BINARY get nodes -o jsonpath='{.items[*].metadata.name}' 2>/dev/null); do
    echo "--- Node: $node ---"
    $KUBECTL_BINARY describe node "$node" | grep -A10 "Conditions:" || true
  done
  exitCode=1
else
  if [[ -z ${exitCode} ]]; then
    $KUBECTL_BINARY -n "${INSTALLED_NAMESPACE}" get pod functest -o yaml || true
  fi

  if [[ ${NUM_WAIT_ITERATIONS} -eq $i ]]; then
    echo "ERROR: Timeout: the test pod didn't exit after $((${ITERATION_WAIT_TIME} * ${NUM_WAIT_ITERATIONS})) seconds"
  fi

  $KUBECTL_BINARY -n "${INSTALLED_NAMESPACE}" cp -c=copy functest:/test/output "$OUTPUT_DIR"
  $KUBECTL_BINARY -n "${INSTALLED_NAMESPACE}" logs functest -c functest
  $KUBECTL_BINARY -n "${INSTALLED_NAMESPACE}" delete pod functest --ignore-not-found --wait=true
fi

echo "Exiting... Exit code: $exitCode"

# exit non-zero if exit code of functest is not zero
[[ "${exitCode}" == "0" ]]

echo "Read the HCO operator and webhook logs, before they are being deleted"
LOG_DIR="${OUTPUT_DIR}/logs_after_test"
mkdir -p "${LOG_DIR}"
for pod in $(${KUBECTL_BINARY} get pod -n ${INSTALLED_NAMESPACE} -l "name in (hyperconverged-cluster-operator,hyperconverged-cluster-webhook)" -o jsonpath='{.items[*].metadata.name}'); do
  ${KUBECTL_BINARY} logs -n ${INSTALLED_NAMESPACE} "${pod}" > "${LOG_DIR}/${pod}.log"
done

# Brutally delete HCO removing the namespace where it's running"
source hack/test_delete_ns.sh
CMD=${KUBECTL_BINARY} test_delete_ns
