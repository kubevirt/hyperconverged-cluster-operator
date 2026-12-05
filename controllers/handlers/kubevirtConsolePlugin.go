package handlers

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	_ "embed"
	"errors"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"text/template"

	openshiftconfigv1 "github.com/openshift/api/config/v1"
	consolev1 "github.com/openshift/api/console/v1"
	operatorv1 "github.com/openshift/api/operator/v1"
	"golang.org/x/exp/constraints"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	"sigs.k8s.io/controller-runtime/pkg/client"

	hcov1 "github.com/kubevirt/hyperconverged-cluster-operator/api/v1"
	"github.com/kubevirt/hyperconverged-cluster-operator/controllers/common"
	"github.com/kubevirt/hyperconverged-cluster-operator/controllers/handlers/cloudidentity"
	"github.com/kubevirt/hyperconverged-cluster-operator/controllers/operands"
	identity "github.com/kubevirt/hyperconverged-cluster-operator/pkg/cloudidentity"
	"github.com/kubevirt/hyperconverged-cluster-operator/pkg/components"
	"github.com/kubevirt/hyperconverged-cluster-operator/pkg/ipstacktype"
	"github.com/kubevirt/hyperconverged-cluster-operator/pkg/networkpolicy"
	"github.com/kubevirt/hyperconverged-cluster-operator/pkg/nodeinfo"
	"github.com/kubevirt/hyperconverged-cluster-operator/pkg/ownresources"
	"github.com/kubevirt/hyperconverged-cluster-operator/pkg/tlssecprofile"
	hcoutil "github.com/kubevirt/hyperconverged-cluster-operator/pkg/util"
)

const (
	kvUIPluginName            = "kubevirt-plugin"
	kvUIPluginDeploymentName  = string(hcoutil.AppComponentUIPlugin)
	kvUIProxyDeploymentName   = string(hcoutil.AppComponentUIProxy)
	kvUIPluginSvcName         = kvUIPluginDeploymentName + "-service"
	kvUIProxySvcName          = kvUIProxyDeploymentName + "-service"
	kvUIPluginServingCertName = "plugin-serving-cert"
	kvUIProxyServingCertName  = "console-proxy-serving-cert"
	kvUIPluginServingCertPath = "/var/serving-cert"
	kvUIProxyServingCertPath  = "/app/cert"
	nginxConfigMapName        = "nginx-conf"
	nginxConfigFileName       = "nginx.conf"
	nginxConfigFilePath       = "/etc/nginx/" + nginxConfigFileName
	kvUIUserSettingsCMName    = "kubevirt-user-settings"
	kvUIFeaturesCMName        = "kubevirt-ui-features"
	kvUIConfigReaderRoleName  = "kubevirt-ui-config-reader"
	kvUIConfigReaderRBName    = "kubevirt-ui-config-reader-rolebinding"
	kvUICMHashLabelName       = "hco.kubevirt.io/ui-nginx-hash"

	mtvAdvisorProxyAlias = "mtv-advisor"

	mtvAdvisorServiceName = "mtv-advisor-service"
	mtvAdvisorNamespace   = "open-cluster-management"
	// HTTPS port. ConsolePlugin service proxies must target a Service that
	// terminates TLS, and the advisor's plain HTTP port cannot be used.
	mtvAdvisorPort = int32(8443)
)

const ( // managed data fields
	cloudIdentityProviderKey = "cloudIdentityProvider"
	ipStackTypeKey           = "ipStackType"
	hcoVersionKey            = "hcoVersion"
)

// **** Kubevirt UI Plugin Deployment Handler ****
func NewKvUIPluginDeploymentHandler(cli client.Client, Scheme *runtime.Scheme) operands.Operand {
	return operands.NewDeploymentHandler(cli, Scheme, NewKvUIPluginDeployment, hcov1.ConditionKubevirtConsolePluginReady)
}

