package cloudidentity

import (
	"fmt"

	admissionv1 "k8s.io/api/admissionregistration/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	kubevirtcorev1 "kubevirt.io/api/core/v1"

	hcov1 "github.com/kubevirt/hyperconverged-cluster-operator/api/v1"
	"github.com/kubevirt/hyperconverged-cluster-operator/controllers/operands"
	identity "github.com/kubevirt/hyperconverged-cluster-operator/pkg/cloudidentity"
	hcoutil "github.com/kubevirt/hyperconverged-cluster-operator/pkg/util"
)

func enabled(hc *hcov1.HyperConverged) bool {
	return hc.Spec.FeatureGates.IsEnabled(identity.ContainerPathVolumes)
}

const (
	policyName  = "hco-cloud-identity"
	bindingName = policyName + "-binding"
)

// NewPolicyHandler reconciles the AWS workload identity policy.
func NewPolicyHandler(cli client.Client, scheme *runtime.Scheme) operands.Operand {
	return operands.NewConditionalHandler(
		operands.NewMutatingAdmissionPolicyHandler(cli, scheme, newIdentityPolicy()),
		enabled,
		func(_ *hcov1.HyperConverged) client.Object { return newIdentityPolicyWithNameOnly() },
	)
}

// NewBindingHandler activates the policy in all workload namespaces.
func NewBindingHandler(cli client.Client, scheme *runtime.Scheme) operands.Operand {
	return operands.NewConditionalHandler(
		operands.NewMutatingAdmissionPolicyBindingHandler(cli, scheme, newIdentityBinding()),
		enabled,
		func(_ *hcov1.HyperConverged) client.Object { return newIdentityBindingWithNameOnly() },
	)
}

func newIdentityPolicyWithNameOnly() *admissionv1.MutatingAdmissionPolicy {
	return &admissionv1.MutatingAdmissionPolicy{
		TypeMeta:   metav1.TypeMeta{APIVersion: admissionv1.SchemeGroupVersion.String(), Kind: "MutatingAdmissionPolicy"},
		ObjectMeta: metav1.ObjectMeta{Name: policyName, Labels: operands.GetLabels(hcoutil.AppComponentCompute)},
	}
}

func newIdentityBindingWithNameOnly() *admissionv1.MutatingAdmissionPolicyBinding {
	return &admissionv1.MutatingAdmissionPolicyBinding{
		TypeMeta:   metav1.TypeMeta{APIVersion: admissionv1.SchemeGroupVersion.String(), Kind: "MutatingAdmissionPolicyBinding"},
		ObjectMeta: metav1.ObjectMeta{Name: bindingName, Labels: operands.GetLabels(hcoutil.AppComponentCompute)},
	}
}

func newIdentityBinding() *admissionv1.MutatingAdmissionPolicyBinding {
	binding := newIdentityBindingWithNameOnly()
	// An empty selector evaluates each ServiceAccount in the VMI namespace.
	binding.Spec = admissionv1.MutatingAdmissionPolicyBindingSpec{
		PolicyName: policyName,
		ParamRef:   &admissionv1.ParamRef{Selector: &metav1.LabelSelector{}, ParameterNotFoundAction: new(admissionv1.AllowAction)},
		MatchResources: &admissionv1.MatchResources{
			MatchPolicy:       new(admissionv1.Equivalent),
			NamespaceSelector: &metav1.LabelSelector{},
			ObjectSelector:    &metav1.LabelSelector{},
		},
	}
	return binding
}

func newIdentityPolicy() *admissionv1.MutatingAdmissionPolicy {
	policy := newIdentityPolicyWithNameOnly()
	policy.Spec = admissionv1.MutatingAdmissionPolicySpec{
		ParamKind: &admissionv1.ParamKind{APIVersion: "v1", Kind: "ServiceAccount"},
		MatchConstraints: &admissionv1.MatchResources{
			MatchPolicy:       new(admissionv1.Equivalent),
			NamespaceSelector: &metav1.LabelSelector{},
			ObjectSelector:    &metav1.LabelSelector{MatchLabels: map[string]string{identity.InjectLabel: "true"}},
			ResourceRules: []admissionv1.NamedRuleWithOperations{{RuleWithOperations: admissionv1.RuleWithOperations{
				Operations: []admissionv1.OperationType{admissionv1.Create},
				Rule:       admissionv1.Rule{APIGroups: []string{kubevirtcorev1.GroupVersion.Group}, APIVersions: []string{"v1"}, Resources: []string{"virtualmachineinstances"}, Scope: new(admissionv1.NamespacedScope)},
			}}},
		},
		Variables: []admissionv1.Variable{
			{Name: "legacyAccounts", Expression: `has(object.spec.volumes) ? object.spec.volumes.filter(v, has(v.serviceAccount)) : []`},
			{Name: "account", Expression: `has(object.spec.serviceAccountName) && object.spec.serviceAccountName != "" ? object.spec.serviceAccountName :
    (size(variables.legacyAccounts) > 0 ? variables.legacyAccounts[0].serviceAccount.serviceAccountName : "default")`},
			{Name: "eligible", Expression: fmt.Sprintf(`params.metadata.name == variables.account && has(params.metadata.annotations) &&
    %[1]q in params.metadata.annotations && params.metadata.annotations[%[1]q].trim() != ""`, identity.RoleAnnotation)},
			{Name: "volumeName", Expression: `"` + identity.VolumeName + `"`},
			{Name: "tokenPath", Expression: `"` + identity.TokenDirectory + `"`},
			{Name: "volumes", Expression: `has(object.spec.volumes) ? object.spec.volumes : []`},
			{Name: "filesystems", Expression: `has(object.spec.domain.devices) && has(object.spec.domain.devices.filesystems) ? object.spec.domain.devices.filesystems : []`},
			// ContainerPath validation requires absolute paths and forbids parent traversal.
			{Name: "available", Expression: `!variables.volumes.exists(v, v.name == variables.volumeName ||
    (has(v.containerPath) && v.containerPath.path.split("/").filter(s, s != "" && s != ".") == variables.tokenPath.split("/").filter(s, s != ""))) &&
!variables.filesystems.exists(f, f.name == variables.volumeName)`},
		},
		Mutations: []admissionv1.Mutation{{
			PatchType: admissionv1.PatchTypeJSONPatch,
			JSONPatch: &admissionv1.JSONPatch{Expression: `variables.eligible && variables.available ?
    (has(object.spec.volumes) ? [] : [JSONPatch{op: "add", path: "/spec/volumes", value: []}]) +
    [JSONPatch{op: "add", path: "/spec/volumes/-", value: Object.spec.volumes{
        name: variables.volumeName,
        containerPath: Object.spec.volumes.containerPath{path: variables.tokenPath, readOnly: true}
    }}] +
    (has(object.spec.domain.devices) ? [] : [JSONPatch{op: "add", path: "/spec/domain/devices", value: {}}]) +
    (has(object.spec.domain.devices) && has(object.spec.domain.devices.filesystems) ? [] :
        [JSONPatch{op: "add", path: "/spec/domain/devices/filesystems", value: []}]) +
    [JSONPatch{op: "add", path: "/spec/domain/devices/filesystems/-", value: Object.spec.domain.devices.filesystems{
        name: variables.volumeName, virtiofs: Object.spec.domain.devices.filesystems.virtiofs{}
    }}] : []`},
		}},
		FailurePolicy:      new(admissionv1.Ignore),
		ReinvocationPolicy: admissionv1.IfNeededReinvocationPolicy,
	}
	return policy
}
