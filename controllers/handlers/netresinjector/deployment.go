package netresinjector

import (
	"crypto/tls"
	"fmt"
	"os"
	"strings"

	openshiftconfigv1 "github.com/openshift/api/config/v1"
	"github.com/openshift/library-go/pkg/crypto"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/sets"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	hcov1 "github.com/kubevirt/hyperconverged-cluster-operator/api/v1"
	"github.com/kubevirt/hyperconverged-cluster-operator/controllers/common"
	"github.com/kubevirt/hyperconverged-cluster-operator/controllers/operands"
	"github.com/kubevirt/hyperconverged-cluster-operator/pkg/nodeinfo"
	"github.com/kubevirt/hyperconverged-cluster-operator/pkg/tlssecprofile"
	hcoutil "github.com/kubevirt/hyperconverged-cluster-operator/pkg/util"
)

var (
	resourceCPURequest    = resource.MustParse("10m")
	resourceMemoryRequest = resource.MustParse("50Mi")
	netInjectLogger       = logf.Log.WithName("netresinjector")
)

func NewDeploymentHandler(cli client.Client, scheme *runtime.Scheme) operands.Operand {
	return &netResInjDeploymentHandler{
		inner: operands.NewConditionalHandler(
			operands.NewDeploymentHandler(cli, scheme, newDeployment),
			shouldDeploy,
			func(hc *hcov1.HyperConverged) client.Object {
				return NewDeploymentWithNameOnly()
			},
		),
		client: cli,
	}
}

type netResInjDeploymentHandler struct {
	inner  operands.Operand
	client client.Client
}

func (h *netResInjDeploymentHandler) Ensure(req *common.HcoRequest) *operands.EnsureResult {
	result := h.inner.Ensure(req)
	if result.Err != nil {
		return result
	}

	if !shouldDeploy(req.Instance) {
		removeNetResInjCondition(req)
		return result
	}

	dep := &appsv1.Deployment{}
	key := client.ObjectKeyFromObject(NewDeploymentWithNameOnly())
	if err := h.client.Get(req.Ctx, key, dep); err != nil {
		if !apierrors.IsNotFound(err) {
			result.Err = err
			return result
		}
		setNetResInjCondition(req, metav1.ConditionFalse, "DeploymentNotFound", "Network resources injector deployment not found")
		return result
	}

	if dep.Spec.Replicas != nil && *dep.Spec.Replicas > 0 && dep.Status.ReadyReplicas == *dep.Spec.Replicas {
		setNetResInjCondition(req, metav1.ConditionTrue, "DeploymentReady", "All replicas are ready")
	} else {
		setNetResInjCondition(req, metav1.ConditionFalse, "DeploymentNotReady",
			fmt.Sprintf("%d/%d replicas ready", dep.Status.ReadyReplicas, *dep.Spec.Replicas))
	}

	return result
}

func (h *netResInjDeploymentHandler) Reset() {
	h.inner.Reset()
}

func (h *netResInjDeploymentHandler) GetFullCr(hc *hcov1.HyperConverged) (client.Object, error) {
	if getter, ok := h.inner.(operands.CRGetter); ok {
		return getter.GetFullCr(hc)
	}
	return nil, nil
}

func setNetResInjCondition(req *common.HcoRequest, status metav1.ConditionStatus, reason, message string) {
	cond := metav1.Condition{
		Type:               hcov1.ConditionNetworkResourcesInjectorReady,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: req.Instance.Generation,
	}
	changed := meta.SetStatusCondition(&req.Instance.Status.Conditions, cond)
	if changed {
		req.StatusDirty = true
	}
}

func removeNetResInjCondition(req *common.HcoRequest) {
	changed := meta.RemoveStatusCondition(&req.Instance.Status.Conditions, hcov1.ConditionNetworkResourcesInjectorReady)
	if changed {
		req.StatusDirty = true
	}
}

func NewDeploymentWithNameOnly() *appsv1.Deployment {
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      deploymentName,
			Namespace: hcoutil.GetOperatorNamespaceFromEnv(),
			Labels:    operands.GetLabels(hcoutil.AppComponentNetResInjector),
		},
	}
}