// **** Kubevirt UI apiserver proxy Deployment Handler ****
func NewKvUIProxyDeploymentHandler(cli client.Client, Scheme *runtime.Scheme) operands.Operand {
	return operands.NewDeploymentHandler(cli, Scheme, NewKvUIProxyDeployment, hcov1.ConditionKubevirtApiserverProxyReady)
}

// **** Kubevirt UI Plugin ServiceAccount Handler ****
func NewKvUIPluginSAHandler(cli client.Client, Scheme *runtime.Scheme) operands.Operand {
	return operands.NewServiceAccountHandler(cli, Scheme, NewKvUIPluginSA)
}

// **** Kubevirt UI Proxy ServiceAccount Handler ****
func NewKvUIProxySAHandler(cli client.Client, Scheme *runtime.Scheme) operands.Operand {
	return operands.NewServiceAccountHandler(cli, Scheme, NewKvUIProxySA)
}

func NewKvUIPluginSA() *corev1.ServiceAccount {
	return &corev1.ServiceAccount{
		ObjectMeta: metav1.ObjectMeta{
			Name:      kvUIPluginDeploymentName,
			Namespace: hcoutil.GetOperatorNamespaceFromEnv(),
			Labels:    operands.GetLabels(hcoutil.AppComponentUIPlugin),
		},
	}
}

func NewKvUIProxySA() *corev1.ServiceAccount {
	return &corev1.ServiceAccount{
		ObjectMeta: metav1.ObjectMeta{
			Name:      kvUIProxyDeploymentName,
			Namespace: hcoutil.GetOperatorNamespaceFromEnv(),
			Labels:    operands.GetLabels(hcoutil.AppComponentUIProxy),
		},
	}
}

// **** nginx config map Handler ****
func NewKvUINginxCMHandler(Client client.Client, Scheme *runtime.Scheme) operands.Operand {
	return operands.NewDynamicCmHandler(Client, Scheme, NewKVUINginxCM)
}

// **** UI user settings config map Handler ****
func NewKvUIUserSettingsCMHandler(cli client.Client, Scheme *runtime.Scheme) operands.Operand {
	return operands.NewEditableCmHandler(cli, Scheme, NewKvUIUserSettingsCM())
}

// **** UI features config map Handler ****
func NewKvUIFeaturesCMHandler(cli client.Client, Scheme *runtime.Scheme) operands.Operand {
	return operands.NewDynamicEditableCmHandler(cli, Scheme, func(hc *hcov1.HyperConverged) (*corev1.ConfigMap, error) {
		cm := NewKvUIFeaturesCM()
		if cloudidentity.Enabled(hc) {
			cm.Data[cloudIdentityProviderKey] = identity.AWS
		}
		return cm, nil
	}, ipStackTypeKey, hcoVersionKey, cloudIdentityProviderKey)
}

// **** Kubevirt UI Console Plugin Custom Resource Handler ****
func NewKvUIPluginCRHandler(Client client.Client, Scheme *runtime.Scheme) operands.Operand {
	return newConsolePluginHandler(Client, Scheme, NewKVConsolePlugin())
}

