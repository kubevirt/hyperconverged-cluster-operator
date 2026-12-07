package validator

import (
	"errors"

	hcov1 "github.com/kubevirt/hyperconverged-cluster-operator/api/v1"
)

var errIncrementalBackupWithoutUtilityVolumes = errors.New("the incrementalBackup feature gate requires the utilityVolumes feature gate")

func validateIncrementalBackup(hc *hcov1.HyperConverged) error {
	if hc.Spec.FeatureGates.IsEnabled("incrementalBackup") && !hc.Spec.FeatureGates.IsEnabled("utilityVolumes") {
		return errIncrementalBackupWithoutUtilityVolumes
	}
	return nil
}
