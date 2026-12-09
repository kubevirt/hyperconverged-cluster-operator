package validator

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/go-logr/logr"
	openshiftconfigv1 "github.com/openshift/api/config/v1"
	admissionv1 "k8s.io/api/admission/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	hcov1 "github.com/kubevirt/hyperconverged-cluster-operator/api/v1"
	"github.com/kubevirt/hyperconverged-cluster-operator/api/v1beta1"
	"github.com/kubevirt/hyperconverged-cluster-operator/controllers/handlers"
	"github.com/kubevirt/hyperconverged-cluster-operator/pkg/tlssecprofile"
	hcoutil "github.com/kubevirt/hyperconverged-cluster-operator/pkg/util"
)

const (
	validatorV1Beta1Name = "hyperConverged v1beta1 validator"
)

type WebhookV1Beta1Handler struct {
	logger       logr.Logger
	cli          client.Client
	namespace    string
	isOpenshift  bool
	decoder      admission.Decoder
	aieAvailable bool
}

func NewWebhookV1Beta1Handler(logger logr.Logger, cli client.Client, decoder admission.Decoder, namespace string, isOpenshift bool) *WebhookV1Beta1Handler {
	return &WebhookV1Beta1Handler{
		logger:       logger.WithName(validatorV1Beta1Name),
		cli:          cli,
		namespace:    namespace,
		isOpenshift:  isOpenshift,
		decoder:      decoder,
		aieAvailable: strings.TrimSpace(os.Getenv(hcoutil.AIELauncherImageEnvV)) != "",
	}
}

func (wh *WebhookV1Beta1Handler) Handle(ctx context.Context, req admission.Request) admission.Response {
	ctx = admission.NewContextWithRequest(ctx, req)
	logger, err := logr.FromContext(ctx)
	if err != nil {
		logger = wh.logger
	} else {
		logger = logger.WithName(validatorV1Beta1Name)
	}

	// Get the object in the request
	obj := &v1beta1.HyperConverged{}

	dryRun := req.DryRun != nil && *req.DryRun

	var warnings []string

	switch req.Operation {
	case admissionv1.Create:
		if err = wh.decoder.Decode(req, obj); err != nil {
			return admission.Errored(http.StatusBadRequest, err)
		}

		warnings, err = wh.ValidateCreate(ctx, logger, dryRun, obj)
	case admissionv1.Update:
		oldObj := &v1beta1.HyperConverged{}
		if err = wh.decoder.DecodeRaw(req.Object, obj); err != nil {
			return admission.Errored(http.StatusBadRequest, err)
		}
		if err = wh.decoder.DecodeRaw(req.OldObject, oldObj); err != nil {
			return admission.Errored(http.StatusBadRequest, err)
		}

		warnings, err = wh.ValidateUpdate(ctx, logger, dryRun, obj, oldObj)
	case admissionv1.Delete:
		// In reference to PR: https://github.com/kubernetes/kubernetes/pull/76346
		// OldObject contains the object being deleted
		if err = wh.decoder.DecodeRaw(req.OldObject, obj); err != nil {
			return admission.Errored(http.StatusBadRequest, err)
		}

		err = wh.ValidateDelete(ctx, logger, dryRun, obj)
	default:
		return admission.Errored(http.StatusBadRequest, fmt.Errorf("unknown operation request %q", req.Operation))
	}

	return errToResponse(err, warnings)
}