func NewKvUIPluginDeployment(hc *hcov1.HyperConverged) *appsv1.Deployment {
	// The env var was validated prior to handler creation
	kvUIPluginImage, _ := os.LookupEnv(hcoutil.KVUIPluginImageEnvV)
	deployment := getKvUIDeployment(hc, kvUIPluginDeploymentName, kvUIPluginImage,
		kvUIPluginServingCertName, kvUIPluginServingCertPath, hcoutil.UIPluginServerPort, hcoutil.AppComponentUIPlugin)

	hash := ngHash.getCMHash(hc)
	deployment.Labels[kvUICMHashLabelName] = hash
	deployment.Spec.Template.Labels[kvUICMHashLabelName] = hash

	// The nginx entrypoint, the /usr/libexec/s2i/run script, calls the generate_container_user that writes to the root
	// file system. We can't set the ReadOnlyRootFilesystem field for this container.
	// TODO: remove this when the image is fixed.
	deployment.Spec.Template.Spec.Containers[0].SecurityContext.ReadOnlyRootFilesystem = nil

	nginxVolumeMount := corev1.VolumeMount{
		Name:      nginxConfigMapName,
		MountPath: nginxConfigFilePath,
		SubPath:   nginxConfigFileName,
		ReadOnly:  true,
	}

	deployment.Spec.Template.Spec.Containers[0].VolumeMounts = append(
		deployment.Spec.Template.Spec.Containers[0].VolumeMounts,
		nginxVolumeMount,
	)

	nginxVolume := corev1.Volume{
		Name: nginxConfigMapName,
		VolumeSource: corev1.VolumeSource{
			ConfigMap: &corev1.ConfigMapVolumeSource{
				LocalObjectReference: corev1.LocalObjectReference{
					Name: nginxConfigMapName,
				},
				DefaultMode: new(int32(420)),
				Items: []corev1.KeyToPath{
					{
						Key:  ngHash.getCMKeyName(hc),
						Path: nginxConfigFileName,
					},
				},
				Optional: new(false),
			},
		},
	}

	deployment.Spec.Template.Spec.Volumes = append(deployment.Spec.Template.Spec.Volumes, nginxVolume)

	return deployment
}

func NewKvUIProxyDeployment(hc *hcov1.HyperConverged) *appsv1.Deployment {
	// The env var was validated prior to handler creation
	kvUIProxyImage, _ := os.LookupEnv(hcoutil.KVUIProxyImageEnvV)
	deployment := getKvUIDeployment(hc, kvUIProxyDeploymentName, kvUIProxyImage, kvUIProxyServingCertName,
		kvUIProxyServingCertPath, hcoutil.UIProxyServerPort, hcoutil.AppComponentUIProxy)

	ciphers, minTLSVersion := tlssecprofile.GetCipherSuitesAndMinTLSVersionInGolangFormat(hc.Spec.Security.TLSSecurityProfile)

	var args []string
	if minTLSVersion < tls.VersionTLS13 && len(ciphers) > 0 {
		cipherSuiteStr := numericListToCommaString(ciphers)
		arg := fmt.Sprintf("--tls-cipher-suites=%s", cipherSuiteStr)
		args = append(args, arg)
	}

	arg := fmt.Sprintf("--tls-min-version=%d", minTLSVersion)
	args = append(args, arg)

	if tlsCurves := tlssecprofile.GetGroupsInStringFormat(hc.Spec.Security.TLSSecurityProfile); tlsCurves != "" {
		arg = fmt.Sprintf("--tls-curve-ids=%s", tlsCurves)
		args = append(args, arg)
	}

	deployment.Spec.Template.Spec.Containers[0].Args = append(deployment.Spec.Template.Spec.Containers[0].Args, args...)

	return deployment
}

