package operands

import (
	"errors"
	"reflect"

	admissionv1 "k8s.io/api/admissionregistration/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	hcov1 "github.com/kubevirt/hyperconverged-cluster-operator/api/v1"
	"github.com/kubevirt/hyperconverged-cluster-operator/controllers/common"
	hcoutil "github.com/kubevirt/hyperconverged-cluster-operator/pkg/util"
)

// NewMutatingAdmissionPolicyHandler reconciles the policy spec and managed labels.
func NewMutatingAdmissionPolicyHandler(cli client.Client, scheme *runtime.Scheme, policy *admissionv1.MutatingAdmissionPolicy) *GenericOperand {
	return NewGenericOperand(cli, scheme, "MutatingAdmissionPolicy", &policyHooks{policy: policy}, false)
}

// NewMutatingAdmissionPolicyBindingHandler reconciles the binding spec and managed labels.
func NewMutatingAdmissionPolicyBindingHandler(cli client.Client, scheme *runtime.Scheme, binding *admissionv1.MutatingAdmissionPolicyBinding) *GenericOperand {
	return NewGenericOperand(cli, scheme, "MutatingAdmissionPolicyBinding", &bindingHooks{binding: binding}, false)
}

type policyHooks struct {
	policy *admissionv1.MutatingAdmissionPolicy
}

func (h *policyHooks) GetFullCr(_ *hcov1.HyperConverged) (client.Object, error) {
	return h.policy.DeepCopy(), nil
}

func (*policyHooks) GetEmptyCr() client.Object { return &admissionv1.MutatingAdmissionPolicy{} }

func (*policyHooks) UpdateCR(req *common.HcoRequest, cli client.Client, exists runtime.Object, required runtime.Object) (bool, bool, error) {
	policy, ok := required.(*admissionv1.MutatingAdmissionPolicy)
	found, foundOK := exists.(*admissionv1.MutatingAdmissionPolicy)
	if !ok || !foundOK {
		return false, false, errors.New("can't convert to MutatingAdmissionPolicy")
	}
	return updateAdmissionObject(req, cli, found, policy, reflect.DeepEqual(policy.Spec, found.Spec), func() {
		policy.Spec.DeepCopyInto(&found.Spec)
	})
}

type bindingHooks struct {
	binding *admissionv1.MutatingAdmissionPolicyBinding
}

func (h *bindingHooks) GetFullCr(_ *hcov1.HyperConverged) (client.Object, error) {
	return h.binding.DeepCopy(), nil
}
func (*bindingHooks) GetEmptyCr() client.Object {
	return &admissionv1.MutatingAdmissionPolicyBinding{}
}

func (*bindingHooks) UpdateCR(req *common.HcoRequest, cli client.Client, exists runtime.Object, required runtime.Object) (bool, bool, error) {
	binding, ok := required.(*admissionv1.MutatingAdmissionPolicyBinding)
	found, foundOK := exists.(*admissionv1.MutatingAdmissionPolicyBinding)
	if !ok || !foundOK {
		return false, false, errors.New("can't convert to MutatingAdmissionPolicyBinding")
	}
	return updateAdmissionObject(req, cli, found, binding, reflect.DeepEqual(binding.Spec, found.Spec), func() {
		binding.Spec.DeepCopyInto(&found.Spec)
	})
}

// updateAdmissionObject preserves unrelated metadata while reconciling the operand spec and managed labels.
func updateAdmissionObject(req *common.HcoRequest, cli client.Client, found, required client.Object, specEqual bool, copySpec func()) (bool, bool, error) {
	if specEqual && hcoutil.CompareLabels(required, found) {
		return false, false, nil
	}
	copySpec()
	metadata := metav1.ObjectMeta{Labels: found.GetLabels()}
	hcoutil.MergeLabels(&metav1.ObjectMeta{Labels: required.GetLabels()}, &metadata)
	found.SetLabels(metadata.Labels)
	if err := cli.Update(req.Ctx, found); err != nil {
		return false, false, err
	}
	return true, !req.HCOTriggered, nil
}
