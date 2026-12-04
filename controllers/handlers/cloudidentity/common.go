package cloudidentity

import (
	configv1 "github.com/openshift/api/config/v1"
	"k8s.io/utils/ptr"

	hcov1 "github.com/kubevirt/hyperconverged-cluster-operator/api/v1"
	"github.com/kubevirt/hyperconverged-cluster-operator/pkg/util"
)

const ContainerPathVolumes = "ContainerPathVolumes"

func SupportedPlatform() bool {
	ci := util.GetClusterInfo()
	return ci.IsOpenshift() && ci.PlatformType() == configv1.AWSPlatformType
}

func Enabled(hc *hcov1.HyperConverged) bool {
	return ptr.Deref(hc.Spec.Deployment.DeployCloudIdentityPolicy, true) && SupportedPlatform() && hc.Spec.FeatureGates.IsEnabled(ContainerPathVolumes)
}