func getKvUIDeployment(hc *hcov1.HyperConverged, deploymentName string, image string,
	servingCertName string, servingCertPath string, port int32, componentName hcoutil.AppComponent) *appsv1.Deployment {
	labels := operands.GetLabels(componentName)
	infrastructureHighlyAvailable := nodeinfo.IsInfrastructureHighlyAvailable()
	var replicas int32
	if infrastructureHighlyAvailable {
		replicas = int32(2)
	} else {
		replicas = int32(1)
	}

	affinity := operands.GetPodAntiAffinity(labels[hcoutil.AppLabelComponent], infrastructureHighlyAvailable)

	deployment := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      deploymentName,
			Labels:    labels,
			Namespace: hcoutil.GetOperatorNamespaceFromEnv(),
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: new(replicas),
			Selector: &metav1.LabelSelector{
				MatchLabels: maps.Clone(labels),
			},
			Strategy: appsv1.DeploymentStrategy{
				Type: appsv1.RollingUpdateDeploymentStrategyType,
			},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: labels,
					Annotations: map[string]string{
						"openshift.io/required-scc": "restricted-v2",
					},
				},
				Spec: corev1.PodSpec{
					ServiceAccountName: deploymentName,
					SecurityContext:    components.GetStdPodSecurityContext(),
					Containers: []corev1.Container{
						{
							Name:            deploymentName,
							Image:           image,
							ImagePullPolicy: corev1.PullIfNotPresent,
							Resources: corev1.ResourceRequirements{
								Requests: map[corev1.ResourceName]resource.Quantity{
									corev1.ResourceCPU:    resource.MustParse("10m"),
									corev1.ResourceMemory: resource.MustParse("100Mi"),
								},
							},
							Ports: []corev1.ContainerPort{{
								ContainerPort: port,
								Protocol:      corev1.ProtocolTCP,
							}},
							SecurityContext:          components.GetStdContainerSecurityContext(),
							TerminationMessagePath:   corev1.TerminationMessagePathDefault,
							TerminationMessagePolicy: corev1.TerminationMessageFallbackToLogsOnError,
							VolumeMounts: []corev1.VolumeMount{
								{
									Name:      servingCertName,
									MountPath: servingCertPath,
									ReadOnly:  true,
								},
							},
						},
					},
					PriorityClassName: kvPriorityClass,
					Volumes: []corev1.Volume{
						{
							Name: servingCertName,
							VolumeSource: corev1.VolumeSource{
								Secret: &corev1.SecretVolumeSource{
									SecretName:  servingCertName,
									DefaultMode: new(int32(420)),
								},
							},
						},
					},
				},
			},
		},
	}

	if np := hc.Spec.Deployment.NodePlacements; np != nil && np.Infra != nil {
		if np.Infra.NodeSelector != nil {
			deployment.Spec.Template.Spec.NodeSelector = maps.Clone(np.Infra.NodeSelector)
		} else {
			deployment.Spec.Template.Spec.NodeSelector = nil
		}

		if np.Infra.Affinity != nil {
			deployment.Spec.Template.Spec.Affinity = np.Infra.Affinity.DeepCopy()
		} else {
			deployment.Spec.Template.Spec.Affinity = affinity
		}

		deployment.Spec.Template.Spec.Tolerations = slices.Clone(np.Infra.Tolerations)
	} else {
		deployment.Spec.Template.Spec.NodeSelector = nil
		deployment.Spec.Template.Spec.Affinity = affinity
		deployment.Spec.Template.Spec.Tolerations = nil
	}
	return deployment
}

func NewKvUIPluginSvc() *corev1.Service {
	servicePorts := []corev1.ServicePort{
		{
			Port:       hcoutil.UIPluginServerPort,
			Name:       kvUIPluginDeploymentName + "-port",
			Protocol:   corev1.ProtocolTCP,
			TargetPort: intstr.IntOrString{Type: intstr.Int, IntVal: hcoutil.UIPluginServerPort},
		},
	}

	spec := corev1.ServiceSpec{
		Ports:    servicePorts,
		Selector: map[string]string{hcoutil.AppLabelComponent: string(hcoutil.AppComponentUIPlugin)},
	}

	return &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:   kvUIPluginSvcName,
			Labels: operands.GetLabels(hcoutil.AppComponentUIPlugin),
			Annotations: map[string]string{
				"service.beta.openshift.io/serving-cert-secret-name": kvUIPluginServingCertName,
			},
			Namespace: hcoutil.GetOperatorNamespaceFromEnv(),
		},
		Spec: spec,
	}
}

func NewKvUIProxySvc() *corev1.Service {
	servicePorts := []corev1.ServicePort{
		{
			Port:       hcoutil.UIProxyServerPort,
			Name:       kvUIProxyDeploymentName + "-port",
			Protocol:   corev1.ProtocolTCP,
			TargetPort: intstr.IntOrString{Type: intstr.Int, IntVal: hcoutil.UIProxyServerPort},
		},
	}

	spec := corev1.ServiceSpec{
		Ports:    servicePorts,
		Selector: map[string]string{hcoutil.AppLabelComponent: string(hcoutil.AppComponentUIProxy)},
	}

	return &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:   kvUIProxySvcName,
			Labels: operands.GetLabels(hcoutil.AppComponentUIProxy),
			Annotations: map[string]string{
				"service.beta.openshift.io/serving-cert-secret-name": kvUIProxyServingCertName,
			},
			Namespace: hcoutil.GetOperatorNamespaceFromEnv(),
		},
		Spec: spec,
	}
}

