package alerts

import (
	"fmt"

	promv1 "github.com/prometheus-operator/prometheus-operator/pkg/apis/monitoring/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

// withVMLabel wraps a PromQL expression with label_replace to add a "vm"
// typed resource label derived from the "name" label. This enables the
// monitoring-plugin to navigate from alerts to the VM resource page.
func withVMLabel(expr string) string {
	return fmt.Sprintf(`label_replace(%s, "vm", "$1", "name", "(.+)")`, expr)
}

const (
	outOfBandUpdateAlert             = "KubeVirtCRModified"
	unsafeModificationAlert          = "UnsupportedHCOModification"
	installationNotCompletedAlert    = "HCOInstallationIncomplete"
	MisconfiguredDeschedulerAlert    = "HCOMisconfiguredDescheduler"
	unsupportedArchitecturesAlert    = "HCOGoldenImageWithNoSupportedArchitecture"
	dictWithNoArchAnnotationAlert    = "HCOGoldenImageWithNoArchitectureAnnotation"
	multiArchBootImagesDisabledAlert = "HCOMultiArchGoldenImagesDisabled"

	severityAlertLabelKey      = "severity"
	healthImpactAlertLabelKey  = "operator_health_impact"
	ruleComponentAlertLabelKey = "openshift_io_alert_rule_component"
	ruleLayerAlertLabelKey     = "openshift_io_alert_rule_layer"

	virtualMachineComponentAlertLabelValue = "openshift-virtualization-virtual-machine"
	namespaceLayerAlertLabelValue          = "namespace"
)

func operatorAlerts() []promv1.Rule {
	return []promv1.Rule{
		{
			Alert: outOfBandUpdateAlert,
			Expr:  intstr.FromString("sum by(component_name) ((round(increase(kubevirt_hco_out_of_band_modifications_total[10m]))>0 and kubevirt_hco_out_of_band_modifications_total offset 10m) or (kubevirt_hco_out_of_band_modifications_total != 0 unless kubevirt_hco_out_of_band_modifications_total offset 10m))"),
			Annotations: map[string]string{
				"description": "Out-of-band modification for {{ $labels.component_name }}.",
				"summary":     "{{ $value }} out-of-band CR modifications were detected in the last 10 minutes.",
			},
			Labels: map[string]string{
				severityAlertLabelKey:     "warning",
				healthImpactAlertLabelKey: "warning",
			},
		},
		{
			Alert: unsafeModificationAlert,
			Expr:  intstr.FromString("sum by(annotation_name, namespace) ((kubevirt_hco_unsafe_modifications)>0)"),
			Annotations: map[string]string{
				"description": "unsafe modification for the {{ $labels.annotation_name }} annotation in the HyperConverged resource.",
				"summary":     "{{ $value }} unsafe modifications were detected in the HyperConverged resource.",
			},
			Labels: map[string]string{
				severityAlertLabelKey:     "info",
				healthImpactAlertLabelKey: "none",
			},
		},
		{
			Alert: installationNotCompletedAlert,
			Expr:  intstr.FromString("kubevirt_hco_hyperconverged_cr_exists == 0"),
			For:   new(promv1.Duration("1h")),
			Annotations: map[string]string{
				"description": "the installation was not completed; the HyperConverged custom resource is missing. In order to complete the installation of the Hyperconverged Cluster Operator you should create the HyperConverged custom resource.",
				"summary":     "the installation was not completed; to complete the installation, create a HyperConverged custom resource.",
			},
			Labels: map[string]string{
				severityAlertLabelKey:     "info",
				healthImpactAlertLabelKey: "critical",
			},
		},
		{
			Alert: MisconfiguredDeschedulerAlert,
			Expr:  intstr.FromString("kubevirt_hco_misconfigured_descheduler == 1"),
			Annotations: map[string]string{
				"description": "Kube Descheduler is not correctly configured for KubeVirt",
				"summary":     "Kube Descheduler is not correctly configured for KubeVirt",
			},
			Labels: map[string]string{
				severityAlertLabelKey:     "critical",
				healthImpactAlertLabelKey: "critical",
			},
		},
		{
			Alert: unsupportedArchitecturesAlert,
			Expr:  intstr.FromString("kubevirt_hco_dataimportcrontemplate_with_supported_architectures == 0"),
			Annotations: map[string]string{
				"description": "The cluster has no nodes with architecture that matches any of the architectures of the {{ $labels.data_import_cron_name }} DataImportCronTemplate (for the {{ $labels.managed_data_source_name }} DataSource). This golden image will not be available for use in the cluster.",
				"summary":     "DataImportCronTemplate with no supported architecture was detected in the HyperConverged resource.",
			},
			Labels: map[string]string{
				severityAlertLabelKey:     "warning",
				healthImpactAlertLabelKey: "none",
			},
		},
		{
			Alert: dictWithNoArchAnnotationAlert,
			Expr:  intstr.FromString("kubevirt_hco_dataimportcrontemplate_with_architecture_annotation == 0"),
			Annotations: map[string]string{
				"description": "The {{ $labels.data_import_cron_name }} DataImportCronTemplate (for the {{ $labels.managed_data_source_name }} DataSource) does not have the 'ssp.kubevirt.io/dict.architectures' annotation. Using this golden image for VM boot disk, may cause the VM to fail.",
				"summary":     "DataImportCronTemplate without 'ssp.kubevirt.io/dict.architectures' annotation was detected in the HyperConverged resource.",
			},
			Labels: map[string]string{
				severityAlertLabelKey:     "warning",
				healthImpactAlertLabelKey: "none",
			},
		},
		{
			Alert: multiArchBootImagesDisabledAlert,
			Expr:  intstr.FromString("kubevirt_hco_multi_arch_boot_images_enabled == 0"),
			Annotations: map[string]string{
				"description": "The cluster is multi-arch, but the enableMultiArchBootImageImport feature gate is disabled. This may cause issues with VM booting on nodes with different architectures.",
				"summary":     "Multi-arch boot images feature is disabled in a multi-arch cluster.",
			},
			Labels: map[string]string{
				severityAlertLabelKey:     "warning",
				healthImpactAlertLabelKey: "none",
			},
		},
		{
			Alert: "DeprecatedMachineType",
			Expr:  intstr.FromString(withVMLabel(deprecatedMachineTypeExpr())),
			For:   new(promv1.Duration("5m")),
			Annotations: map[string]string{
				"summary":     "Virtual Machine '{{ $labels.name }}' in namespace '{{ $labels.namespace }}' is using a deprecated machine type.",
				"description": "Virtual Machine '{{ $labels.name }}' in namespace '{{ $labels.namespace }}' is using machine type '{{ $labels.machine_type }}', which is deprecated. Current status: '{{ $labels.status_group }}'.",
			},
			Labels: map[string]string{
				severityAlertLabelKey:      "warning",
				healthImpactAlertLabelKey:  "none",
				ruleComponentAlertLabelKey: virtualMachineComponentAlertLabelValue,
				ruleLayerAlertLabelKey:     namespaceLayerAlertLabelValue,
			},
		},
	}
}

func deprecatedMachineTypeExpr() string {
	const (
		rhelMachineType     = `.+-rhel[0-9]+\\.[0-9]+\\.[0-9]+`
		rhelMinorSixOrLater = `.+-rhel[0-9]+\\.([6-9]|[1-9][0-9]+)\\.[0-9]+`
	)

	// Use the latest replacement from the same handler and family. Keep RHEL
	// alerts quiet during the rollout and exclude reports from retired pods.
	return fmt.Sprintf(`
		kubevirt_vm_info
		* on (machine_type) group_left()
		  max by (machine_type) (
		    (
		      kubevirt_node_machine_type_info{deprecated="true", machine_type=~"%[1]s"}
		      and on (namespace, pod, node, machine_family)
		        kubevirt_node_machine_type_info{latest="true", machine_type=~"%[2]s"}
		      and on (namespace, pod) (
		        kube_pod_owner{owner_kind="DaemonSet", owner_name="virt-handler", owner_is_controller="true"}
		        unless on (namespace, pod) kube_pod_deletion_timestamp
		      )
		      and on (namespace) (
		        kube_daemonset_status_updated_number_scheduled{daemonset="virt-handler"}
		          == kube_daemonset_status_desired_number_scheduled{daemonset="virt-handler"}
		        and
		        kube_daemonset_status_number_ready{daemonset="virt-handler"}
		          == (kube_daemonset_status_desired_number_scheduled{daemonset="virt-handler"} > 0)
		      )
		    )
		    or kubevirt_node_deprecated_machine_types{machine_type!~"%[1]s"}
		  )
	`, rhelMachineType, rhelMinorSixOrLater)
}
