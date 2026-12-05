#!/usr/bin/env bash

set -euo pipefail

export INSTALLED_NAMESPACE=${INSTALLED_NAMESPACE:-"kubevirt-hyperconverged"}

source hack/common.sh
source cluster/kubevirtci.sh

export KUBECTL_BINARY="kubectl"

if [ "${JOB_TYPE}" == "stdci" ]; then
    KUBECONFIG=$(kubevirtci::kubeconfig)
    source ./hack/upgrade-stdci-config
    KUBECTL_BINARY="cluster/kubectl.sh"
fi

if [ -n "${OPENSHIFT_BUILD_NAMESPACE:-}" ]; then
    KUBECTL_BINARY="oc"
fi

# when the tests are run in a pod, in-cluster config will be used
KUBECONFIG_FLAG=""
if [[ -n "${KUBECONFIG-}" ]]; then
  KUBECONFIG_FLAG="-kubeconfig=${KUBECONFIG}"
fi

source ./hack/check_operator_condition.sh
printOperatorCondition

GINKGO_LABELS="${GINKGO_LABELS:-}"
# Select the AWS workload identity spec only on OpenShift AWS clusters.
infrastructure_crd=$(${KUBECTL_BINARY} get crd infrastructures.config.openshift.io --ignore-not-found -o name)
if [[ -n "${infrastructure_crd}" ]]; then
  platform=$(${KUBECTL_BINARY} get infrastructure.config.openshift.io cluster -o jsonpath='{.status.platformStatus.type}')
else
  platform=""
fi
if [[ ${platform} != AWS ]]; then
  GINKGO_LABELS="${GINKGO_LABELS:+(${GINKGO_LABELS}) && }!OPENSHIFT_AWS_ONLY"
fi
if ! echo "${GINKGO_LABELS}" | grep -q "tls-monitoring"; then
  if [[ ! -v KUBERNETES_SERVICE_HOST ]] && ! ${KUBECTL_BINARY} get crd "prometheusrules.monitoring.coreos.com" "servicemonitors.monitoring.coreos.com" > /dev/null 2>&1; then
    if [[ -n "${GINKGO_LABELS}" ]]; then
      GINKGO_LABELS="${GINKGO_LABELS} && "
    fi
    GINKGO_LABELS="${GINKGO_LABELS}"'!tls-monitoring'
  fi
fi

echo "GINKGO_LABELS=${GINKGO_LABELS}"
S390X_GUESTLESS_KERNEL_IMAGE="${S390X_GUESTLESS_KERNEL_IMAGE:-quay.io/kubevirt/s390x-guestless-kernel:${KUBEVIRT_VERSION}}"
echo "S390X_GUESTLESS_KERNEL_IMAGE=${S390X_GUESTLESS_KERNEL_IMAGE}"
${TEST_OUT_PATH}/func-tests.test -ginkgo.v -ginkgo.junit-report="${TEST_OUT_PATH}/output/junit.xml" -installed-namespace="${INSTALLED_NAMESPACE}" -cdi-namespace="${INSTALLED_NAMESPACE}" -s390x-guestless-kernel-image="${S390X_GUESTLESS_KERNEL_IMAGE}" --ginkgo.label-filter="${GINKGO_LABELS}" "$@" "${KUBECONFIG_FLAG}"

# wait a minute to allow all VMs to be deleted before attempting to change node placement configuration
sleep 60

# Check the webhook, to see if it allow updating of the HyperConverged CR
NODE_PLACEMENT_PATCH='{"spec":{"deployment":{"nodePlacements":{"infra":{"tolerations":[{"effect":"NoSchedule","key":"key","operator":"Equal","value":"value"}]},"workload":{"tolerations":[{"effect":"NoSchedule","key":"key","operator":"Equal","value":"value"}]}}}}}'
./hack/retry.sh 10 3 "${KUBECTL_BINARY} patch hco -n ${INSTALLED_NAMESPACE} kubevirt-hyperconverged -p '${NODE_PLACEMENT_PATCH}' --type=merge"

# Read the HyperConverged CR
${KUBECTL_BINARY} get hco -n "${INSTALLED_NAMESPACE}" kubevirt-hyperconverged -o yaml

# wait a bit to make sure the VMs are deleted
sleep 60

# check if HCO is able to correctly add back a label used as a label selector
${KUBECTL_BINARY} label priorityclass kubevirt-cluster-critical app-
sleep 10
[[ $(${KUBECTL_BINARY} get priorityclass kubevirt-cluster-critical -o=jsonpath='{.metadata.labels.app}') == 'kubevirt-hyperconverged' ]]