//go:embed templates/nginx.conf.tmpl
var nginxConfTemplate string

var nginxConfTmpl = template.Must(template.New("nginx.conf").Parse(nginxConfTemplate))

func nginxSSLProtocolsFromMinTLS(minTLS openshiftconfigv1.TLSProtocolVersion) string {
	switch minTLS {
	case openshiftconfigv1.VersionTLS10:
		return "TLSv1 TLSv1.1 TLSv1.2 TLSv1.3"
	case openshiftconfigv1.VersionTLS11:
		return "TLSv1.1 TLSv1.2 TLSv1.3"
	case openshiftconfigv1.VersionTLS12:
		return "TLSv1.2 TLSv1.3"
	case openshiftconfigv1.VersionTLS13:
		return "TLSv1.3"
	default:
		return "TLSv1.2 TLSv1.3"
	}
}

type nginxConfTemplateData struct {
	Port         int32
	SSLProtocols string
	SSLCiphers   string
	SSLECDHCurve string
}

func getNginxConfTemplateData(hc *hcov1.HyperConverged) nginxConfTemplateData {
	ciphers, minTLS := tlssecprofile.GetCipherSuitesAndMinTLSVersion(hc.Spec.Security.TLSSecurityProfile)
	data := nginxConfTemplateData{
		Port:         hcoutil.UIPluginServerPort,
		SSLProtocols: nginxSSLProtocolsFromMinTLS(minTLS),
	}

	if minTLS < openshiftconfigv1.VersionTLS13 {
		data.SSLCiphers = strings.Join(ciphers, ":")
	}

	if groups := tlssecprofile.GetFIPSCompliantGroups(hc.Spec.Security.TLSSecurityProfile); len(groups) > 0 {
		groupStrs := make([]string, len(groups))
		for i, g := range groups {
			groupStrs[i] = string(g)
		}
		data.SSLECDHCurve = strings.Join(groupStrs, ":")
	}

	return data
}

func getNginxConfig(hc *hcov1.HyperConverged) (string, error) {
	data := getNginxConfTemplateData(hc)

	var out bytes.Buffer
	if err := nginxConfTmpl.Execute(&out, data); err != nil {
		return "", fmt.Errorf("failed rendering embedded nginx.conf template: %w", err)
	}

	return out.String(), nil
}

type nginxConfigHash struct {
	sync.Mutex
	hash      string
	cmKeyName string
}

var ngHash = &nginxConfigHash{}

func (h *nginxConfigHash) reset() {
	h.Lock()
	defer h.Unlock()

	h.cmKeyName = ""
	h.hash = ""
}

func (h *nginxConfigHash) getCMHash(hc *hcov1.HyperConverged) string {
	h.Lock()
	defer h.Unlock()

	if h.hash != "" {
		return h.hash
	}

	h.updateHash(hc)

	return h.hash
}

func (h *nginxConfigHash) updateHash(hc *hcov1.HyperConverged) {
	nginxConf, err := getNginxConfig(hc)
	if err != nil {
		nginxConf = fmt.Sprintf("%+v", getNginxConfTemplateData(hc))
	}

	h.hash = fmt.Sprintf("%x", sha256.Sum224([]byte(nginxConf)))
	h.cmKeyName = "nginx.conf." + h.hash
}

func (h *nginxConfigHash) getCMKeyName(hc *hcov1.HyperConverged) string {
	h.Lock()
	defer h.Unlock()

	if h.cmKeyName != "" {
		return h.cmKeyName
	}

	h.updateHash(hc)

	return h.cmKeyName
}

