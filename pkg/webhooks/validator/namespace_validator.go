package validator

import (
	"context"
	"net/http"

	"github.com/go-logr/logr"
	admissionv1 "k8s.io/api/admission/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	hcov1 "github.com/kubevirt/hyperconverged-cluster-operator/api/v1"
	hcoutil "github.com/kubevirt/hyperconverged-cluster-operator/pkg/util"
)

const (
	ignoreOperationMessage   = "ignoring other operations"
	admittingDeletionMessage = "the hcoNamespace doesn't contain HyperConverged CR, admitting its deletion"
	deniedDeletionMessage    = "HyperConverged CR is still present, please remove it before deleting the containing hcoNamespace"
)

var (
	nsValidatorLogger = logf.Log.WithName("hcoNamespace validator")

	_ admission.Handler = &NsValidator{}
)

// NsValidator validates namespace delete requests
type NsValidator struct {
	decoder   admission.Decoder
	cli       client.Client
	namespace string
}

func NewNSValidator(cli client.Client, decoder admission.Decoder, namespace string) *NsValidator {
	return &NsValidator{
		cli:       cli,
		namespace: namespace,
		decoder:   decoder,
	}
}

func (nm *NsValidator) Handle(ctx context.Context, req admission.Request) admission.Response {
	logger, err := logr.FromContext(ctx)
	if err != nil {
		logger = nsValidatorLogger
	}

	logger.Info("reaching NsValidator.Handle")

	if req.Operation == admissionv1.Delete {
		return nm.handleNSDelete(ctx, req, logger)
	}

	// ignoring other operations
	return admission.Allowed(ignoreOperationMessage)

}

func (nm *NsValidator) handleNSDelete(ctx context.Context, req admission.Request, logger logr.Logger) admission.Response {
	ns := &corev1.Namespace{}

	// In reference to PR: https://github.com/kubernetes/kubernetes/pull/76346
	// OldObject contains the object being deleted
	err := nm.decoder.DecodeRaw(req.OldObject, ns)
	if err != nil {
		logger.Error(err, "failed decoding hcoNamespace object")
		return admission.Errored(http.StatusBadRequest, err)
	}

	admitted, err := nm.handleValidatingNSDelete(ctx, ns, logger)
	if err != nil {
		return admission.Errored(http.StatusInternalServerError, err)
	}

	if admitted {
		return admission.Allowed(admittingDeletionMessage)
	}

	return admission.Denied(deniedDeletionMessage)
}

func (nm *NsValidator) handleValidatingNSDelete(ctx context.Context, ns *corev1.Namespace, logger logr.Logger) (bool, error) {
	logger.Info("validating hcoNamespace deletion", "name", ns.Name)

	if ns.Name != nm.namespace {
		logger.Info("ignoring request for a different hcoNamespace")
		return true, nil
	}

	// Block the deletion if the hcoNamespace with a clear error message
	// if HCO CR is still there
	hcoExist, err := isHCOExist(ctx, nm.cli, nm.namespace)
	if err != nil {
		logger.Error(err, "failed getting HyperConverged CR")
		return false, err
	}

	if hcoExist {
		logger.Info("HCO CR still exists, forbid hcoNamespace deletion")
		return false, nil
	}

	return true, nil
}

func isHCOExist(ctx context.Context, cli client.Client, namespace string) (bool, error) {
	hco := &hcov1.HyperConverged{
		Name:      hcoutil.HyperConvergedName,
		Namespace: namespace,
	}

	err := cli.Get(ctx, client.ObjectKeyFromObject(hco), hco)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return false, nil
		}

		return false, err
	}

	return true, nil
}
