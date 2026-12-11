package validator

import (
	"fmt"

	hcov1 "github.com/kubevirt/hyperconverged-cluster-operator/api/v1"
)

func validateUtilityVolumesDependents(hc *hcov1.HyperConverged) error {
	if hc.Spec.FeatureGates.IsEnabled("utilityVolumes") {
		return nil
	}

	for _, fg := range []string{"incrementalBackup", "externalVMSnapshot"} {
		if hc.Spec.FeatureGates.IsEnabled(fg) {
			return fmt.Errorf("the %s feature gate requires the utilityVolumes feature gate", fg)
		}
	}

	return nil
}
