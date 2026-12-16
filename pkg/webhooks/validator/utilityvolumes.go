package validator

import (
	"errors"
	"fmt"

	hcov1 "github.com/kubevirt/hyperconverged-cluster-operator/api/v1"
)

func validateUtilityVolumesDependents(hc *hcov1.HyperConverged) error {
	if !hc.Spec.FeatureGates.IsEnabled("utilityVolumes") {
		for _, fg := range []string{"incrementalBackup", "externalVMSnapshot"} {
			if hc.Spec.FeatureGates.IsEnabled(fg) {
				return fmt.Errorf("the %s feature gate requires the utilityVolumes feature gate", fg)
			}
		}
	}

	if !hc.Spec.FeatureGates.IsEnabled("incrementalBackup") && hc.Spec.FeatureGates.IsEnabled("offlineIncrementalBackup") {
		return errors.New("the offlineIncrementalBackup feature gate requires the incrementalBackup feature gate")
	}

	return nil
}
