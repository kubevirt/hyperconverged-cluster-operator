package netresinjector

import (
	"crypto/tls"
	"os"
	"path"
	"strconv"
	"strings"

	openshiftconfigv1 "github.com/openshift/api/config/v1"
	"github.com/openshift/library-go/pkg/crypto"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/apimachinery/pkg/util/sets"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	hcov1 "github.com/kubevirt/hyperconverged-cluster-operator/api/v1"
	"github.com/kubevirt/hyperconverged-cluster-operator/controllers/operands"
	"github.com/kubevirt/hyperconverged-cluster-operator/pkg/nodeinfo"
	"github.com/kubevirt/hyperconverged-cluster-operator/pkg/tlssecprofile"
	hcoutil "github.com/kubevirt/hyperconverged-cluster-operator/pkg/util"
)

var (
	resourceCPURequest    = resource.MustParse("10m")
	resourceMemoryRequest = resource.MustParse("50Mi")
	logger                = logf.Log.WithName("netresinjector")
)

func NewDeploymentHandler(cli client.Client, scheme *runtime.Scheme) operands.Operand {
	return operands.NewConditionalHandler(
		operands.NewDeploymentHandler(cli, scheme, newDeployment, hcov1.ConditionNetworkResourcesInjectorReady),
		shouldDeploy,
		func(hc *hcov1.HyperConverged) client.Object {
			return NewDeploymentWithNameOnly()
		},
	)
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

	ianaCiphers, minTLSVersion := secureTLSArgs(hc.Spec.Security.TLSSecurityProfile)
	groupPreferences := tlssecprofile.GetGroupsInStringFormat(hc.Spec.Security.TLSSecurityProfile)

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
						Args:    cmdArgs(minTLSVersion, ianaCiphers, groupPreferences),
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
						LivenessProbe: &corev1.Probe{
							ProbeHandler: corev1.ProbeHandler{
								HTTPGet: &corev1.HTTPGetAction{
									Path:   "/healthz",
									Port:   intstr.FromInt32(healthCheckPort),
									Scheme: corev1.URISchemeHTTP,
								},
							},
							InitialDelaySeconds: 15,
							TimeoutSeconds:      1,
							PeriodSeconds:       20,
							SuccessThreshold:    1,
							FailureThreshold:    3,
						},
						ReadinessProbe: &corev1.Probe{
							ProbeHandler: corev1.ProbeHandler{
								TCPSocket: &corev1.TCPSocketAction{
									Port: intstr.FromInt32(serverPort),
								},
							},
							InitialDelaySeconds: 5,
							TimeoutSeconds:      1,
							PeriodSeconds:       10,
							SuccessThreshold:    1,
							FailureThreshold:    3,
						},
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
								SecretName:  tlsSecretName,
								DefaultMode: new(int32(420)),
							},
						},
					},
				},
			},
		},
	}

	return dep
}

// insecureCipherSuites is the set of IANA cipher suite names that Go
// classifies as insecure (e.g. CBC-SHA256 and 3DES suites, part of the Old
// TLS profile).
var insecureCipherSuites = func() sets.Set[string] {
	insecure := sets.New[string]()
	for _, suite := range tls.InsecureCipherSuites() {
		insecure.Insert(suite.Name)
	}
	return insecure
}()

// secureTLSArgs adapts the effective TLS security profile to what the
// virt-network-resources-injector binary accepts: it fatally rejects cipher
// suites Go classifies as insecure and minimum TLS versions below 1.2 at
// startup [1]. Nothing is lost: the only client of this webhook is the
// kube-apiserver, which negotiates TLS 1.2+ with secure suites only.
//
// [1] https://github.com/openshift/sriov-dp-admission-controller/blob/main/pkg/webhook/tlsconfig.go
func secureTLSArgs(profile *openshiftconfigv1.TLSSecurityProfile) (ianaCiphers []string, minTLSVersion openshiftconfigv1.TLSProtocolVersion) {
	cipherNames, minTLSVersion := tlssecprofile.GetCipherSuitesAndMinTLSVersion(profile)
	// An empty version means "let the binary default" (TLS 1.2); only raise
	// actual sub-1.2 values.
	if minTLSVersion != "" && minTLSVersion < openshiftconfigv1.VersionTLS12 {
		logger.Info("clamping minimum TLS version to VersionTLS12; the injector binary rejects lower versions",
			"requested", minTLSVersion)
		minTLSVersion = openshiftconfigv1.VersionTLS12
	}

	ianaCiphers = make([]string, 0, len(cipherNames))
	var dropped []string
	for _, cipher := range crypto.OpenSSLToIANACipherSuites(cipherNames) {
		if insecureCipherSuites.Has(cipher) {
			dropped = append(dropped, cipher)
		} else {
			ianaCiphers = append(ianaCiphers, cipher)
		}
	}
	if len(dropped) > 0 {
		logger.Info("dropping insecure cipher suites; the injector binary rejects them",
			"dropped", dropped)
	}

	return ianaCiphers, minTLSVersion
}

func cmdArgs(minTLSVersion openshiftconfigv1.TLSProtocolVersion, ianaCiphers []string, groupPreferences string) []string {
	args := []string{
		"-bind-address=0.0.0.0",
		"-port=" + strconv.Itoa(serverPort),
		"-tls-private-key-file=" + path.Join(tlsMountPath, "tls.key"),
		"-tls-cert-file=" + path.Join(tlsMountPath, "tls.crt"),
		"-insecure=true",
		"-logtostderr=true",
		"-alsologtostderr=true",
	}

	if minTLSVersion != "" {
		args = append(args, "-tls-min-version="+string(minTLSVersion))
	}
	if minTLSVersion < openshiftconfigv1.VersionTLS13 && len(ianaCiphers) > 0 {
		args = append(args, "-tls-cipher-suites="+strings.Join(ianaCiphers, ","))
	}

	if groupPreferences != "" {
		args = append(args, "-tls-curve-preferences="+groupPreferences)
	}

	return args
}