func (wh *WebhookV1Beta1Handler) ValidateCreate(_ context.Context, logger logr.Logger, dryrun bool, hc *v1beta1.HyperConverged) ([]string, error) {
	logger.Info("Validating create", "name", hc.Name, "namespace:", hc.Namespace)

	warnings, err := wh.validateCreateHyperConverged(hc)
	if err != nil {
		return warnings, err
	}

	v1hc := &hcov1.HyperConverged{}
	if err = hc.ConvertTo(v1hc); err != nil {
		return warnings, err
	}

	err = validateNVIDIAAIE(v1hc, nil, wh.aieAvailable)
	if err != nil {
		return warnings, err
	}

	if err = validateUtilityVolumesDependents(v1hc); err != nil {
		return warnings, err
	}

	if _, err = handlers.NewKubeVirt(v1hc); err != nil {
		return warnings, err
	}

	if _, err = handlers.NewCDI(v1hc); err != nil {
		return warnings, err
	}

	if _, err = handlers.NewNetworkAddons(v1hc); err != nil {
		return warnings, err
	}

	if _, _, err = handlers.NewSSP(v1hc, true); err != nil {
		return warnings, err
	}

	if !dryrun {
		tlssecprofile.SetHyperConvergedTLSSecurityProfile(hc.Spec.TLSSecurityProfile)
	}

	return warnings, nil
}

// ValidateUpdate is the ValidateUpdate webhook implementation. It calls all the resources in parallel, to dry-run the
// upgrade.
func (wh *WebhookV1Beta1Handler) ValidateUpdate(ctx context.Context, logger logr.Logger, dryrun bool, requested *v1beta1.HyperConverged, exists *v1beta1.HyperConverged) ([]string, error) {
	logger.Info("Validating update", "name", requested.Name)

	warnings, err := wh.validateUpdateHyperConverged(requested, exists)
	if err != nil {
		return warnings, err
	}

	// If no change is detected in the spec nor the annotations - nothing to validate
	if reflect.DeepEqual(exists.Spec, requested.Spec) &&
		reflect.DeepEqual(exists.Annotations, requested.Annotations) {
		return warnings, nil
	}

	v1hc := &hcov1.HyperConverged{}
	if err = requested.ConvertTo(v1hc); err != nil {
		return warnings, err
	}

	previous := &hcov1.HyperConverged{}
	if err = exists.ConvertTo(previous); err != nil {
		return warnings, err
	}
	err = validateNVIDIAAIE(v1hc, previous, wh.aieAvailable)
	if err != nil {
		return warnings, err
	}

	if err = validateUtilityVolumesDependents(v1hc); err != nil {
		return warnings, err
	}

	if err = checkOperands(ctx, wh.cli, logger, v1hc, wh.isOpenshift); err != nil {
		return warnings, err
	}

	if !dryrun {
		tlssecprofile.SetHyperConvergedTLSSecurityProfile(requested.Spec.TLSSecurityProfile)
	}

	return warnings, nil
}

func (wh *WebhookV1Beta1Handler) validateHyperConverged(hc *v1beta1.HyperConverged) ([]string, error) {
	if err := wh.validateCertConfig(hc); err != nil {
		return nil, err
	}

	if err := wh.validateDataImportCronTemplates(hc); err != nil {
		return nil, err
	}

	if err := wh.validateTLSSecurityProfiles(hc); err != nil {
		return nil, err
	}

	if err := wh.validateMediatedDeviceTypes(hc); err != nil {
		return nil, err
	}

	if err := wh.validateAffinity(hc); err != nil {
		return nil, err
	}

	return wh.validateTuningPolicy(hc), nil
}

func (wh *WebhookV1Beta1Handler) validateCreateHyperConverged(hc *v1beta1.HyperConverged) ([]string, error) {
	warnings, err := wh.validateHyperConverged(hc)
	if fgWarn := wh.validateFeatureGatesOnCreate(hc); len(fgWarn) > 0 {
		warnings = append(warnings, fgWarn...)
	}

	return warnings, err
}

func (wh *WebhookV1Beta1Handler) validateUpdateHyperConverged(requested, exists *v1beta1.HyperConverged) ([]string, error) {
	warnings, err := wh.validateHyperConverged(requested)
	if fgWarn := wh.validateFeatureGatesOnUpdate(requested, exists); len(fgWarn) > 0 {
		warnings = append(warnings, fgWarn...)
	}

	return warnings, err
}

