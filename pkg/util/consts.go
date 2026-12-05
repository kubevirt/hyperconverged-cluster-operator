package util

import (
	hcov1 "github.com/kubevirt/hyperconverged-cluster-operator/api/v1"
)

// pod names
const (
	HCOOperatorName  = "hyperconverged-cluster-operator"
	HCOWebhookName   = "hyperconverged-cluster-webhook"
	CLIDownloadsName = "hyperconverged-cluster-cli-download"
)

// HCO common constants
const (
	OperatorNamespaceEnv                    = "OPERATOR_NAMESPACE"
	OperatorWebhookModeEnv                  = "WEBHOOK_MODE"
	ContainerAppName                        = "APP"
	ContainerOperatorApp                    = "OPERATOR"
	ContainerWebhookApp                     = "WEBHOOK"
	HcoKvIoVersionName                      = "HCO_KV_IO_VERSION"
	KubevirtVersionEnvV                     = "KUBEVIRT_VERSION"
	KvVirtLauncherOSVersionEnvV             = "VIRT_LAUNCHER_OS_VERSION"
	CdiVersionEnvV                          = "CDI_VERSION"
	CnaoVersionEnvV                         = "NETWORK_ADDONS_VERSION"
	SspVersionEnvV                          = "SSP_VERSION"
	HppoVersionEnvV                         = "HPPO_VERSION"
	AaqVersionEnvV                          = "AAQ_VERSION"
	MigrationOperatorVersionEnvV            = "MIGRATION_OPERATOR_VERSION"
	AutopilotVersionEnvV                    = "AUTOPILOT_VERSION"
	VMFileRestoreOperatorVersionEnvV        = "VM_FILE_RESTORE_OPERATOR_VERSION"
	InFlightOperationsVersionEnvV           = "INFLIGHT_OPERATIONS_VERSION"
	KVUIPluginImageEnvV                     = "KV_CONSOLE_PLUGIN_IMAGE"
	KVUIProxyImageEnvV                      = "KV_CONSOLE_PROXY_IMAGE"
	NetworkResourcesInjectorImageEnvV       = "NETWORK_RESOURCES_INJECTOR_IMAGE"
	VirtioWinImageEnvV                      = "VIRTIOWIN_CONTAINER"
	AIELauncherImageEnvV                    = "AIE_LAUNCHER_IMAGE"
	ObservabilityControllerImageEnvV        = "OBSERVABILITY_CONTROLLER_IMAGE"
	VirtImportControllerImageEnvV           = "VIRT_IMPORT_CONTROLLER_IMAGE"
	VirtImportFetcherImageEnvV              = "VIRT_IMPORT_FETCHER_IMAGE"
	DeployNetworkPoliciesEnvV               = "DEPLOY_NETWORK_POLICIES"
	VirtIOWinDataFileEnvV                   = "DEPLOY_VIRT_IO_WIN_DATA_FILE"
	VirtIODownloadDir                       = "virtio-win"
	HcoValidatingWebhook                    = "validate-hco.kubevirt.io"
	HcoV1Beta1ValidatingWebhook             = "validate-hco-v1beta1.kubevirt.io"
	HcoMutatingWebhookNS                    = "mutate-ns-hco.kubevirt.io"
	HyperConvergedCRDName                   = "hyperconvergeds.hco.kubevirt.io"
	PrometheusRuleCRDName                   = "prometheusrules.monitoring.coreos.com"
	ServiceMonitorCRDName                   = "servicemonitors.monitoring.coreos.com"
	DeschedulerCRDName                      = "kubedeschedulers.operator.openshift.io"
	PersesDashboardsCRDName                 = "persesdashboards.perses.dev"
	PersesDatasourcesCRDName                = "persesdatasources.perses.dev"
	HcoMutatingWebhookHyperConverged        = "mutate-hyperconverged-hco.kubevirt.io"
	HcoV1Beta1MutatingWebhookHyperConverged = "mutate-hyperconverged-hco-v1beta1.kubevirt.io"
	AppLabel                                = "app"
	UndefinedNamespace                      = ""
	OpenshiftNamespace                      = "openshift"
	CurrentAPIVersion                       = hcov1.APIVersionV1
	APIVersionGroup                         = hcov1.APIVersionGroup
	HyperConvergedKind                      = "HyperConverged"

	// Recommended labels by Kubernetes. See
	// https://kubernetes.io/docs/concepts/overview/working-with-objects/common-labels/
	AppLabelPrefix    = "app.kubernetes.io"
	AppLabelName      = AppLabelPrefix + "/name"
	AppLabelVersion   = AppLabelPrefix + "/version"
	AppLabelManagedBy = AppLabelPrefix + "/managed-by"
	AppLabelPartOf    = AppLabelPrefix + "/part-of"
	AppLabelComponent = AppLabelPrefix + "/component"
	// Operator name for managed-by label
	OperatorName = "hco-operator"
	// Value for "part-of" label
	HyperConvergedCluster    = "hyperconverged-cluster"
	OpenshiftNodeSelectorAnn = "openshift.io/node-selector"
	KubernetesMetadataName   = "kubernetes.io/metadata.name"

	// PrometheusNSLabel is the monitoring NS enable label, if the value is "true"
	PrometheusNSLabel = "openshift.io/cluster-monitoring"

	// HyperConvergedName is the name of the HyperConverged resource that will be reconciled
	HyperConvergedName                  = "kubevirt-hyperconverged"
	MetricsHost                         = "0.0.0.0"
	MetricsPort                   int32 = 8443
	MetricsPortName                     = "metrics"
	HealthProbeHost                     = "0.0.0.0"
	HealthProbePort               int32 = 6060
	ReadinessEndpointName               = "/readyz"
	LivenessEndpointName                = "/livez"
	HCOV1Beta1WebhookPath               = "/validate-hco-kubevirt-io-v1beta1-hyperconverged"
	HCOV1WebhookPath                    = "/validate-hco-kubevirt-io-v1-hyperconverged"
	HCOV1Beta1MutatingWebhookPath       = "/mutate-hco-kubevirt-io-v1beta1-hyperconverged"
	HCOV1MutatingWebhookPath            = "/mutate-hco-kubevirt-io-v1-hyperconverged"
	HCONSWebhookPath                    = "/mutate-ns-hco-kubevirt-io"
	HCOConversionWebhookPath            = "/convert"
	WebhookPort                         = 4343
	WebhookPortName                     = "webhook"

	WebhookCertName       = "apiserver.crt"
	WebhookKeyName        = "apiserver.key"
	DefaultWebhookCertDir = "/apiserver.local.config/certificates"

	OperatorMetricServiceName = HCOOperatorName + "-metrics-service"
	OperatorMetricsSecretName = HCOOperatorName + "-service-cert"
	OperatorTokenSecretName   = "hco-bearer-auth"

	WebhookMetricServiceName = HCOWebhookName + "-metrics-service"
	WebhookMetricsSecretName = WebhookMetricServiceName + "-cert"
	WebhookTokenSecretName   = "hco-webhook-bearer-auth"

	OpenShiftScrapeClassName = "tls-client-certificate-auth"

	OperatorCertName       = "metrics.crt"
	OperatorKeyName        = "metrics.key"
	DefaultOperatorCertDir = "/metrics.local.config/certificates"

	WebhookMetricsCertName       = OperatorCertName
	WebhookMetricsKeyName        = OperatorKeyName
	DefaultWebhookMetricsCertDir = DefaultOperatorCertDir

	CliDownloadsServerPort int32 = 8080
	UIPluginServerPort     int32 = 9443
	UIProxyServerPort      int32 = 8080

	APIServerCRName      = "cluster"
	DeschedulerCRName    = "cluster"
	DeschedulerNamespace = "openshift-kube-descheduler-operator"

	DataImportCronEnabledAnnotation  = "dataimportcrontemplate.kubevirt.io/enable"
	DisableOperandDeletionAnnotation = "console.openshift.io/disable-operand-delete"

	HCOAnnotationPrefix = "hco.kubevirt.io/"
	NPLabelPrefix       = "np.kubevirt.io/"

	// AllowEgressToDNSAndAPIServerLabel if this label is set, the network policy will allow egress to DNS and API server
	AllowEgressToDNSAndAPIServerLabel = NPLabelPrefix + "allow-access-cluster-services"
	// AllowIngressToMetricsEndpointLabel if this label is set, the network policy will allow ingress to the metrics endpoint
	AllowIngressToMetricsEndpointLabel = NPLabelPrefix + "allow-prometheus-access"
)