func newDeployment(hc *hcov1.HyperConverged) *appsv1.Deployment {
	image := os.Getenv(hcoutil.NetworkResourcesInjectorImageEnvV)

	cipherNames, minTLSVersion := tlssecprofile.GetCipherSuitesAndMinTLSVersion(hc.Spec.Security.TLSSecurityProfile)
	ianaCiphers := crypto.OpenSSLToIANACipherSuites(cipherNames)

	var replicas int32
	if nodeinfo.IsInfrastructureHighlyAvailable() {
		replicas = int32(2)
	} else {
		replicas = int32(1)
	}

	selectorLabels := map[string]string{
		hcoutil.AppLabel:          hcoutil.HyperConvergedName,
		hcoutil.AppLabelComponent: string(hcoutil.AppComponentNetResInjector),
	}

	podLabels := operands.GetLabels(hcoutil.AppComponentNetResInjector)

	// Configure affinity to prefer control plane nodes
	// Use PreferredDuringScheduling to support HyperShift (worker-only) and SNO clusters
	affinity := &corev1.Affinity{
		NodeAffinity: &corev1.NodeAffinity{
			PreferredDuringSchedulingIgnoredDuringExecution: []corev1.PreferredSchedulingTerm{
				// Prefer standard Kubernetes control-plane nodes
				{
					Preference: corev1.NodeSelectorTerm{
						MatchExpressions: []corev1.NodeSelectorRequirement{
							{
								Key:      nodeinfo.LabelNodeRoleControlPlane,
								Operator: corev1.NodeSelectorOpExists,
							},
						},
					},
					Weight: 100,
				},
				// Prefer KubeVirt control-plane nodes (HyperShift)
				{
					Preference: corev1.NodeSelectorTerm{
						MatchExpressions: []corev1.NodeSelectorRequirement{
							{
								Key:      nodeinfo.LabelNodeRoleKubevirtControlPlane,
								Operator: corev1.NodeSelectorOpExists,
							},
						},
					},
					Weight: 100,
				},
				// Avoid worker-only nodes when control plane nodes are available
				{
					Preference: corev1.NodeSelectorTerm{
						MatchExpressions: []corev1.NodeSelectorRequirement{
							{
								Key:      nodeinfo.LabelNodeRoleWorker,
								Operator: corev1.NodeSelectorOpDoesNotExist,
							},
						},
					},
					Weight: 50,
				},
			},
		},
		PodAntiAffinity: &corev1.PodAntiAffinity{
			PreferredDuringSchedulingIgnoredDuringExecution: []corev1.WeightedPodAffinityTerm{
				{
					PodAffinityTerm: corev1.PodAffinityTerm{
						LabelSelector: &metav1.LabelSelector{
							MatchExpressions: []metav1.LabelSelectorRequirement{
								{
									Key:      hcoutil.AppLabelComponent,
									Operator: metav1.LabelSelectorOpIn,
									Values:   []string{string(hcoutil.AppComponentNetResInjector)},
								},
							},
						},
						TopologyKey: corev1.LabelHostname,
					},
					Weight: 1,
				},
			},
		},
	}

	dep := NewDeploymentWithNameOnly()
	dep.Spec = appsv1.DeploymentSpec{
		Replicas: &replicas,
		Selector: &metav1.LabelSelector{
			MatchLabels: selectorLabels,
		},
		Template: corev1.PodTemplateSpec{
			ObjectMeta: metav1.ObjectMeta{
				Labels: podLabels,
				Annotations: map[string]string{
					"openshift.io/required-scc": "restricted-v2",
				},
			},
			Spec: corev1.PodSpec{
				ServiceAccountName: serviceAccountName,
				PriorityClassName:  "system-cluster-critical",
				Affinity:           affinity,
				NodeSelector: map[string]string{
					"kubernetes.io/os": "linux",
				},
				Tolerations: []corev1.Toleration{
					{
						Key:      "CriticalAddonsOnly",
						Operator: corev1.TolerationOpExists,
					},
					{
						Effect:   corev1.TaintEffectNoSchedule,
						Key:      nodeinfo.LabelNodeRoleControlPlane,
						Operator: corev1.TolerationOpExists,
					},
				},
				SecurityContext: &corev1.PodSecurityContext{
					RunAsNonRoot: new(true),
				},
				Containers: []corev1.Container{
					{
						Name:    "webhook-server",
						Image:   image,
						Command: []string{"webhook"},
						Args:    tlsArgs(minTLSVersion, ianaCiphers),
						Env: []corev1.EnvVar{
							{
								Name: "NAMESPACE",
								ValueFrom: &corev1.EnvVarSource{
									FieldRef: &corev1.ObjectFieldSelector{
										APIVersion: "v1",
										FieldPath:  "metadata.namespace",
									},
								},
							},
						},
						ImagePullPolicy: corev1.PullIfNotPresent,
						Resources: corev1.ResourceRequirements{
							Requests: corev1.ResourceList{
								corev1.ResourceCPU:    resourceCPURequest,
								corev1.ResourceMemory: resourceMemoryRequest,
							},
						},
						SecurityContext: &corev1.SecurityContext{
							AllowPrivilegeEscalation: new(false),
							ReadOnlyRootFilesystem:   new(true),
							RunAsNonRoot:             new(true),
							Capabilities: &corev1.Capabilities{
								Drop: []corev1.Capability{"ALL"},
							},
							SeccompProfile: &corev1.SeccompProfile{
								Type: corev1.SeccompProfileTypeRuntimeDefault,
							},
						},
						TerminationMessagePath:   corev1.TerminationMessagePathDefault,
						TerminationMessagePolicy: corev1.TerminationMessageFallbackToLogsOnError,
						VolumeMounts: []corev1.VolumeMount{
							{
								Name:      "tls",
								MountPath: tlsMountPath,
								ReadOnly:  true,
							},
						},
					},
				},
				Volumes: []corev1.Volume{
					{
						Name: "tls",
						VolumeSource: corev1.VolumeSource{
							Secret: &corev1.SecretVolumeSource{
								SecretName: tlsSecretName,
							},
						},
					},
				},
			},
		},
	}

	return dep
}