func NewKVUINginxCM(hc *hcov1.HyperConverged) (*corev1.ConfigMap, error) {
	nginxConf, err := getNginxConfig(hc)
	if err != nil {
		return nil, err
	}

	return &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      nginxConfigMapName,
			Labels:    operands.GetLabels(hcoutil.AppComponentUIPlugin),
			Namespace: hcoutil.GetOperatorNamespaceFromEnv(),
		},
		Data: map[string]string{
			ngHash.getCMKeyName(hc): nginxConf,
		},
	}, nil
}

func NewKvUIUserSettingsCM() *corev1.ConfigMap {
	return &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      kvUIUserSettingsCMName,
			Labels:    operands.GetLabels(hcoutil.AppComponentUIConfig),
			Namespace: hcoutil.GetOperatorNamespaceFromEnv(),
		},
		Data: map[string]string{},
	}
}

var UIFeaturesConfig = map[string]string{
	"automaticSubscriptionActivationKey":  "",
	"automaticSubscriptionOrganizationId": "",
	"disabledGuestSystemLogsAccess":       "false",
	"kubevirtApiserverProxy":              "true",
	"loadBalancerEnabled":                 "true",
	"nodePortAddress":                     "",
	"nodePortEnabled":                     "false",
	hcoVersionKey:                         ownresources.Version(),
}

func NewKvUIFeaturesCM() *corev1.ConfigMap {
	data := maps.Clone(UIFeaturesConfig)
	data[cloudIdentityProviderKey] = ""
	data[ipStackTypeKey] = ipstacktype.Get()
	return &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      kvUIFeaturesCMName,
			Labels:    operands.GetLabels(hcoutil.AppComponentUIConfig),
			Namespace: hcoutil.GetOperatorNamespaceFromEnv(),
		},
		Data: data,
	}
}

func NewKVConsolePlugin() *consolev1.ConsolePlugin {
	namespace := hcoutil.GetOperatorNamespaceFromEnv()

	return &consolev1.ConsolePlugin{
		ObjectMeta: metav1.ObjectMeta{
			Name:   kvUIPluginName,
			Labels: operands.GetLabels(hcoutil.AppComponentUIPlugin),
		},
		Spec: consolev1.ConsolePluginSpec{
			DisplayName: "Kubevirt Console Plugin",
			Backend: consolev1.ConsolePluginBackend{
				Type: consolev1.Service,
				Service: &consolev1.ConsolePluginService{
					Name:      kvUIPluginSvcName,
					Namespace: namespace,
					Port:      hcoutil.UIPluginServerPort,
					BasePath:  "/",
				},
			},
			Proxy: []consolev1.ConsolePluginProxy{
				{
					Alias:         kvUIProxyDeploymentName,
					Authorization: consolev1.UserToken,
					Endpoint: consolev1.ConsolePluginProxyEndpoint{
						Type: consolev1.ProxyTypeService,
						Service: &consolev1.ConsolePluginProxyServiceConfig{
							Name:      kvUIProxySvcName,
							Namespace: namespace,
							Port:      hcoutil.UIProxyServerPort,
						},
					},
				},
				{
					Alias:         mtvAdvisorProxyAlias,
					Authorization: consolev1.UserToken,
					Endpoint: consolev1.ConsolePluginProxyEndpoint{
						Type: consolev1.ProxyTypeService,
						Service: &consolev1.ConsolePluginProxyServiceConfig{
							Name:      mtvAdvisorServiceName,
							Namespace: mtvAdvisorNamespace,
							Port:      mtvAdvisorPort,
						},
					},
				},
			},
		},
	}
}

func newConsolePluginHandler(Client client.Client, Scheme *runtime.Scheme, required *consolev1.ConsolePlugin) *operands.GenericOperand {
	return operands.NewGenericOperand(Client, Scheme, "ConsolePlugin", &consolePluginHooks{required: required}, false)
}

// NewKvUIConfigReaderRoleHandler returns UI configuration (user settings and features) ConfigMap Role Handler
func NewKvUIConfigReaderRoleHandler(Client client.Client, Scheme *runtime.Scheme) operands.Operand {
	return operands.NewRoleHandler(Client, Scheme, NewKvUIConfigCMReaderRole())
}