func (wh *WebhookV1Beta1Handler) ValidateDelete(ctx context.Context, logger logr.Logger, dryrun bool, hc *v1beta1.HyperConverged) error {
	logger.Info("Validating delete", "name", hc.Name, "namespace", hc.Namespace)

	kv := handlers.NewKubeVirtWithNameOnly()
	cdi := handlers.NewCDIWithNameOnly()

	for _, obj := range []client.Object{
		kv,
		cdi,
	} {
		_, err := hcoutil.EnsureDeleted(ctx, wh.cli, obj, hc.Name, logger, true, false, true)
		if err != nil {
			logger.Error(err, "Delete validation failed", "GVK", obj.GetObjectKind().GroupVersionKind())
			return err
		}
	}
	if !dryrun {
		tlssecprofile.SetHyperConvergedTLSSecurityProfile(nil)
	}
	return nil
}

func (wh *WebhookV1Beta1Handler) validateCertConfig(hc *v1beta1.HyperConverged) error {
	minimalDuration := metav1.Duration{Duration: 10 * time.Minute}

	ccValues := make(map[string]time.Duration)
	ccValues["spec.certConfig.ca.duration"] = hc.Spec.CertConfig.CA.Duration.Duration
	ccValues["spec.certConfig.ca.renewBefore"] = hc.Spec.CertConfig.CA.RenewBefore.Duration
	ccValues["spec.certConfig.server.duration"] = hc.Spec.CertConfig.Server.Duration.Duration
	ccValues["spec.certConfig.server.renewBefore"] = hc.Spec.CertConfig.Server.RenewBefore.Duration

	for key, value := range ccValues {
		if value < minimalDuration.Duration {
			return fmt.Errorf("%v: value is too small", key)
		}
	}

	if hc.Spec.CertConfig.CA.Duration.Duration < hc.Spec.CertConfig.CA.RenewBefore.Duration {
		return errors.New("spec.certConfig.ca: duration is smaller than renewBefore")
	}

	if hc.Spec.CertConfig.Server.Duration.Duration < hc.Spec.CertConfig.Server.RenewBefore.Duration {
		return errors.New("spec.certConfig.server: duration is smaller than renewBefore")
	}

	if hc.Spec.CertConfig.CA.Duration.Duration < hc.Spec.CertConfig.Server.Duration.Duration {
		return errors.New("spec.certConfig: ca.duration is smaller than server.duration")
	}

	return nil
}

func (wh *WebhookV1Beta1Handler) validateDataImportCronTemplates(hc *v1beta1.HyperConverged) error {

	for _, dict := range hc.Spec.DataImportCronTemplates {
		val, ok := dict.Annotations[hcoutil.DataImportCronEnabledAnnotation]
		val = strings.ToLower(val)
		if ok && val != "false" && val != "true" {
			return fmt.Errorf(`the %s annotation of a dataImportCronTemplate must be either "true" or "false"`, hcoutil.DataImportCronEnabledAnnotation)
		}

		enabled := !ok || val == "true"

		if enabled && dict.Spec == nil {
			return fmt.Errorf("dataImportCronTemplate spec is empty for an enabled DataImportCronTemplate")
		}
	}

	return nil
}

func (wh *WebhookV1Beta1Handler) validateTLSSecurityProfiles(hc *v1beta1.HyperConverged) error {
	tlsSP := hc.Spec.TLSSecurityProfile

	if tlsSP == nil {
		return nil
	}

	if tlsSP.Custom == nil {
		if tlsSP.Type == openshiftconfigv1.TLSProfileCustomType {
			return fmt.Errorf("missing required field spec.tlsSecurityProfile.custom when type is Custom")
		}
		return nil
	}

	if !isValidTLSProtocolVersion(tlsSP.Custom.MinTLSVersion) {
		return fmt.Errorf("invalid value for spec.tlsSecurityProfile.custom.minTLSVersion")
	}

	if tlsSP.Custom.MinTLSVersion < openshiftconfigv1.VersionTLS13 && !hasRequiredHTTP2Ciphers(tlsSP.Custom.Ciphers) {
		return fmt.Errorf("http2: TLSConfig.CipherSuites is missing an HTTP/2-required AES_128_GCM_SHA256 cipher (need at least one of ECDHE-RSA-AES128-GCM-SHA256 or ECDHE-ECDSA-AES128-GCM-SHA256)")
	} else if tlsSP.Custom.MinTLSVersion == openshiftconfigv1.VersionTLS13 && len(tlsSP.Custom.Ciphers) > 0 {
		return fmt.Errorf("custom ciphers cannot be selected when minTLSVersion is VersionTLS13")
	}

	return nil
}