var (
	APIVersion = hcov1.APIVersion
)

type AppComponent string

const (
	AppComponentCompute            AppComponent = "compute"
	AppComponentStorage            AppComponent = "storage"
	AppComponentNetwork            AppComponent = "network"
	AppComponentMonitoring         AppComponent = "monitoring"
	AppComponentSchedule           AppComponent = "schedule"
	AppComponentDeployment         AppComponent = "deployment"
	AppComponentUIPlugin           AppComponent = "kubevirt-console-plugin"
	AppComponentUIProxy            AppComponent = "kubevirt-apiserver-proxy"
	AppComponentUIConfig           AppComponent = "kubevirt-ui-config"
	AppComponentQuotaMngt          AppComponent = "quota-management"
	AppComponentMigration          AppComponent = "migration"
	AppComponentAutopilot          AppComponent = "autopilot"
	AppComponentVMFileRestore      AppComponent = "vm-file-restore"
	AppComponentAIE                AppComponent = "aie"
	AppComponentInFlightOperations AppComponent = "inflightoperations"
	AppComponentCloudIdentity      AppComponent = "cloud-identity"
	AppComponentNetResInjector     AppComponent = "virt-network-resources-injector"
	AppComponentObservability      AppComponent = "virt-observability-controller"
	AppComponentFileRestore        AppComponent = "vm-file-restore"
	AppComponentVirtImport         AppComponent = "virt-import"
)

// The authoritative client CA used to verify metrics scrapers lives in the
// kube-system extension-apiserver-authentication ConfigMap under
// client-ca-file. (metrics-client-ca in openshift-monitoring is a
// CMO-derived copy of the same CA.)
const (
	ClientCAConfigMapNamespace = "kube-system"
	ClientCAConfigMapName      = "extension-apiserver-authentication"
	ClientCAConfigMapKey       = "client-ca-file"

	// PrometheusK8sCN is the Common Name of the client certificate presented by
	// the in-cluster Prometheus (prometheus-k8s) when it scrapes metrics.
	PrometheusK8sCN = "system:serviceaccount:openshift-monitoring:prometheus-k8s"
)