// NewKvUIConfigReaderRoleBindingHandler returns UI configuration (user settings and features) ConfigMap RoleBinding Handler
func NewKvUIConfigReaderRoleBindingHandler(Client client.Client, Scheme *runtime.Scheme) operands.Operand {
	return operands.NewRoleBindingHandler(Client, Scheme, NewKvUIConfigCMReaderRoleBinding())
}

func NewKvUIConfigCMReaderRole() *rbacv1.Role {
	return &rbacv1.Role{
		ObjectMeta: metav1.ObjectMeta{
			Name:      kvUIConfigReaderRoleName,
			Labels:    operands.GetLabels(hcoutil.AppComponentUIPlugin),
			Namespace: hcoutil.GetOperatorNamespaceFromEnv(),
		},
		Rules: []rbacv1.PolicyRule{
			{
				APIGroups:     []string{""},
				Resources:     []string{"configmaps"},
				ResourceNames: []string{kvUIUserSettingsCMName},
				Verbs:         []string{"get", "update", "patch"},
			},
			{
				APIGroups:     []string{""},
				Resources:     []string{"configmaps"},
				ResourceNames: []string{kvUIFeaturesCMName},
				Verbs:         []string{"get"},
			},
		},
	}
}

func NewKvUIConfigCMReaderRoleBinding() *rbacv1.RoleBinding {
	return &rbacv1.RoleBinding{
		ObjectMeta: metav1.ObjectMeta{
			Name:      kvUIConfigReaderRBName,
			Labels:    operands.GetLabels(hcoutil.AppComponentUIPlugin),
			Namespace: hcoutil.GetOperatorNamespaceFromEnv(),
		},
		RoleRef: rbacv1.RoleRef{
			APIGroup: "rbac.authorization.k8s.io",
			Kind:     "Role",
			Name:     kvUIConfigReaderRoleName,
		},
		Subjects: []rbacv1.Subject{
			{
				APIGroup: "rbac.authorization.k8s.io",
				Kind:     "Group",
				Name:     "system:authenticated",
			},
		},
	}
}

type consolePluginHooks struct {
	required *consolev1.ConsolePlugin
}

func (h consolePluginHooks) GetFullCr(_ *hcov1.HyperConverged) (client.Object, error) {
	return h.required.DeepCopy(), nil
}

func (h consolePluginHooks) GetEmptyCr() client.Object {
	return &consolev1.ConsolePlugin{}
}

func (h consolePluginHooks) UpdateCR(req *common.HcoRequest, Client client.Client, exists runtime.Object, _ runtime.Object) (bool, bool, error) {
	found, ok := exists.(*consolev1.ConsolePlugin)

	if !ok {
		return false, false, errors.New("can't convert to ConsolePlugin")
	}

	if !reflect.DeepEqual(h.required.Spec, found.Spec) ||
		!hcoutil.CompareLabels(h.required, found) {
		if req.HCOTriggered {
			req.Logger.Info("Updating existing ConsolePlugin to new opinionated values", "name", h.required.Name)
		} else {
			req.Logger.Info("Reconciling an externally updated ConsolePlugin to its opinionated values", "name", h.required.Name)
		}
		hcoutil.MergeLabels(&h.required.ObjectMeta, &found.ObjectMeta)
		h.required.Spec.DeepCopyInto(&found.Spec)
		err := Client.Update(req.Ctx, found)
		if err != nil {
			return false, false, err
		}
		return true, !req.HCOTriggered, nil
	}
	return false, false, nil
}

type consoleHandler struct {
	// K8s client
	Client client.Client
}