func (wh *WebhookV1Beta1Handler) validateMediatedDeviceTypes(hc *v1beta1.HyperConverged) error {
	mdc := hc.Spec.MediatedDevicesConfiguration
	if mdc != nil {
		if len(mdc.MediatedDevicesTypes) > 0 && len(mdc.MediatedDeviceTypes) > 0 && !slices.Equal(mdc.MediatedDevicesTypes, mdc.MediatedDeviceTypes) { //nolint SA1019
			return fmt.Errorf("mediatedDevicesTypes is deprecated, please use mediatedDeviceTypes instead")
		}
		for _, nmdc := range mdc.NodeMediatedDeviceTypes {
			if len(nmdc.MediatedDevicesTypes) > 0 && len(nmdc.MediatedDeviceTypes) > 0 && !slices.Equal(nmdc.MediatedDevicesTypes, nmdc.MediatedDeviceTypes) { //nolint SA1019
				return fmt.Errorf("mediatedDevicesTypes is deprecated, please use mediatedDeviceTypes instead")
			}
		}
	}
	return nil
}

func (wh *WebhookV1Beta1Handler) validateTuningPolicy(hc *v1beta1.HyperConverged) []string {
	if hc.Spec.TuningPolicy == v1beta1.HyperConvergedHighBurstProfile { //nolint SA1019
		return []string{"spec.tuningPolicy: the highBurst profile is deprecated as of v1.16.0 and will be removed in a future release"}
	}
	return nil
}

const (
	fgMovedWarning       = "spec.featureGates.%[1]s is deprecated and ignored. It will removed in a future version; use spec.%[1]s instead"
	fgDeprecationWarning = "spec.featureGates.%s is deprecated and ignored. It will be removed in a future version;"

	mDevFGDeprecationWarning = "spec.featureGates.disableMDevConfiguration is deprecated. Use spec.virtualization.mediatedDevicesConfiguration.enabled in the v1 API instead; it will be removed in a future version."

	prFGDeprecationWarning = "spec.featureGates.persistentReservation is deprecated. Use spec.storage.persistentReservationConfiguration.enabled in the v1 API instead; it will be removed in a future version."

	multiArchFGDeprecationWarning = "spec.featureGates.enableMultiArchBootImageImport is deprecated. Use spec.workloadSources.enableMultiArchBootImageImport in the v1 API instead; it will be removed in a future version."
)

func (wh *WebhookV1Beta1Handler) validateFeatureGatesOnCreate(hc *v1beta1.HyperConverged) []string {
	warnings := wh.validateDeprecatedFeatureGates(hc)
	return validateOldFGOnCreate(warnings, hc)
}

func (wh *WebhookV1Beta1Handler) validateFeatureGatesOnUpdate(requested, exists *v1beta1.HyperConverged) []string {
	warnings := wh.validateDeprecatedFeatureGates(requested)
	return validateOldFGOnUpdate(warnings, requested, exists)
}