func tlsArgs(minTLSVersion openshiftconfigv1.TLSProtocolVersion, ianaCiphers []string) []string {
	args := []string{
		"-bind-address=0.0.0.0",
		"-port=6443",
		"-tls-private-key-file=" + tlsMountPath + "/tls.key",
		"-tls-cert-file=" + tlsMountPath + "/tls.crt",
		"-insecure=true",
		"-logtostderr=true",
		"-alsologtostderr=true",
	}

	if minTLSVersion != "" {
		// net inject rejects version < 1.2
		tlsVersion := max(minTLSVersion, openshiftconfigv1.VersionTLS12)
		if tlsVersion != minTLSVersion {
			netInjectLogger.Info("clamping minimum TLS version to VersionTLS12; the injector binary rejects lower versions",
				"requested", minTLSVersion)
		}
		args = append(args, "-tls-min-version="+string(tlsVersion))
	}

	if minTLSVersion < openshiftconfigv1.VersionTLS13 && len(ianaCiphers) > 0 {
		ciphers := filterSafeTLSCiphers(ianaCiphers)
		args = append(args, "-tls-cipher-suites="+strings.Join(ciphers, ","))
	}

	return args
}

func filterSafeTLSCiphers(origCiphers []string) []string {
	safeCiphers := make([]string, 0, len(origCiphers))
	var dropped []string

	for _, cipher := range origCiphers {
		if insecureCipherSuites.Has(cipher) {
			dropped = append(dropped, cipher)
		} else {
			safeCiphers = append(safeCiphers, cipher)
		}
	}

	if len(dropped) > 0 {
		netInjectLogger.Info("dropping insecure cipher suites; the injector binary rejects them",
			"dropped", dropped)
	}

	return safeCiphers
}

var insecureCipherSuites = func() sets.Set[string] {
	insecure := sets.New[string]()
	for _, suite := range tls.InsecureCipherSuites() {
		insecure.Insert(suite.Name)
	}

	return insecure
}()