func (h consoleHandler) Ensure(req *common.HcoRequest) *operands.EnsureResult {
	// Enable console plugin for kubevirt if not already enabled
	consoleKey := client.ObjectKey{Namespace: hcoutil.UndefinedNamespace, Name: "cluster"}
	consoleObj := &operatorv1.Console{}
	err := h.Client.Get(req.Ctx, consoleKey, consoleObj)
	if err != nil {
		req.Logger.Error(err, fmt.Sprintf("Could not find resource - APIVersion: %s, Kind: %s, Name: %s",
			consoleObj.APIVersion, consoleObj.Kind, consoleObj.Name))
		return &operands.EnsureResult{
			Err: nil,
		}
	}

	if !slices.Contains(consoleObj.Spec.Plugins, kvUIPluginName) {
		req.Logger.Info("Enabling kubevirt plugin in Console")
		consoleBefore := consoleObj.DeepCopy()
		consoleObj.Spec.Plugins = append(slices.Clone(consoleObj.Spec.Plugins), kvUIPluginName)
		patch := client.MergeFromWithOptions(consoleBefore, client.MergeFromWithOptimisticLock{})
		err := h.Client.Patch(req.Ctx, consoleObj, patch)
		if err != nil {
			req.Logger.Error(err, fmt.Sprintf("Could not update resource - APIVersion: %s, Kind: %s, Name: %s",
				consoleObj.APIVersion, consoleObj.Kind, consoleObj.Name))
			return &operands.EnsureResult{
				Err: err,
			}
		}

		return &operands.EnsureResult{
			Err:         nil,
			Updated:     true,
			UpgradeDone: true,
		}
	}
	return &operands.EnsureResult{
		Err:         nil,
		Updated:     false,
		UpgradeDone: true,
	}
}

func (consoleHandler) Reset() {
	// this is the only place we can add this:
	ngHash.reset()
}

func NewConsoleHandler(Client client.Client) operands.Operand {
	h := &consoleHandler{
		Client: Client,
	}
	return h
}

func newKVConsolePluginNetworkPolicy() *networkingv1.NetworkPolicy {
	from := []networkingv1.NetworkPolicyPeer{
		{
			NamespaceSelector: &metav1.LabelSelector{
				MatchLabels: map[string]string{
					hcoutil.KubernetesMetadataName: "openshift-console",
				},
			},
			PodSelector: &metav1.LabelSelector{
				MatchLabels: map[string]string{
					"app":       "console",
					"component": "ui",
				},
			},
		},
	}

	builder := networkpolicy.NewBuilder("kubevirt-console-plugin-np",
		hcoutil.AppComponentUIPlugin,
		networkpolicy.WithPodMatchSelector(map[string]string{
			hcoutil.AppLabel:          hcoutil.HyperConvergedName,
			hcoutil.AppLabelComponent: string(hcoutil.AppComponentUIPlugin),
		}),
		networkpolicy.WithIngressToTCPPorts(from, hcoutil.UIPluginServerPort),
	)

	return builder.Build()
}

func NewKVConsolePluginNetworkPolicyHandler(cli client.Client, schm *runtime.Scheme) operands.Operand {
	np := newKVConsolePluginNetworkPolicy()

	return operands.NewNetworkPolicyHandler(cli, schm, np)
}

func newKVAPIServerProxyNetworkPolicy() *networkingv1.NetworkPolicy {

	builder := networkpolicy.NewBuilder("kubevirt-apiserver-proxy-np",
		hcoutil.AppComponentUIProxy,
		networkpolicy.WithPodMatchSelector(map[string]string{
			hcoutil.AppLabel:          hcoutil.HyperConvergedName,
			hcoutil.AppLabelComponent: string(hcoutil.AppComponentUIProxy),
		}),
		networkpolicy.WithDNSEgress(),
		networkpolicy.WithAPIServerEgress(),
		networkpolicy.WithIngressToTCPPorts(nil, hcoutil.UIProxyServerPort),
	)

	return builder.Build()
}

func NewKVAPIServerProxyNetworkPolicyHandler(cli client.Client, schm *runtime.Scheme) operands.Operand {
	np := newKVAPIServerProxyNetworkPolicy()

	return operands.NewNetworkPolicyHandler(cli, schm, np)
}

func numericListToCommaString[T constraints.Integer](values []T) string {
	s := make([]string, len(values))
	for i, value := range values {
		s[i] = strconv.Itoa(int(value))
	}
	return strings.Join(s, ",")
}