func (wh *WebhookV1Beta1Handler) validateDeprecatedFeatureGates(hc *v1beta1.HyperConverged) []string {
	var warnings []string

	//nolint:staticcheck
	if hc.Spec.FeatureGates.WithHostPassthroughCPU != nil {
		warnings = append(warnings, fmt.Sprintf(fgDeprecationWarning, "withHostPassthroughCPU"))
	}

	//nolint:staticcheck
	if hc.Spec.FeatureGates.DeployTektonTaskResources != nil {
		warnings = append(warnings, fmt.Sprintf(fgDeprecationWarning, "deployTektonTaskResources"))
	}

	//nolint:staticcheck
	if hc.Spec.FeatureGates.DeployKubeSecondaryDNS != nil {
		warnings = append(warnings, fmt.Sprintf(fgDeprecationWarning, "deployKubeSecondaryDNS"))
	}

	//nolint:staticcheck
	if hc.Spec.FeatureGates.NonRoot != nil {
		warnings = append(warnings, fmt.Sprintf(fgDeprecationWarning, "nonRoot"))
	}

	//nolint:staticcheck
	if hc.Spec.FeatureGates.EnableManagedTenantQuota != nil {
		warnings = append(warnings, fmt.Sprintf(fgDeprecationWarning, "enableManagedTenantQuota"))
	}

	if hc.Spec.FeatureGates.DisableMDevConfiguration != nil {
		warnings = append(warnings, mDevFGDeprecationWarning)
	}

	if hc.Spec.FeatureGates.PersistentReservation != nil {
		warnings = append(warnings, prFGDeprecationWarning)
	}

	if hc.Spec.FeatureGates.EnableMultiArchBootImageImport != nil {
		warnings = append(warnings, multiArchFGDeprecationWarning)
	}

	return warnings
}

func (wh *WebhookV1Beta1Handler) validateAffinity(hc *v1beta1.HyperConverged) error {
	if hc.Spec.Workloads.NodePlacement != nil {
		if err := validateAffinity(hc.Spec.Workloads.NodePlacement.Affinity); err != nil {
			return fmt.Errorf("invalid workloads node placement affinity: %v", err.Error())
		}
	}

	if hc.Spec.Infra.NodePlacement != nil {
		if err := validateAffinity(hc.Spec.Infra.NodePlacement.Affinity); err != nil {
			return fmt.Errorf("invalid infra node placement affinity: %v", err.Error())
		}
	}

	return nil
}

func validateOldFGOnCreate(warnings []string, hc *v1beta1.HyperConverged) []string {
	//nolint:staticcheck
	if hc.Spec.FeatureGates.EnableApplicationAwareQuota != nil {
		warnings = append(warnings, fmt.Sprintf(fgMovedWarning, "enableApplicationAwareQuota"))
	}

	//nolint:staticcheck
	if hc.Spec.FeatureGates.EnableCommonBootImageImport != nil {
		warnings = append(warnings, fmt.Sprintf(fgMovedWarning, "enableCommonBootImageImport"))
	}

	//nolint:staticcheck
	if hc.Spec.FeatureGates.DeployVMConsoleProxy != nil {
		warnings = append(warnings, fmt.Sprintf(fgMovedWarning, "deployVmConsoleProxy"))
	}

	return warnings
}

func validateOldFGOnUpdate(warnings []string, hc, prevHC *v1beta1.HyperConverged) []string {
	//nolint:staticcheck
	if oldFGChanged(hc.Spec.FeatureGates.EnableApplicationAwareQuota, prevHC.Spec.FeatureGates.EnableApplicationAwareQuota) {
		warnings = append(warnings, fmt.Sprintf(fgMovedWarning, "enableApplicationAwareQuota"))
	}

	//nolint:staticcheck
	if oldFGChanged(hc.Spec.FeatureGates.EnableCommonBootImageImport, prevHC.Spec.FeatureGates.EnableCommonBootImageImport) {
		warnings = append(warnings, fmt.Sprintf(fgMovedWarning, "enableCommonBootImageImport"))
	}

	//nolint:staticcheck
	if oldFGChanged(hc.Spec.FeatureGates.DeployVMConsoleProxy, prevHC.Spec.FeatureGates.DeployVMConsoleProxy) {
		warnings = append(warnings, fmt.Sprintf(fgMovedWarning, "deployVmConsoleProxy"))
	}

	return warnings
}

func oldFGChanged(newFG, prevFG *bool) bool {
	return newFG != nil && (prevFG == nil || *newFG != *prevFG)
}
