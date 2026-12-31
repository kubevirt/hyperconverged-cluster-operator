# Cluster Configuration
## Introduction
The HyperConverged CR (Custom Resource) allows modifying the KubeVirt cluster configuration by editing the CR fields.
There is only one instance of this CR, and it always in the installation namespace, and it's name is
`kubevirt-hyperconverged`.

The HyperConverged Cluster operator copies the cluster configuration values to the other operand's CRs.

This document is the KubeVirt cluster configuration user guide, and it makes use of the new `v1` API. This new API
is not mandatory at this point, but in a future release it will replace the current `v1beta1` API version, that will be
dropped, eventually.

### Manually editing other CRs
The Hyperconverged Cluster Operator configures KubeVirt and its supporting operators in an opinionated way and reconciles its operands when there is an unexpected change to them.
Users are expected to not modify the operands directly. The HyperConverged custom resource is the source of truth for the configuration.

To make it more visible and clear for end users, the Hyperconverged Cluster Operator will count the number of these revert actions in a metric named kubevirt_hco_out_of_band_modifications_total.
According to the value of that metric in the last 10 minutes, an alert named KubeVirtCRModified will be eventually fired:
```
Labels
    alertname=KubeVirtCRModified
    component_name=kubevirt-kubevirt-hyperconverged
    severity=warning
```
The alert is supposed to resolve after 10 minutes if there isn't a manual intervention to operands in the last 10 minutes.

***Note***: The cluster configurations are supported only in API version `v1beta1` or higher.

## FeatureGates
The `featureGates` field is a set of optional feature gates to enable or disable new features that are not generally
available yet.
Add a new FeatureGate Object to this set, to enable a feature that is disabled by default, or to disable a feature that
is enabled by default.

A feature gate may be in the following phases:
* `alpha`: the feature is in Developer Preview. It is disabled by default, but
  can be enabled. 
  
  > *Note*: Features in Alpha phase may be canceled and removed.  

* `beta`: the feature gate is in Technology Preview. It is enabled by default,
  but can be disabled.

  > *Note*: Features in Beta mode are candidates for graduation, but even if
    is not common, they may still be canceled. 

* `GA` (Generally Available): the feature is graduated and is always enabled.
  There is no way to disable it.

* `deprecated`: the feature is no longer supported. There is no way to enable
  it.

To enable a feature, add a new feature gate object to the `featureGates` list. To disable a feature gate that is enabled
by default (a beta feature gate), set its `state` field to `Disabled`. The default value of the `state` field is
`Enabled`, and there is no need to set it to enable a feature gate.

For example, the following setting enables the `alignCPUs` feature gate (alpha), and disables the `decentralizedLiveMigration` feature
gate (beta).
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
  namespace: kubevirt-hyperconverged
spec:
  featureGates:
  - name: alignCPUs
  - name: decentralizedLiveMigration
    state: Disabled
```

The feature gate names are case-insensitive. The above example can be done also like this:
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
  namespace: kubevirt-hyperconverged
spec:
  featureGates:
  - name: AlignCPUs
  - name: DecentralizedLiveMigration
    state: Disabled
```

> **Note**: Feature gate names must be unique (case-insensitive) in the `spec.featureGates` list.

### downwardMetrics Feature Gate
Add the `downwardMetrics` feature gate in order to allow exposing a limited set of VM and host metrics to the guest.
The format is compatible with [vhostmd](https://github.com/vhostmd/vhostmd).
These metrics allow third-parties diagnosing issues.
DownwardMetrics may be exposed to the guest through a `volume` or a `virtio-serial port`.

**Note**: Updates from previous versions requires enabling this feature gate if the metrics were used in any
virtual machine.

**Note**: this feature is in Developer Preview.

**Default**: `Disabled`

**Graduation Status**: Alpha

### persistentReservation Feature Gate (deprecated)

The `persistentReservation` feature gate is deprecated. Use
`spec.storage.persistentReservationConfiguration.enabled` instead. See
[SCSI Persistent Reservation](#scsi-persistent-reservation) for details.

**Default**: `Disabled`

**Graduation Status**: Deprecated

### alignCPUs Feature Gate
Add the `alignCPUs` feature gate to enable KubeVirt
to request up to two additional dedicated CPUs in order to complete the total CPU count
to an even parity when using emulator thread isolation.

**Note**: this feature is in Developer Preview.

**Default**: `Disabled`

**Graduation Status**: Alpha

### disableMDevConfiguration Feature Gate (deprecated)

The `disableMDevConfiguration` feature gate is deprecated. Use
`spec.virtualization.mediatedDevicesConfiguration.enabled` instead (`enabled: false` preserves prior behavior when
the feature gate was used to disable mediated device configuration). See
[Automatic Configuration of Mediated Devices](#automatic-configuration-of-mediated-devices-including-vgpus) for details.

**Default**: `Disabled`

**Graduation Status**: Deprecated

### decentralizedLiveMigration Feature Gate
By default, live migration is limited in its flexibility because the migration is centralized. This limits live
migration to the same namespace and cluster. There are use cases where it would be beneficial to live migrate between
namespaces and even between clusters. For instance for balancing VirtualMachines between clusters or promoting a VM from
a UAT namespace to the production namespace.

Decentralized live migration is enabled by default. To disable it, add the `decentralizedLiveMigration` feature gate
with the `state` field of `Disabled`.

**Note**: this feature is in Tech Preview.

**Default**: `Enabled`

**Graduation Status**: Beta

### crossClusterMigrationProxy Feature Gate
Add the `crossClusterMigrationProxy` feature gate to enable the synchronization-controller proxy datapath for
decentralized live migration. When enabled, live-migration traffic can be proxied through synchronization controllers.
Setting `spec.virtualization.liveMigrationConfig.decentralizedLiveMigrationDatapath` to `Proxy` also enables this
feature gate in the KubeVirt CR.

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  featureGates:
  - name: crossClusterMigrationProxy
  virtualization:
    liveMigrationConfig:
      decentralizedLiveMigrationDatapath: Proxy
```

**Note**: this feature is in Developer Preview.

**Default**: `Disabled`

**Graduation Status**: Alpha

### declarativeHotplugVolumes Feature Gate
Add the `declarativeHotplugVolumes` feature gate, to enable the declarative volume hotplug API in KubeVirt. By default,
volume hotplug operations are performed using KubeVirt's subresource API. Changes made directly to the VirtualMachine
spec require a VM restart to take effect. When enabled, volume hotplug operations can be performed declaratively by
modifying the VirtualMachine spec directly. These changes are applied immediately without requiring a VM restart.

**Note**: This feature is in Technical Preview.

**Default**: `Enabled`

**Graduation Status**: Beta

### template FeatureGate
*VirtualMachine Templates* provide a native, in-cluster VM templating for KubeVirt. They allow you to define reusable
virtual machine blueprints with parameterized values that can be processed to create virtual machine.

Unlike external templating tools such as Helm or Kustomize, `VirtualMachineTemplates` can capture storage state (e.g.
DataVolume snapshots and cloned disks) that external tools cannot represent. They also work on any Kubernetes cluster
without requiring OpenShift.

See more details [here](https://kubevirt.io/user-guide/user_workloads/vm_templates/)

the `template` feature gate enables this feature.

**Note**: this feature is in Technical Preview.

**Default**: `Enabled`

**Graduation Status**: Beta

### objectGraph Feature Gate
Add the `objectGraph` feature gate in order to enable the ObjectGraph VM and
VMI subresource in KubeVirt. This subresource returns a structured list of k8s
objects that are related to the specified VM or VMI, enabling better dependency
tracking.

**Note**: This feature is in Developer Preview.

**Default**: `Disabled`

**Graduation Status**: Alpha

### incrementalBackup Feature Gate
The `incrementalBackup` feature gate enables full and incremental backups in
KubeVirt.

Backups also require the [utilityVolumes](#utilityvolumes-feature-gate) feature
gate. Disabling `utilityVolumes` while `incrementalBackup` is enabled is
rejected.

**Default**: `Enabled`

**Graduation Status**: Beta

### utilityVolumes Feature Gate
The `utilityVolumes` feature gate allows KubeVirt to attach volumes to a running
virtual machine without exposing them to the guest operating system as disks.

**Warning**: The following features depend on `utilityVolumes` to function and
disabling this feature gate stops them from working:
- [Backups](#incrementalbackup-feature-gate), both full and incremental.
- Memory dumps (`virtctl memory-dump`).
- [External VM snapshots](#externalvmsnapshot-feature-gate).

**Default**: `Enabled`

**Graduation Status**: Beta

### offlineIncrementalBackup Feature Gate
Add the `offlineIncrementalBackup` feature gate in order to allow incremental
backups of stopped virtual machines with changed block tracking (CBT) enabled.

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  featureGates:
  - name: offlineIncrementalBackup
```

In order for offline backups to work, the virtual machine needs to have been
started at least once with changed block tracking enabled.

Offline backups also require the [incrementalBackup](#incrementalbackup-feature-gate)
feature gate, which is enabled by default. Disabling `incrementalBackup` while
`offlineIncrementalBackup` is enabled is rejected.

**Default**: `Disabled`

**Graduation Status**: Alpha

### declarativeVMState Feature Gate
Add the `declarativeVMState` feature gate in order to enable the declarative
`spec.template.spec.virtualMachineState` API field in virtual machines.

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  featureGates:
  - name: declarativeVMState
```

The `virtualMachineState` field references or templates the PVC that backs the
VirtualMachineState, which holds the persistent UEFI, TPM and changed block
tracking state of the virtual machine. When set, it takes precedence over the
PVC that KubeVirt creates implicitly when persistent TPM/EFI or changed block
tracking is enabled.

The feature gate only controls whether the field is accepted by the API.
Virtual machines already created with the field keep using it even if the
feature gate is later disabled.

**Default**: `Disabled`

**Graduation Status**: Alpha

### externalVMSnapshot Feature Gate
Add the `externalVMSnapshot` feature gate in order to enable online VM
snapshots taken with a QEMU external snapshot transaction.

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  featureGates:
  - name: externalVMSnapshot
```

With the default `Direct` snapshot mode, the guest filesystems stay frozen
until the VolumeSnapshots of all the VM disks are created. With the `External`
mode, the writes of the running VM are redirected to copy-on-write qcow2
overlays, so the guest is only frozen while the overlays are put in place, and
the VolumeSnapshots are then taken of the read-only base images.

External snapshots also require the [utilityVolumes](#utilityvolumes-feature-gate)
feature gate, which is enabled by default, since the overlays are kept on a
utility volume attached to the virt-launcher pod.
Disabling `utilityVolumes` while `externalVMSnapshot` is enabled is rejected.

Enabling the feature gate does not change how snapshots are taken by
default; `Direct` remains the default mode. To take an external snapshot, set
`spec.snapshotMode` to `External` in the `VirtualMachineSnapshot`:

```yaml
apiVersion: snapshot.kubevirt.io/v1beta1
kind: VirtualMachineSnapshot
metadata:
  name: my-vm-snapshot
spec:
  snapshotMode: External
  source:
    apiGroup: kubevirt.io
    kind: VirtualMachine
    name: my-vm
```

The size of the utility volume that holds the overlays can be set with
`spec.overlayScratchSize` in the `VirtualMachineSnapshot`. When not set, it
is derived from `spec.failureDeadline`, capped by the size of the
snapshotted disks.

The following are currently not supported:

- Stopped virtual machines. The `External` mode requires a running
  VirtualMachine; offline snapshots are not affected by `snapshotMode`.
- Virtual machines with LUN disks, or with writable shareable disks.

Only disks get overlays. Other volumes, such as the persistent TPM and EFI
state and virtiofs filesystems, are captured while the guest is running.

**Note**: This feature is in Developer Preview.

**Default**: `Disabled`

**Graduation Status**: Alpha

### containerPathVolumes Feature Gate
The `containerPathVolumes` feature gate enables the use of container paths
as volumes in KubeVirt and is enabled by default. This allows VMs to access files and
directories from the virt-launcher pod's filesystem via virtiofs. This is
useful for exposing data dynamically injected into pods by Kubernetes or
platform-specific mechanisms, such as projected service account tokens for
workload identity.

A VM with access to a projected service account token receives a bearer credential
and can exercise the permissions granted to that token. Expose tokens only to
trusted VMs and use a service account with the minimum required permissions.

Set its state to `Disabled` to disable this feature.

**Default**: `Enabled`

On v1-to-v1 upgrades, an omitted gate picks up the new enabled default.
Explicitly disabled gates remain disabled. Older v1beta1 objects with a stored
`false` value can convert to an explicit disabled entry and remain disabled;
this change does not migrate those values.

**Graduation Status**: Beta in HCO. The bundled KubeVirt version still classifies
`ContainerPathVolumes` as Alpha; its upstream behavior and availability may change.

### networkDevicesWithDRA Feature Gate
Add the `networkDevicesWithDRA` feature gate in order to enable DRA (Dynamic
Resource Allocation) provisioning of network devices for virtual machines.
When enabled, VMIs can specify DRA-managed network resources in
`spec.networks` using the `resourceClaim` type, so network resources
provisioned by DRA can be attached to VMs through the natural networks API.

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  featureGates:
  - name: networkDevicesWithDRA
```

**Note**: this feature is in Developer Preview.

**Default**: `Disabled`

**Graduation Status**: Alpha

### gpusWithDRA Feature Gate
Add the `gpusWithDRA` feature gate in order to enable DRA (Dynamic Resource
Allocation) provisioning of GPUs for virtual machines. When enabled, VMIs can
specify DRA-managed GPU resources in `spec.domain.devices.gpus`, so GPUs
provisioned by DRA can be attached to VMs.

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  featureGates:
  - name: gpusWithDRA
```

**Note**: this feature is in Developer Preview.

**Default**: `Disabled`

**Graduation Status**: Alpha

### hostDevicesWithDRA Feature Gate
Add the `hostDevicesWithDRA` feature gate to enable VMIs to attach host devices
provisioned through DRA (Dynamic Resource Allocation). A DRA driver must already
be installed and configured on the cluster to provision the devices.

Add this entry to the existing `spec.featureGates` list, preserving other entries:

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  featureGates:
  - name: hostDevicesWithDRA
```

For each device in `spec.domain.devices.hostDevices`, set `claimName` to the name
of a matching VMI `spec.resourceClaims` entry that references a `resourceClaimName`
or `resourceClaimTemplateName`. Set `requestName` to the request name in that
claim or template's `spec.devices.requests` list.

This gate enables only KubeVirt's `HostDevicesWithDRA` feature gate. CPU, GPU and
network DRA remain independently controlled by `cpusWithDRA`, `gpusWithDRA` and
`networkDevicesWithDRA`; testing DRA GPUs or host devices does not require enabling
`cpusWithDRA`. Remove the entry or set its `state` to `Disabled` to disable it.

**Note**: this feature is in Developer Preview.

**Default**: `Disabled`

**Graduation Status**: Alpha

### cpusWithDRA Feature Gate
Add the `cpusWithDRA` feature gate in order to have the VM's vCPUs allocated
through DRA (Dynamic Resource Allocation), coordinated with the DRA claims
that provide its GPU and NIC.

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  featureGates:
  - name: cpusWithDRA
```

**Note**: this feature is in Developer Preview.

**Default**: `Disabled`

**Graduation Status**: Alpha

### workloadEncryptionSEV Feature Gate
Add the `workloadEncryptionSEV` feature gate in order to enable AMD SEV and
SEV-SNP workload encryption for confidential virtual machines (VMs). When
enabled, this allows deploy VMs in which memory and CPU registers are encrypted
and isolated from the host.

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  featureGates:
  - name: workloadEncryptionSEV
```

The VM yaml defines:
```yaml
spec:
  domain:
    launchSecurity:
      sev: {}
```

**Note**: This feature is in Developer Preview. The host must have AMD SEV or
SEV-SNP capable hardware and the appropriate kernel parameters configured
(`kvm_amd.sev_snp=1`, `mem_encrypt=on`).

**Default**: `Disabled`

**Graduation Status**: Alpha

### workloadEncryptionTDX Feature Gate
Add the `workloadEncryptionTDX` feature gate in order to enable Intel TDX
workload encryption for confidential virtual machines (VMs). When enabled, this
allows deploy VMs in which memory and CPU registers are encrypted and isolated
from the host.

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  featureGates:
  - name: workloadEncryptionTDX
```

The VM yaml defines:
```yaml
spec:
  domain:
    launchSecurity:
      tdx: {}
```

**Note**: This feature is in Developer Preview. The host must have Intel TDX
capable hardware and the appropriate kernel parameters configured
(`kvm_intel.tdx=1`, `nohibernate`). Additionally, PCCS and QGS services must
be deployed for attestation.

**Default**: `Disabled`

**Graduation Status**: Alpha

### mDevVGPULiveMigration Feature Gate
Add the `mDevVGPULiveMigration` feature gate in order to allow live migration of
virtual machines that use a single mediated device (mdev) vGPU. Without this
feature gate, any virtual machine with a GPU attached is marked as
non-migratable.

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  featureGates:
  - name: mDevVGPULiveMigration
```

The vGPU must be declared in
`spec.virtualization.permittedHostDevices.mediatedDevices`, otherwise the
virtual machine stays non-migratable even with the feature gate enabled. See
[Automatic Configuration of Mediated Devices (including vGPUs)](#automatic-configuration-of-mediated-devices-including-vgpus)
for how to configure them.

The following are currently not supported:

- Virtual machines with more than one GPU.
- GPUs that are not mediated devices, for example VFIO PCI host devices or
  SR-IOV virtual functions.

**Note**: This feature is in Developer Preview. The source and target nodes must
run a compatible NVIDIA Virtual GPU Manager and have a matching ECC
configuration, and the guest driver must be compatible with both. NVIDIA does
not support migration for every GPU model.

Since a vGPU keeps dirtying guest memory even when the guest is idle, such a
migration may not converge on pre-copy alone, and post-copy is not available for
devices assigned through VFIO. Setting
`spec.virtualization.liveMigrationConfig.allowWorkloadDisruption` to `true`
lets the migration complete by pausing the guest for the final transfer.

**Default**: `Disabled`

**Graduation Status**: Alpha

### migrationStallDetection Feature Gate

Enable `migrationStallDetection` to let KubeVirt detect when a pre-copy live
migration stops converging and use that information to time the switch to the
target. The gate applies to live migrations across the cluster. For virtual
machines with a mediated vGPU, migration eligibility is controlled separately
by the [mDevVGPULiveMigration feature gate](#mdevvgpulivemigration-feature-gate).

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  featureGates:
  - name: migrationStallDetection
    state: Enabled
```

To disable the feature, remove the entry or set its `state` to `Disabled`.

**Default**: `Disabled`

**Graduation Status**: Alpha (Developer Preview)

### enableMultiArchBootImageImport Feature Gate (Deprecated)
This feature is GA now, and the feature gate is deprecated. It will be removed in a future version.

Use the `spec.workloadSources.enableMultiArchBootImageImport` field instead.
See [Golden Images in Heterogeneous Clusters](`#golden-images-in-heterogeneous-clusters`) for more details.

**Graduation Status**: GA

### deployObservabilityController Feature Gate
When this feature gate is enabled, KubeVirt metrics, alerts, and recording
rules are published. This is the default.

When this feature gate is disabled, those metrics, alerts, and recording
rules stop being published.

```yaml
spec:
  featureGates:
  - name: deployObservabilityController
    state: Disabled
```

**Note**: This feature is in Tech Preview.

**Default**: `Enabled`

**Graduation Status**: Beta

### observeVMStat Feature Gate
When this feature gate is enabled, detailed per-virtual-machine metrics, such as
CPU, memory, network, and storage usage, can be collected. This is the default.
Enabling it also enables the `VMStatsCollector` feature gate in the KubeVirt CR.

Only the metrics that KubeVirt does not already publish itself are published by
default: `guest-agent`, `guest-os`, `guest-drivers`, `vmi-interfaces`,
`vmi-hotplug` and `inventory`. The usage series — `vmi-cpu`, `vmi-memory`,
`vmi-network`, `vmi-storage`, `vmi-vcpu`, `vmi-dirty-rate` and
`guest-filesystem` — are not, because KubeVirt publishes equivalent series and
they would be duplicated. Add them to
`spec.observability.workloads.allowedMetrics`, prefixing every entry with `+` so
that they are added to the default set instead of replacing it:

```yaml
spec:
  observability:
    workloads:
      allowedMetrics:
      - +vmi-cpu
      - +vmi-memory
```

`kubevirt_vmi_guest_device_driver_build_number`, one of the series
published by default, carries the build number of each guest device driver.
Compare it with `kubevirt_guest_device_driver_minimum_build_number`, which
carries the minimum driver version shipped for this cluster, to find guests
running outdated VirtIO drivers.

Alerts and recording rules are not narrowed the same way. While this feature
gate is enabled, every group is published, because virt-operator stops
publishing its own `prometheus-kubevirt-rules` PrometheusRule once the
`VMStatsCollector` feature gate is on, so there is nothing left to duplicate.
`spec.observability.allowedAlerts` and `spec.observability.allowedRecordingRules`
still narrow that set.

When this feature gate is disabled, none of these metrics are published.

```yaml
spec:
  featureGates:
  - name: observeVMStat
    state: Disabled
```

**Note**: This feature is in Tech Preview.

**Default**: `Enabled`

**Graduation Status**: Beta

### deployVirtImport Feature Gate
Add the `deployVirtImport` feature gate to import VirtualMachines and
VirtualMachineTemplates from OCI artifacts in a container registry, e.g. a
VirtualMachine exported on another cluster and pushed to a registry. The import
is provided by [virt-import](https://github.com/kubevirt/virt-import).

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  featureGates:
  - name: deployVirtImport
```

Once the `VirtImportReady` condition of the HyperConverged is `True`, import an
artifact by creating a `VirtualMachineImport` in the namespace the
VirtualMachine or VirtualMachineTemplate should be created in:

```yaml
apiVersion: import.kubevirt.io/v1alpha1
kind: VirtualMachineImport
metadata:
  name: my-import
  namespace: default
spec:
  source:
    registry:
      url: docker://registry.example.com/vms/fedora:v1
      secretRef: registry-credentials # optional, credentials for the registry
  targetName: fedora-vm # optional, defaults to the VirtualMachineImport name
```

virt-import creates a DataVolume for each disk of the artifact and then the
VirtualMachine or VirtualMachineTemplate, depending on the artifact type.
Creating a `VirtualMachineImport` requires permission to create DataVolumes,
VirtualMachines and VirtualMachineTemplates in its namespace. The `admin`,
`edit` and `view` ClusterRoles include access to `VirtualMachineImports`. See
the [virt-import documentation](https://github.com/kubevirt/virt-import) for all
options.

When the cluster has Prometheus (prometheus-operator) installed, HCO also
deploys a ServiceMonitor, so the cluster Prometheus scrapes the virt-import
controller metrics.

To disable virt-import after it has been enabled, set the feature gate state to
`Disabled`:

```yaml
spec:
  featureGates:
  - name: deployVirtImport
    state: Disabled
```

Disabling the feature gate stops virt-import. `VirtualMachineImports` are kept,
and imports in progress resume when the feature gate is enabled again. While it
is disabled, a deleted `VirtualMachineImport` stays terminating until virt-import
runs again.

**Note**: This feature is in Developer Preview.

**Default**: `Disabled`

**Graduation Status**: Alpha

### RebootPolicy Feature Gate

When a guest VM is rebooted, the vmi pod is not terminated and new VM settings
are not applied post-reboot.

When the RebootPolicy Feature Gate is enabled, it is possible to set the reboot
policy for a VM, to specify how the domain should behave when a guest reboot is
triggered.

**Note**: this feature is in Tech Preview.

**Default**: `Enabled`

**Graduation Status**: Beta

### vsock Feature Gate

VM Sockets (vsock) is a fast and efficient guest-host communication mechanism.

When the vsock Feature Gate is enabled, a VSOCK device can be attached to a
virtual machine by setting `spec.domain.devices.autoattachVSOCK` to `true`.

**Note**: this feature is in Tech Preview.

**Default**: `Enabled`

**Graduation Status**: Beta

### The hco.kubevirt.io/deployPasstNetworkBinding annotation
Set the `hco.kubevirt.io/deployPasstNetworkBinding` HyperConverged CR annotation to `true` so users can bind their VM using the core Passt Network binding.

**Note**: this feature is in Tech Preview.

**Default**: `false` (annotation doesn't exist by default)

**Graduation Status**: Beta

## Virtualization Configurations
The `spec.virtualization` field contains all the configurations for virtualization.

### Live Migration Configurations

Set the live migration configurations by modifying the fields in the `liveMigrationConfig` under the `spec.virtualization` field

#### bandwidthPerMigration

Bandwidth limit of each migration, the value is in quantity of bytes per second. The format is a number with an optional quantity suffix, e.g. `2048Mi` means 2048MiB/sec.

**default**: unset

#### completionTimeoutPerGiB

If a migrating VM is big and busy, while the connection to the destination node
is slow, migration may never converge. The completion timeout is calculated
based on completionTimeoutPerGiB times the size of the guest (both RAM and
migrated disks, if any). For example, with completionTimeoutPerGiB set to 800,
a virtual machine instance with 6GiB memory will timeout if it has not
completed migration in 1h20m. Use a lower completionTimeoutPerGiB to induce
quicker failure, so that another destination or post-copy is attempted. Use a
higher completionTimeoutPerGiB to let workload with spikes in its memory dirty
rate to converge.
The format is a number.

**default**: 20

#### parallelMigrationsPerCluster

Number of migrations running in parallel in the cluster. The format is an integer number.

**default**: 5

#### parallelOutboundMigrationsPerNode

Maximum number of outbound migrations per node. Available network bandwidth is shared between concurrent migrations, lower number makes single migration more likely to converge. For idle VMs and when bandwidth is not a concern higher value speeds up mass migrations and node drains. The format is a number.

**default**: 1

#### progressTimeout:

The migration will be canceled if memory copy fails to make progress in this time, in seconds. The format is a number.

**default**: 150

#### network

The name of a [Multus](https://github.com/k8snetworkplumbingwg/multus-cni) network attachment definition to be dedicated to live migrations to minimize disruption to tenant workloads due to network saturation when VM live migrations are triggered. When `decentralizedLiveMigrationDatapath` is `Proxy`, this network is also used for virt-handler ↔ synchronization-controller migration listeners (omit = pod IP). The format is a string.

**default**: unset

#### crossClusterNetwork

The name of the CNI network used for synchronization-controller peer traffic when `decentralizedLiveMigrationDatapath`
is `Proxy`. When set, sync controllers attach to this network as `crosscluster0` and bind the sync gRPC port only there.
When omitted with Proxy, peer traffic uses the pod network. Must not be set when `decentralizedLiveMigrationDatapath`
is `Direct` (or unset).

**default**: unset

#### decentralizedLiveMigrationDatapath

Selects how live-migration traffic moves for decentralized live migrations (cross-namespace or cross-cluster):

- `Direct` (default when unset): no synchronization-controller migration-data proxy.
- `Proxy`: sync controllers proxy migration traffic on a single gRPC port.

Setting `Proxy` also enables the `CrossClusterMigrationProxy` feature gate in the KubeVirt CR.

When using Proxy without `crossClusterNetwork`, KubeVirt uses the pod IP if no Route, Ingress, or Service is labeled.
Optionally, label exactly one admin-supplied Route, Ingress, or Service with `kubevirt.io/synchronization-endpoint` so
virt-operator can advertise an external endpoint in `status.synchronizationAddresses` on the KubeVirt CR. Routes take
priority over Ingresses and Services. The label uses key-exists semantics; set the value to `true` by convention. Remove
the label entirely to stop discovery.

**default**: unset (`Direct`)

#### allowAutoConverge

It allows the platform to compromise performance/availability of VMIs to guarantee successful VMI live migrations.

**default**: false

#### allowPostCopy

When enabled, KubeVirt attempts to use post-copy live-migration in case it
reaches its completion timeout while attempting pre-copy live-migration.
Post-copy migrations allow even the busiest VMs to successfully live-migrate.
However, events like a network failure or a failure in any of the source or
destination nodes can cause the migrated VM to crash.
Enable this option when evicting nodes is more important than keeping VMs
alive.

**default**: false

#### allowWorkloadDisruption

When enabled, the migration controller will not cancel migrations that exceed the
acceptable completion time (determined by `completionTimeoutPerGiB` and the VM size).
Instead, it will take action to force migration completion. The action depends on the
`allowPostCopy` setting:

- If `allowPostCopy` is `true`, the migration switches to post-copy mode.
- If `allowPostCopy` is `false`, the VMI is paused until the migration completes.

**Backward compatibility:** When `allowWorkloadDisruption` is not set, KubeVirt
defaults it to the value of `allowPostCopy`. This means existing users with
`allowPostCopy: true` will continue to get post-copy behavior without needing
to explicitly set `allowWorkloadDisruption: true`.

**default**: false

#### Example

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  virtualization:
    liveMigrationConfig:
      completionTimeoutPerGiB: 20
      network: migration-network
      crossClusterNetwork: cross-cluster-network
      decentralizedLiveMigrationDatapath: Proxy
      parallelMigrationsPerCluster: 5
      parallelOutboundMigrationsPerNode: 1
      progressTimeout: 150
      allowAutoConverge: false
      allowPostCopy: false
      allowWorkloadDisruption: false
```

### Automatic Configuration of Mediated Devices (including vGPUs)

Cluster-admins can provide a list of desired mediated devices (vGPU) types.
KubeVirt will attempt to automatically create the relevant devices on nodes that can support such configuration.
Currently, it is possible to configure one type per physical card.
KubeVirt will configure all `available_instances` for each configurable type.

The `enabled` field controls whether virt-handler automatically creates and removes mediated devices on cluster nodes.
It defaults to `true` when omitted. Set `enabled: false` to disable automatic mediated device configuration.

#### Example: disabling automatic mediated device configuration

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  virtualization:
    mediatedDevicesConfiguration:
      enabled: false
      mediatedDeviceTypes:
      - nvidia-222
```

**Migration from `disableMDevConfiguration`:** The deprecated `disableMDevConfiguration` feature gate is replaced by
`spec.virtualization.mediatedDevicesConfiguration.enabled`. If you previously used the feature gate to disable
mediated device configuration, set `enabled: false` to preserve the same behavior. When both are set,
`enabled` takes precedence over the deprecated feature gate.

#### Example

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  virtualization:
    mediatedDevicesConfiguration:
      mediatedDeviceTypes:
      - nvidia-222
      - nvidia-228
      - i915-GVTg_V5_4
```

Administrators are able to expand the mediatedDevicesConfiguration API to allow a more specific per-node configuration, using
NodeSelectors to target a specific node.


#### Example

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  virtualization:
    mediatedDevicesConfiguration:
      mediatedDeviceTypes:
      - nvidia-222
      - nvidia-228
      - i915-GVTg_V5_4
    nodeMediatedDeviceTypes:
    - nodeSelector:
        someLabel1: ""
      mediatedDeviceTypes:
      - nvidia-222
    - nodeSelector:
        kubernetes.io/hostname: nodeName
      mediatedDeviceTypes:
      - nvidia-228
```

This API will facilitate the creation of mediated devices types on cluster
nodes. However, administrators are expected to use the PermittedHostDevices API
to allow these devices in the cluster.

### Listing Permitted Host Devices
Administrators can control which host devices are exposed and permitted to be used in the cluster. Permitted host
devices in the cluster will need to be allowlisted in KubeVirt CR by its `vendor:product` selector for PCI devices or
mediated device names. Use the `spec.virtualization.permittedHostDevices` field in order to manage the permitted host devices.

The `permittedHostDevices` field is an optional field under the HyperConverged `spec` field.

The `permittedHostDevices` field contains three optional arrays: the `pciHostDevices`, `mediatedDevices` and `usbHostDevices` array.

HCO propagates these arrays as is to the KubeVirt custom resource; i.e. no merge is done, but a replacement.

The `pciHostDevices` array is an array of `PciHostDevice` objects. The fields of this object are:
* `pciDeviceSelector` - a combination of a **`vendor_id:product_id`** required to identify a PCI device on a host.

   This identifier 10de:1eb8 can be found using `lspci`; for example:
   ```shell
   lspci -nnv | grep -i nvidia
   ```

* `resourceName` - name by which a device is advertised and being requested.
* `externalResourceProvider` - indicates that this resource is being provided by an external device plugin.

  KubeVirt in this case will only permit the usage of this device in the cluster but will leave the allocation and
  monitoring to an external device plugin.

  **default**: `false`

The `mediatedDevices` array is an array of `MediatedDevice` objects. The fields of this object are:
* `mdevNameSelector` - name of a mediated device type required to identify a mediated device on a host.

   For example: mdev type nvidia-226 represents GRID T4-2A.

  The selector is matched against the content of `/sys/class/mdev_bus/$mdevUUID/mdev_type/name`.
* `resourceName` - name by which a device is advertised and being requested.
* `externalResourceProvider` - indicates that this resource is being provided by an external device plugin.

  KubeVirt in this case will only permit the usage of this device in the cluster but will leave the allocation and
  monitoring to an external device plugin.

  **default**: `false`

The `usbHostDevices` array is an array of `USBHostDevice` objects. The fields of this object are:
* `selectors` array is an array of `USBSelector` objects. The fields of this object are a **`vendor`, `product`** required to identify a USB device.

  The two identifiers like `06cb` and `00f9` can be found using `lsusb`; for example:
   ```shell
   $ lsusb | grep -i synaptics
   Bus 003 Device 005: ID 06cb:00f9 Synaptics, Inc.
   ```
  Multiple `USBSelector` objects can be used to match a set of devices.

* `resourceName` - name by which a device is advertised and being requested.
* `externalResourceProvider` - indicates that this resource is being provided by an external device plugin.

  KubeVirt in this case will only permit the usage of this device in the cluster but will leave the allocation and
  monitoring to an external device plugin.

  **default**: `false`

#### Permitted Host Devices Example

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  virtualization:
    permittedHostDevices:
      pciHostDevices:
      - pciDeviceSelector: "10DE:1DB6"
        resourceName: "nvidia.com/GV100GL_Tesla_V100"
      - pciDeviceSelector: "10DE:1EB8"
        resourceName: "nvidia.com/TU104GL_Tesla_T4"
      mediatedDevices:
      - mdevNameSelector: "GRID T4-1Q"
        resourceName: "nvidia.com/GRID_T4-1Q"
      usbHostDevices:
      - resourceName: kubevirt.io/peripherals
        selectors:
          - vendor: "045e"
            product: "07a5"
          - vendor: "062a"
            product: "4102"
          - vendor: "072f"
            product: "b100"
        externalResourceProvider: false
      - resourceName: kubevirt.io/storage
        selectors:
          - vendor: "46f4"
            product: "0001"
        externalResourceProvider: false
```

### Resource Requests: VMI PODs CPU Allocation Ratio

KubeVirt runs Virtual Machines in a Kubernetes Pod.
This pod requests a certain amount of CPU time from the host.
On the other hand, the Virtual Machine is being created with a certain amount of vCPUs.
The number of vCPUs may not necessarily correlate to the number of requested CPUs by the POD.
Depending on the QOS of the POD, vCPUs can be scheduled on a variable amount of physical CPUs; this depends on the available CPU resources on a node.
When there are fewer available CPUs on the node as the requested vCPU, vCPU will be over committed.
By default, each pod requests 100mil of CPU time. The CPU requested on the pod sets the cgroups cpu.shares which serves as a priority for the scheduler to provide CPU time for vCPUs in this POD.
As the number of vCPUs increases, this will reduce the amount of CPU time each vCPU may get when competing with other processes on the node or other Virtual Machine Instances with a lower amount of vCPUs.
The vmiCPUAllocationRatio comes to normalize the amount of CPU time the POD will request based on the number of vCPUs.
POD CPU request = number of vCPUs * 1/cpuAllocationRatio
For example, a value of 1 means 1 physical CPU thread per VMI CPU thread.
A value of 100 would be 1% of a physical thread allocated for each requested VMI thread.
The default value is 10.
This option has no effect on VMIs that request dedicated CPUs.

**Note**: In Kubernetes, one full core is 1000 of CPU time More Information

Administrators can change this ratio by updating the HCO CR.

#### VMI PODs CPU request example

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  virtualization:
    vmiCPUAllocationRatio: 16
```

### Resource Requests: Storage Resource Configurations

The administrator can limit storage workloads resources and to require minimal resources.
Add the `workloadResourceRequirements` field under the `spec.storage`. The
content of the `workloadResourceRequirements` field is
the [standard kubernetes resource configuration](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.19/#resourcerequirements-v1-core)
.

#### Storage Resource Configurations Example

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  storage:
    workloadResourceRequirements:
      limits:
        cpu: "500m"
        memory: "2Gi"
      requests:
        cpu: "250m"
        memory: "1Gi"
```

### CPU Plugin Configurations
You can schedule a virtual machine (VM) on a node where the CPU model and policy attribute of the VM are compatible with
the CPU models and policy attributes that the node supports. By specifying a list of obsolete CPU models in the
HyperConverged custom resource, you can exclude them from the list of labels created for CPU models.

Through the process of iteration, the list of base CPU features in the minimum CPU model are eliminated from the list of
labels generated for the node. For example, an environment might have two supported CPU models: `Penryn` and `Haswell`.

Use the `spec.virtualization.obsoleteCPUModels` to configure the CPU plugin. Add the obsolete CPU list under `spec.obsoleteCPUs.cpuModels`.

The default value for the `spec.virtualization.obsoleteCPUModels` field is hardcoded predefined list and is not visible. You can
add new CPU models to the list, but can't remove CPU models from the predefined list. The predefined list is not visible
in the HyperConverged CR.

The hard-coded predefined list of obsolete CPU models is:
* `486`
* `pentium`
* `pentium2`
* `pentium3`
* `pentiumpro`
* `coreduo`
* `n270`
* `core2duo`
* `Conroe`
* `athlon`
* `phenom`
* `qemu64`
* `qemu32`
* `kvm64`
* `kvm32`

You don't need to add a CPU model to the `spec.virtualization.obsoleteCPUModels` field if it is in this list.

#### CPU Plugin Configurations Example
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  obsoleteCPUs:
    cpuModels:
      - "486"
      - "pentium"
      - "pentium2"
      - "pentium3"
      - "pentiumpro"
```

### Default CPU model configuration
User can specify a cluster-wide default CPU model: default CPU model is set when vmi doesn't have any cpu model.
When vmi has cpu model set, then vmi's cpu model is preferred. When default cpu model is not set and vmi's cpu model is
not set too, host-model will be set.
Default cpu model can be changed when kubevirt is running.

#### Example
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  virtualization:
    virtualMachineOptions:
      defaultCPUModel: "EPYC"
```

### Enable eventual launcher updates by default
us the HyperConverged `spec.virtualization.workloadUpdateStrategy` object to define how to handle automated workload
updates at the cluster level.

The `workloadUpdateStrategy` fields are:
* `batchEvictionInterval` - BatchEvictionInterval Represents the interval to wait before issuing the next batch of
  shutdowns.

  The Default value is `1m`

* `batchEvictionSize` - Represents the number of VMIs that can be forced updated per the BatchShutdownInterval interval

  The default value is `10`

* `workloadUpdateMethods` - defines the methods that can be used to disrupt workloads
  during automated workload updates.

  When multiple methods are present, the least disruptive method takes
  precedence over more disruptive methods. For example if both LiveMigrate and Shutdown
  methods are listed, only VMs which are not live migratable will be restarted/shutdown.

  An empty list defaults to no automated workload updating.

  The default values is `LiveMigrate`; `Evict` is not enabled by default being potentially disruptive for the existing workloads.

#### workloadUpdateStrategy example
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  virtualization:
    workloadUpdateStrategy:
      workloadUpdateMethods:
      - LiveMigrate
      - Evict
      batchEvictionSize: 10
      batchEvictionInterval: "1m"
```

### Confidential Compute Configuration

The `spec.virtualization.confidentialCompute` field configures cluster-level
confidential computing settings. Currently, it only configures attestation.

This configuration requires the `workloadEncryptionTDX` feature gate to be
enabled, and the host must have Intel TDX capable hardware with the appropriate
kernel parameters (`kvm_intel.tdx=1`, `nohibernate`).

When a TDX-enabled VM is started and attestation is configured, user can do
remote attestation of the confidential VM.

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  featureGates:
  - name: workloadEncryptionTDX
  virtualization:
    confidentialCompute:
      tdx:
        attestation:
          enforced: false
          qgsSocketPath: /var/run/tdx-qgs/qgs.socket
```

Fields:

- `tdx.attestation.enforced` (bool, default: `false`): When `true`, TDX VMs will only be scheduled
  on nodes where the QGS socket is available. When `false`, VMs can be scheduled even if QGS
  is not present, but attestation will not be available.
- `tdx.attestation.qgsSocketPath` (string, default: `/var/run/tdx-qgs/qgs.socket`): The path to the
  Quote Generation Service socket on the host.

### Cluster-level eviction strategy

The `spec.virtualization.evictionStrategy` field defines at the cluster level if VirtualMachineInstances should be
migrated instead of shut-off in case of a node drain. If the VirtualMachineInstance specific
field is set it overrides the cluster-level one.
Possible values:

- `None` no eviction strategy at cluster level.
- `LiveMigrate` migrate the VM on eviction; a non-live-migratable VM with no specific strategy will block the drain of the node until manually evicted.
- `LiveMigrateIfPossible` migrate the VM on eviction if live migration is possible, otherwise directly evict.
- `External` block the drain, track the eviction and notify an external controller.

`LiveMigrate` is the default behaviour with multiple worker nodes, `None` on single worker clusters.

For example:
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  virtualization:
    evictionStrategy: LiveMigrateIfPossible
```

### VM state storage class

the `spec.virtualization.vmStateStorageClass` field defines the [Kubernetes Storage Class](https://kubernetes.io/docs/concepts/storage/storage-classes/)
to be used for creating persistent state PVCs for VMs, used for example for persisting the state of the vTPM.
The value for this option is the desired storage class name. Example:
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  virtualization:
    vmStateStorageClass: "rook-cephfs"
```

### SMBIOS Configuration

Use `spec.virtualization.smbios.family` to set the SMBIOS Type 1 family string that virtual machines report to their
guest operating systems. This provides cluster-specific information, such as an environment identifier, without changing
individual virtual machine specifications or adding guest-side logic.

The `family` value overrides the family field in the cluster's SMBIOS deployment defaults. Other SMBIOS fields, such as
manufacturer, product, SKU, and version, keep their existing values. The value must contain at least one character. If
`family` is not set, HCO leaves the SMBIOS configuration unchanged.

Existing virtual machines report the SMBIOS data with which they were launched. Restart a virtual machine after
changing this field if its guest must observe the new value.

> **Caution**
>
> Some vendor drivers match hardware identifiers that include the SMBIOS family. Validate the value before changing it
> on clusters that use passthrough or GPU devices.

Example
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  virtualization:
    smbios:
      family: "production-cluster"
```

### Auto CPU limits

The `spec.virtualization.autoCPULimitNamespaceLabelSelector` field allows defining a namespace label for which VM pods
(virt-launcher) will have a CPU resource limit of 1 per vCPU.

This option allows defining namespace CPU quotas equal to the maximum total number of vCPU allowed in that namespace.

Example:
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  virtualization:
    resourceRequirements:
      autoCPULimitNamespaceLabelSelector:
        matchLabels:
          autocpulimit: "true"
```
In the example above, VM pods in namespaces that have the label "autocpulimit" set to "true" will have a CPU resource
limit of 1 per vCPU.
**Important note**: this setting is incompatible with a `vmiCPUAllocationRatio` of 1, since that configuration can lead
to VM pods using more than 1 CPU per vCPU.

### Virtual machine options

The `spec.virtualization.virtualMachineOptions` field holds the cluster level information regarding the virtual machine.
This defines the default behavior of some features related to the virtual machines.

- `DisableFreePageReporting`
  With freePageReporting the guest OS informs the hypervisor about pages which are not
  in use by the guest anymore. The hypervisor can use this information for freeing these pages.

  freePageReporting is an attribute that can be defined at [Memory balloon device](https://libvirt.org/formatdomain.html#memory-balloon-device)
  in libvirt. freePageReporting will NOT be enabled for the vmis which does not have the Memballoon driver,
  OR which are requesting any high performance components. A vmi is considered as high performance if one of the following is true:
  - the vmi requests a dedicated cpu.
  - the realtime flag is enabled.
  - the vmi requests hugepages.

  With `DisableFreePageReporting` freePageReporting will never be enabled in any vmi.
  `DisableFreePageReporting` is a boolean and freePageReporting is enabled by default (disableFreePageReporting=false).

- `disableSerialConsoleLog`
  DisableSerialConsoleLog disables logging the auto-attached default serial console.
  If not set, serial console logs will be written to a file in the virt-launcher pod and then streamed from a container named `guest-console-log` so that they can be consumed or aggregated according to the standard k8s logging architecture.
  VM logs streamed over the serial console contain really useful debug/troubleshooting info.
  The value can be individually overridden for each VM, not relevant if AutoattachSerialConsole is disabled for the VM.

> Caution
>
> If the serial console is used for interactive access, its output will also be streamed to the log system.
> Passwords are normally not echoed on the screen so they are not going to be collected on the logs.
> However, if you type by mistake a password for a command or if you have to pass it as a clear text parameter it will
> be written in the logs along with all other visible text.
>
> If you are inputting any data or commands that contain sensitive information please consider using SSH unless the
> serial console is absolutely necessary for troubleshooting.

`disableSerialConsoleLog` is a boolean, logging of serial console is disabled by default (disableSerialConsoleLog=false).

Example
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  virtualization:
    virtualMachineOptions:
      disableFreePageReporting: false
      disableSerialConsoleLog: true
```

#### Default RuntimeClass
User can specify a cluster-wide default RuntimeClass for VMIs pods: default RuntimeClass is set when vmi doesn't have
any specific RuntimeClass.

When vmi RuntimeClass is set, then vmi's RuntimeClass is preferred. When default RuntimeClass is not set and vmi's
RuntimeClass is not set too, RuntimeClass will not be configured on VMIs pods.

Default RuntimeClass can be changed when kubevirt is running, existing VMIs are not impacted till the next
restart or live-migration when they are eventually going to consume the new default RuntimeClass.
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  virtualization:
    virtualMachineOptions:
      defaultRuntimeClass: "myCustomRuntimeClass"
```

### KSM Configuration

The `spec.virtualization.ksmConfiguration` instructs on which nodes KSM will be enabled, exposing a `nodeLabelSelector`.
`nodeLabelSelector` is a [LabelSelector](https://github.com/kubernetes/apimachinery/blob/60180f072f73eafec72ef9f2c418a6bb1357d434/pkg/apis/meta/v1/types.go#L1195)
and defines the filter, based on the node labels. If a node's labels match the label selector term,
then on that node, KSM will be enabled.
> **NOTE**
> If `nodeLabelSelector` is nil KSM will not be enabled on any nodes.
> Empty `nodeLabelSelector` will enable KSM on every node.

Examples
- Enabling KSM on nodes in which the hostname is `node01` or `node03`:
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  virtualization:
    ksmConfiguration:
      nodeLabelSelector:
        matchExpressions:
        - key: kubernetes.io/hostname
          operator: In
          values:
          - node01
          - node03
```

- Enabling KSM on nodes with labels `kubevirt.io/first-label: true` **and** `kubevirt.io/second-label: true`:
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  virtualization:
    ksmConfiguration:
      nodeLabelSelector:
        matchLabels:
          kubevirt.io/first-label: "true"
          kubevirt.io/second-label: "true"
```

- Enabling KSM on every node:
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  virtualization:
    ksmConfiguration:
      nodeLabelSelector: {}
```

### ChangedBlockTrackingLabelSelectors configuration

Changed Block Tracking (CBT) is a feature that allows the creation of qcow2 metadata overlays for existing eligible disks in order to store bitmaps
that will be used to facilitate VM incremental backups, for more information, see: https://libvirt.org/kbase/internals/incremental-backup.html.
The `spec.virtualization.changedBlockTrackingLabelSelectors` configuration allows CBT opt-in by selecting VMs to enable the CBT incremental backup feature for.
`namespaceLabelSelector` is a [labelselector](https://github.com/kubernetes/apimachinery/blob/60180f072f73eafec72ef9f2c418a6bb1357d434/pkg/apis/meta/v1/types.go#l1195)
and defines the filter, based on the namespace labels. If a namespace's labels match the label selector term,
then the VMs in that namespace will become eligible for CBT post-restart.
`virtualMachineLabelSelector` is the same as `namespaceLabelSelector` except that it targets at the individual VM level.

examples
- enabling CBT on all VMs a namespace that has the `cbt` label:
```yaml
spec:
  virtualization:
    changedBlockTrackingLabelSelectors:
      namespaceLabelSelector:
        matchLabels:
          cbt: ""
```

- enabling CBT on all VMs in the cluster that have the `cbt: true` label:
```yaml
spec:
  virtualization:
    changedBlockTrackingLabelSelectors:
      virtualMachineLabelSelector:
        matchLabels:
          cbt: "true"
```

### Configure higher workload density
Cluster administrators can opt-in for higher VM workload density by configuring the memory overcommit percentage as
follows:
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  virtualization:
    higherWorkloadDensity:
      memoryOvercommitPercentage: <intValue> # i.e. 150, 200, default is 110
```
As an example, if the VM compute container requests 4Gi memory, then the corresponding VM guest OS will see `4Gi * 150 / 100 = 6Gi`.

**Note**: When updating the overcommit percentage, changes will apply to existing VM workloads only after a power cycle or after live-migration.

### Tune Kubevirt Rate Limits
Kubevirt API clients come with a token bucket rate limiter which avoids to congest the kube-apiserver bandwidth.
The rate limiters are configurable through `burst` and `Query Per Second (QPS)` parameters.
Whilst the rate limiter may avoid congestion, it may also limit the number of VMs that can be deployed in the cluster.
Therefore, HCO enables the feature `tuningPolicy` for allowing to tune the rate limiters parameters.
Currently, there are two profiles supported: `annotation` and `highBurst`.

#### Annotation Profile

The `tuningPolicy` profile `annotation` is intended for arbitrary `burst` and `QPS` values, i.e. the values are fully
configurable with the desired ones.
By using this profile, the user is responsible for setting the values more appropriated to its particular scenario.

> **_Note_:** If no `tuningPolicy` is configured or the `tuningPolicy` feature is not well configured, Kubevirt will use the
> [default](https://github.com/kubevirt/kubevirt/blob/a3e92eb499636cbab46763fbdd1dbccaca716c29/pkg/virt-config/virt-config.go#L78-L86) rate limiter values.

The `annotation` policy relies on the annotation `hco.kubevirt.io/tuningPolicy` to specify the desired values of `burst` and `QPS` parameters.
The structure of the annotation is the following one:

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
  annotations:
    hco.kubevirt.io/tuningPolicy: '{"qps":100,"burst":200}'
...
spec:
  virtualization:
    tuningPolicy: annotation
```

Where the values of `qps` and `burst` can be replaced by any desired value of `QPS` and `burst`, respectively.
For instance, in the above example the `QPS` parameter is set to 100 and the `burst` parameter is set to 200.
The annotation can be created with the following command:

```bash
kubectl annotate -n kubevirt-hyperconverged hco kubevirt-hyperconverged hco.kubevirt.io/tuningPolicy='{"qps":100,"burst":200}'
```

> **_Note_:**  HCO will not configure the rate limiters if both the annotation and the `spec.virtualization.tuningPolicy` are not populated correctly.
> Moreover, if `spec.tuningPolicy` is set but the annotation is not present, HCO will reject the changes in the HyperConverged CR.
> In case that the annotation is defined but the `spec.tuningPolicy` is not set, HCO will ignore the rate limit configurations.

The `tuningPolicy` feature can be enabled using the following patch:

```bash
kubectl patch -n kubevirt-hyperconverged hco kubevirt-hyperconverged --type=json -p='[{"op": "add", "path": "/spec/virtualization/tuningPolicy", "value": "annotation"}]'
```

> **_Note_**: the `HighBurst` profile that was deprecated in API v1beta1, was dropped in API v1, and is not supported.

### Role Aggregation Strategy

By default, KubeVirt aggregates its RBAC ClusterRoles (`kubevirt.io:admin`, `kubevirt.io:edit`, `kubevirt.io:view`) into
the corresponding Kubernetes default roles (`admin`, `edit`, `view`). This means that any user with the Kubernetes
`admin` role automatically gets permissions to manage KubeVirt resources.

The optional `spec.virtualization.roleAggregationStrategy` field allows cluster administrators to disable this
aggregation. When set to `Manual`, the `aggregate-to-*` labels on KubeVirt ClusterRoles are being set to `false`,
and administrators must explicitly create RoleBindings to grant access to KubeVirt resources. When set to
`AggregateToDefault` or left unset, the default aggregation behavior is preserved. Changes to this field can be made at
any time and are propagated to the KubeVirt CR at runtime.

This feature requires the `OptOutRoleAggregation` feature gate, which is automatically added to the KubeVirt CR when the
`roleAggregationStrategy` field is set in the HyperConverged custom resource.

The following example disables RBAC role aggregation:

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  virtualization:
    roleAggregationStrategy: Manual
```

To re-enable aggregation, set the field to `AggregateToDefault` or remove it entirely:

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  virtualization:
    roleAggregationStrategy: AggregateToDefault
```

### KubeVirt Live Update Configuration

In order to configure the live upgrade of virtual machines, you can set the optional
`spec.virtualization.liveUpdateConfiguration` object in the HyperConverged CR. See more details in the
[KubeVirt documentation](https://kubevirt.io/user-guide/compute/cpu_hotplug/#optional-set-maximum-sockets-or-hotplug-ratio).

The `spec.virtualization.liveUpdateConfiguration` field is with the same structure as the corresponding field in the
[KubeVirt CR](https://kubevirt.io/api-reference/main/definitions.html#_v1_liveupdateconfiguration).

The following example sets cluster configuration for hotplug ratio, max cpu socket and max guest size.

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  virtualization:
    liveUpdateConfiguration:
      maxHotplugRatio: 3
      maxCpuSockets: 2
      maxGuest: 2Gi
```

### Hypervisor Configurations

By default, KubeVirt uses KVM as its hypervisor. The `spec.virtualization.hypervisors` field allows cluster
administrators to specify an alternative hypervisor to use for running virtual machines. This is useful for environments
where a different hypervisor is available on the cluster nodes, such as Hyper-V Direct.

When `spec.virtualization.hypervisors` is set, the HyperConverged operator automatically enables the
`ConfigurableHypervisor` feature gate in the KubeVirt CR. If `spec.virtualization.hypervisors` is empty or not set, the
feature gate is not added and KubeVirt uses the default KVM hypervisor.

Currently, only a single hypervisor configuration is supported per cluster. The allowed values for the hypervisor
`name` are `kvm` and `hyperv-direct`.

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  virtualization:
    hypervisors:
    - name: "kvm"
```

**Note**: this feature is in Developer Preview.

**Graduation Status**: Alpha

## Storage Configurations
The `spec.storage` field contains all the configurations for storage.

### Filesystem Overhead

By default, when using DataVolumes with storage profiles (spec.storage is non-empty), the size of a Filesystem
PVC chosen is bigger, ensuring 5.5% of the space isn't used. This is to account for root reserved blocks as
well as to avoid reaching full capacity, as file systems often have degraded performance and perhaps weak
guarantees about the amount of space that can be fully occupied.

In case a larger or smaller padding is needed, for example if the root reservation is larger or the file
system recommends a larger percentage of the space should be unused for optimal performance, we can change
this tunable through the HCO CR.
This is possible to do as a global setting and per-storage class name.

Administrators can Override the storage class used for scratch space during transfer operations by setting the
`scratchSpaceStorageClass` field under the HyperConverged `spec.storage` field.

The scratch space storage class is determined in the following order:

value of scratchSpaceStorageClass, if that doesn't exist, use the default storage class, if there is no default storage
class, use the storage class of the DataVolume, if no storage class specified, use no storage class for scratch space

#### Filesystem Overhead Example

For example, if we want the 'nfs' storage class to not use any padding, and the global setting to be 10% instead,
we can add the following parts to the HCO spec:

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  storage:
    filesystemOverhead:
      global: "0.1"
      storageClass:
        nfs: "0"
```

### Storage Class for Scratch Space

Administrators can Override the storage class used for scratch space during transfer operations by setting the
`scratchSpaceStorageClass` field under the HyperConverged `spec.storage` field.

The scratch space storage class is determined in the following order:

value of scratchSpaceStorageClass, if that doesn't exist, use the default storage class, if there is no default storage
class, use the storage class of the DataVolume, if no storage class specified, use no storage class for scratch space

#### Storage Class for Scratch Space Example

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  storage:
    scratchSpaceStorageClass: my-storage-class
```

### Insecure Registries for Imported Data containerized Images
If there is a need to import data images from an insecure registry, these registries should be added to the
`insecureRegistries` field under the `storageImport` in the `HyperConverged`'s `spec.storage` field.

#### Insecure Registry Example
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  storage:
    storageImport:
      insecureRegistries:
      - "private-registry-example-1:5000"
      - "private-registry-example-2:5000"
```

### SCSI Persistent Reservation

The `spec.storage.persistentReservationConfiguration.enabled` field enables the reservation of a LUN through the
SCSI Persistent Reserve commands. This can be used to prevent data corruption if the disk is shared by multiple VMs.

The SCSI persistent reservation is handled by the qemu-pr-helper. When enabled, an additional container with the
qemu-pr-helper is deployed inside the virt-handler pod. Enabling or disabling this causes the redeployment of the
virt-handler pod.

#### Example: enabling SCSI persistent reservation

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  storage:
    persistentReservationConfiguration:
      enabled: true
```

**Migration from `persistentReservation` feature gate:** The deprecated `persistentReservation` feature gate is
replaced by `spec.storage.persistentReservationConfiguration.enabled`. If you previously used the feature gate,
set `enabled: true` to preserve the same behavior. When both are set, `enabled` takes precedence over the
deprecated feature gate.

## Security Configurations
The `spec.security` field contains all the configurations for security.

### Cert Rotation Configuration
You can configure certificate rotation parameters to influence the frequency of the rotation of the certificates needed
by a Kubevirt deployment.

All values must be 10 minutes in length or greater to avoid overloading the system, and should be expressed as strings
that comply with [golang's ParseDuration format](https://golang.org/pkg/time/#ParseDuration).
The value of `server.duration` should be less than the value of `ca.duration`.
The value of `renewBefore` should be less than the value of `server.duration`.

#### Cert Rotation Configuration Example
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
  namespace: kubevirt-hyperconverged
spec:
  security:
    certConfig:
      ca:
        duration: 48h0m0s
        renewBefore: 24h0m0s
      server:
        duration: 24h0m0s
        renewBefore: 12h0m0s
```

### Hyperconverged Kubevirt cluster-wide Crypto Policy API

Starting from OCP/OKD 4.6, a [cluster-wide API](https://github.com/openshift/enhancements/blob/master/enhancements/kube-apiserver/tls-config.md) is available for cluster administrators to set TLS profiles for
OCP/OKD core components.

HCO, as an OCP/OKD layered product, will follow along OCP/OKD crypto policy cluster-wide setting, and use the same
profile configured for the cluster’s control plane.

Configuration of a TLS security profile ensures that OCP/OKD, as well as HCO and its sibling operators and operands, use
cryptographic libraries that do not allow known insecure protocols, ciphers, or algorithms.

By default, on OCP/OKD, HCO will read the global configuration for TLS security profile of the APIServer, without
storing it in HCO CR, and will propagate the .spec.tlsSecurityProfile stanza to all underlying HCO managed custom
resources.

The value on the HCO CR can be used to override the cluster wide setting.

The TLS security profiles are based on [Mozilla Recommended Configurations](https://wiki.mozilla.org/Security/Server_Side_TLS):
* `Old` - intended for use with legacy clients of libraries; requires a minimum TLS version of 1.0
* `Intermediate` - the default profile for all components; requires a minimum TLS version of 1.2
* `Modern` - intended for use with clients that don’t need backward compatibility; requires a minimum TLS version of 1.3. Unsupported in OCP/OKD 4.8 and below.

`Custom` profile allows you to define the TLS version and ciphers to use. Use caution when using a `Custom` profile, because invalid configurations can cause problems or make the control plane unreachable.
With the `Custom` profile, the cipher list should be expressed according to OpenSSL names.

On plain k8s, where APIServer CR is not available, the default value will be `Intermediate`.

For example
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  security:
    tlsSecurityProfile:
      type: Modern
```

## Networking Configurations
The `spec.networking` field contains all the configurations for networking.

### Network Binding plugin
In order to set NetworkBinding, set it on HyperConverged CR under `spec.networking.networkBinding` field.

Default: empty map (no binding plugins).

#### Network Binding plugin example
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  networking:
    networkBinding:
      custom-binding1:
        sidecarImage: quay.io/custom-binding1-image
      custom-binding2:
        sidecarImage: quay.io/custom-binding2-image
        networkAttachmentDefinition: custom-binding2nad
```

### KubeMacPool MAC Address Range Configuration
Configure MAC address ranges for KubeMacPool, which automatically allocates MAC addresses to VM interfaces.

In order to set KubeMacPool MAC ranges, configure them on the HyperConverged CR under the
`spec.networking.kubeMacPoolConfiguration` field.

Default: If not configured, cluster-network-addons-operator will automatically choose a MAC address range with a random prefix.

The MAC address format should be `AA:BB:CC:DD:EE:FF` (colon-separated hexadecimal pairs).

#### KubeMacPool MAC Address Range Configuration example
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  networking:
    kubeMacPoolConfiguration:
      rangeStart: "AA:BB:CC:00:00:00"
      rangeEnd: "FD:FF:FF:FF:FF:FF"
```

**Note**: You must configure both `rangeStart` and `rangeEnd` together. Partial configuration (only one field) is not
supported, and will be rejected.

### Linux Bridge bridge-marker Health Probe Port
The `bridge-marker` DaemonSet, deployed by cluster-network-addons-operator, exposes a health probe endpoint on port `8081`
by default. Because it runs on the host network, this port may conflict with other workloads on the node, or may be
blocked by network policies.

To use a different port, set it on the HyperConverged CR under the
`spec.networking.linuxBridgeConfig.bridgeMarkerHealthProberPort` field. The valid range is 1024-65535.

Default: If not configured, the default port (`8081`) is used.

#### Linux Bridge bridge-marker Health Probe Port example
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  networking:
    linuxBridgeConfig:
      bridgeMarkerHealthProberPort: 9090
```

## Workload Sources Configurations
The `spec.workloadSources` field contains all the configurations for workload sources.

### Common templates namespace
User can specify namespace in which common templates will be deployed. This will override default `openshift` namespace.

#### Example
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  workloadSources:
    commonTemplatesNamespace: kubevirt
```

### Modify pre-defined (common) golden images
Golden images are root disk images for commonly used operating systems. HCO provides several pre-defined images, but it is
possible to modify them, if needed.

The list of all the golden images is available at the `status` field, under `dataImportCronTemplates` list. The
pre-defined images are not part of list in the `spec` field. The list in the status is a reference for modifications.
Add the image that requires modification to the list in the spec, and edit it.

The supported modifications are: disabling a specific image, and changing the `storage` field. Editing other fields will be ignored by HCO.

#### Disabling all pre-defined golden images

Set the `spec.workloadSources.enableCommonBootImageImport` to `false` in order to disable the common golden images in the cluster
(for instance to reduce logs noise on disconnected environments).
For additional information, see
here: https://github.com/kubevirt/community/blob/master/design-proposals/golden-image-delivery-and-update-pipeline.md

**Note**: `spec.workloadSources.enableCommonBootImageImport` is `true` by default.

Example:
```yaml
spec:
  workloadSources:
    enableCommonBootImageImport: false
```

#### Disabling a specific pre-defined golden image
To disable a golden image, add it to the `dataImportCronTemplates` field, under the `spec.workloadSources` field, with
the `dataimportcrontemplate.kubevirt.io/enable` annotation, with the value of `false`.

For example, disabling the fedora golden image:

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  workloadSources:
    dataImportCronTemplates:
    - metadata:
        name: fedora-image-cron
        annotations:
          dataimportcrontemplate.kubevirt.io/enable: 'false'
```

There is no need to copy the whole object, but only the relevant fields; i.e. the `metadata.name` field.

#### Modifying a pre-defined dataImportCronTemplate
It is possible to change the configuration of a pre-defined golden image by adding the common image to the
`dataImportCronTemplates` list in the `spec.workloadSources:` field. HCO will replace the existing spec object;
The `schedule` field is mandatory, and HCO will copy it from the pre-defined template if it is missing.

Copy the required dataImportCronTemplate object from the list in the `status` field (not including the `status`
field), and change or add the desired fields.

for example, set the storage class for centos8 golden image, and modify the source URL:

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  workloadSources:
    dataImportCronTemplates:
    - metadata:
        name: centos8
      spec:
        schedule: "0 */12 * * *"
        template:
          spec:
            source:
              registry:
                url: docker://my-private-registry/my-own-version-of-centos:8
            storage:
              resources:
                requests:
                  storage: 10Gi
                storageClassName: "some-non-default-storage-class"
        garbageCollect: Outdated
        managedDataSource: centos-stream8
```

#### Override the golden images namespace
To use another namespace for the pre-defined golden images, e.g. in order to hide them, set the
`spec.workloadSources.commonBootImageNamespace` field with the required namespace name.

The customized namespace is ignored for modified golden images.

```yaml
- metadata:
    name: kubevirt-hyperconverged
  spec:
    workloadSources:
      commonBootImageNamespace: custom-namespace-name
```

### Golden Images
#### Configure custom golden images
Golden images are root disk images for commonly used operating systems. HCO provides several common images, but it
is also possible to add custom golden images. For more details, see [the golden image documentation](https://github.com/kubevirt/community/blob/master/design-proposals/golden-image-delivery-and-update-pipeline.md).

To add a custom image, add a `DataImportCronTemplate` object to the `dataImportCronTemplates` under
the `HyperConverged`'s `spec.workloadSources` field.

See the [CDI document](https://github.com/kubevirt/containerized-data-importer/blob/main/doc/os-image-poll-and-update.md) for specific details about the `DataImportCronTemplate` fields.

**Note**: even if the `spec.workloadSources.enableCommonBootImageImport` field is set to `false`, it does not block the
custom golden images, but only the pre-defined ones.

##### Custom Golden Images example
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  workloadSources:
    dataImportCronTemplates:
    - metadata:
        name: custom-image1
      spec:
        schedule: "0 */12 * * *"
        template:
          spec:
            source:
              registry:
                url: docker://myprivateregistry/custom1:v8
        managedDataSource: custom1
        retentionPolicy: "All" # created DataVolumes and DataSources are retained when their DataImportCron is deleted (default behavior)
    - metadata:
        name: custom-image2
      spec:
        schedule: "1 */12 * * *"
        template:
          spec:
            source:
              registry:
                url: docker://myprivateregistry/custom2:v10
        managedDataSource: custom2
        retentionPolicy: "None" # created DataVolumes and DataSources are deleted when their DataImportCron is deleted
```

#### Golden Images in Heterogeneous Clusters
In heterogeneous clusters, where nodes have different CPU architectures, it is possible to use the same golden image, if
the boot image supports the the CPU architecture of the cluster nodes. For example, a golden image that supports both
`arm64` and `amd64` CPU architectures can be used on both types of nodes.

Notice that this feature is disabled by default. To activate the golden images support in heterogeneous clusters, set
the `spec.workloadSources.enableMultiArchBootImageImport` field in the HyperConverged CR, to `true`.

However, not activating this feature gate may cause virtual machine to fail to start on a node with a different CPU
architecture than the one of the golden image. If activating this feature is not an option, it is possible to use the
node selector to limit the workloads to run only on nodes with the desired architecture. It is possible to use the
`kubernetes.io/arch` node label to select the nodes with the desired architecture; See [Node Placement](#node-placement)
for more details about the workloads node selector.

The rest of the section assumes the feature gate is enabled.

##### Modifying a pre-defined Golden Image in Heterogeneous Cluster
When [modifying a pre-defined golden image](#modify-pre-defined-common-golden-images), if the change contains a change in the image
source; i.e. the image is not the same as the original pre-defined golden image, then the modified DataImportCronTemplate
object must be annotated with the `ssp.kubevirt.io/dict.architectures` annotation, with the value of a comma-separated
list of CPU architectures that the image supports.

For example, assume the following custom image support amd64 and arm64
```yaml
spec:
  workloadSources:
    enableMultiArchBootImageImport: true
    dataImportCronTemplates:
    - metadata:
        name: kubevirt-hyperconverged
        annotations:
          ssp.kubevirt.io/dict.architectures: "amd64,arm64"
      spec:
        schedule: "0 */12 * * *"
        template:
          spec:
            source:
              registry:
                url: docker://my-private-registry/my-own-version-of-centos:8
        managedDataSource: centos-stream8
```
If the image source is the same as the original pre-defined golden image, then the annotation is not required, and if it
exists, it will be ignored.

##### Adding a Custom Golden Image in Heterogeneous Cluster
When adding a custom golden image, the `DataImportCronTemplate` object must be annotated with the
`ssp.kubevirt.io/dict.architectures` annotation, with the value of a comma-separated list of CPU architectures that the
image supports, as explained above.

##### Troubleshooting and debugging
The HyperConverged CR `status` contains the new `nodeInfo` object with two fields:
* `controlPlaneArchitectures` contains a list of control plane node architectures.
* `workloadsArchitectures` contains a list of workloads node architectures.

The HyperConverged CR `status`, contains a list of `dataImportCronTemplates` that were created by HCO in the SSP CR.

In case where a DataImportCronTemplate that does not match to any node in the cluster, the `status`, this
DataImportCronTemplate object will not be added to the SSP CR, but it will be in the HyperConverged CR `status` field.
In this case, the specific DataImportCronTemplate staus will contain a condition to reflect this issue.

Each DataImportCronTemplate in the HyperConverged CR `status` field will contain the `originalSupportedArchitectures`
field, with the original list of CPU architectures that the image supports, as defined in the
`ssp.kubevirt.io/dict.architectures` of the DataImportCronTemplate object.

Below is an example of the HyperConverged CR `status` field, with a DataImportCronTemplate object that does not match
any node in the cluster, as reflected by the `Deployed` condition.
The original supported architectures are `someUnsupportedArch` and `otherUnsupportedArch`, as shown in the
`originalSupportedArchitectures` field, while the workloads node architectures are `amd64` and `arm64`, as shown in
the `nodeInfo.workloadsArchitectures` field.
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
...
status:
  dataImportCronTemplates:
    - metadata:
        annotations:
          cdi.kubevirt.io/storage.bind.immediate.requested: "true"
          ssp.kubevirt.io/dict.architectures: ""
        name: my-image
      spec:
        ...
      status:
        conditions:
          - lastTransitionTime: "2025-07-09T11:00:30Z"
            message: DataImportCronTemplate has no supported architectures for the current
              cluster
            reason: UnsupportedArchitectures
            status: "False"
            type: Deployed
        originalSupportedArchitectures: someUnsupportedArch,otherUnsupportedArch
    ...
  nodeInfo:
    controlPlaneArchitectures:
      - amd64
    workloadsArchitectures:
      - amd64
      - arm64
```

### KubeVirt Instance Type Configuration

The configuration of [instance type and preference related features](https://kubevirt.io/user-guide/user_workloads/instancetypes/) within KubeVirt can be configured through the
use of the `spec.workloadSources.instancetypeConfig` configurable. This field matches the field provided by the
[KubeVirt CR](https://kubevirt.io/api-reference/main/definitions.html#_v1_instancetypeconfiguration).

The following example configures an [InstancetypeReferencePolicy](https://kubevirt.io/user-guide/user_workloads/instancetypes/#instancetypereferencepolicy) of `expand`:

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  workloadSources:
    instancetypeConfig:
      referencePolicy: expand
```

### KubeVirt Common Instance Types Deployment Configuration

The configuration of [common instance types deployment](https://kubevirt.io/user-guide/user_workloads/deploy_common_instancetypes/) is held separately to the core instance type and preference
functionality within the [KubeVirt CR](https://kubevirt.io/api-reference/main/definitions.html#_v1_commoninstancetypesdeployment). This is mirrored in the HCO CR through the
`spec.workloadSources.commonInstancetypesDeployment` configurable.

The following example disables the deployment of common instance types within the cluster:

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  workloadSources:
    commonInstancetypesDeployment:
      enabled: false
```

## Observability Configurations
The `spec.observability` section filters which metrics, alerts, and recording
rules are published. It has no effect when the
[`deployObservabilityController` feature gate](#deployobservabilitycontroller-feature-gate)
is disabled.

Each allowlist field accepts:
- Not set or empty — allow all items
- `["none"]` — block all items
- `["item_a", "item_b"]` — allow only the listed items

Mixing `"none"` with other values is not allowed.

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  featureGates:
  - name: deployObservabilityController
  observability:
    workloads:
      allowedMetrics:
      - kubevirt_guest_device_driver_config_invalid
      - kubevirt_vmi_cpu_usage_seconds_total
    allowedAlerts:
    - VirtAPIDown
    - KubeVirtVMIExcessiveMigrations
    allowedRecordingRules:
    - kubevirt_vmi_phase_count
```

## Deployment Configurations
The `spec.deployment` field contains all the configurations for deployment.

### Node Placement
Kubernetes lets the cluster admin influence node placement in several ways, see
https://kubernetes.io/docs/concepts/scheduling-eviction/assign-pod-node/ for a general overview.

The HyperConverged Cluster's CR is the single entry point to let the cluster admin influence the placement of all the
pods directly and indirectly managed by the HyperConverged Cluster Operator.

The `spec.deployment.nodePlacements` field contains the `infra` and the `workload` fields, to configure the scheduling
of the infrastructure pods, and the workload pods, respectively.

The `spec.deployment.nodePlacements.infra` and the `spec.deployment.nodePlacements.workload` objects uses the same
structure, and contains the following fields:
* `nodeSelector` is the node selector applied to the relevant kind of pods. It specifies a map of key-value pairs: for
  the pod to be eligible to run on a node,	the node must have each of the indicated key-value pairs as labels 	(it can
  have additional labels as well). See https://kubernetes.io/docs/concepts/configuration/assign-pod-node/#nodeselector.
* `affinity` enables pod affinity/anti-affinity placement expanding the types of constraints
  that can be expressed with nodeSelector.
  affinity is going to be applied to the relevant kind of pods in parallel with nodeSelector
  See https://kubernetes.io/docs/concepts/scheduling-eviction/assign-pod-node/#affinity-and-anti-affinity.
* `tolerations` is a list of tolerations applied to the relevant kind of pods.
  See https://kubernetes.io/docs/concepts/configuration/taint-and-toleration/ for more info.

#### Operators placement
The HyperConverged Cluster Operator and the operators for its component are supposed to be deployed by the Operator
Lifecycle Manager (OLM).
Thus, the HyperConverged Cluster Operator is not going to directly influence its own placement but that should be
influenced by the OLM.
In OLM v0, The cluster admin indeed is allowed to influence the placement of the Pods directly created by the OLM
configuring a [nodeSelector](https://github.com/operator-framework/operator-lifecycle-manager/blob/master/doc/design/subscription-config.md#nodeselector) or [tolerations](https://github.com/operator-framework/operator-lifecycle-manager/blob/master/doc/design/subscription-config.md#tolerations) directly on the OLM subscription object. This is not supported
in OLM v1.

#### Node Placement Examples
* Place the infra resources on nodes labeled with "nodeType = infra", and workloads in nodes labeled with "nodeType = nested-virtualization", using node selector:
  ```yaml
  apiVersion: hco.kubevirt.io/v1
  kind: HyperConverged
  metadata:
    name: kubevirt-hyperconverged
    namespace: kubevirt-hyperconverged
  spec:
    deployment:
      nodePlacements:
        infra:
          nodeSelector:
            nodeType: infra
        workload:
          nodeSelector:
            nodeType: nested-virtualization
  ```

* Place the infra resources on nodes labeled with "nodeType = infra", and workloads in nodes labeled with
    "nodeType = nested-virtualization", preferring nodes with more than 8 CPUs, using affinity:
    ```yaml
    apiVersion: hco.kubevirt.io/v1
    kind: HyperConverged
    metadata:
      name: kubevirt-hyperconverged
      namespace: kubevirt-hyperconverged
    spec:
      deployment:
        nodePlacements:
          infra:
            affinity:
              nodeAffinity:
                requiredDuringSchedulingIgnoredDuringExecution:
                  nodeSelectorTerms:
                  - matchExpressions:
                    - key: nodeType
                      operator: In
                      values:
                      - infra
          workload:
            affinity:
              nodeAffinity:
                requiredDuringSchedulingIgnoredDuringExecution:
                  nodeSelectorTerms:
                  - matchExpressions:
                    - key: nodeType
                      operator: In
                      values:
                      - nested-virtualization
                preferredDuringSchedulingIgnoredDuringExecution:
                - weight: 1
                  preference:
                    matchExpressions:
                    - key: my-cloud.io/num-cpus
                      operator: gt
                      values:
                      - 8
    ```
* In this example, there are several nodes that are reserved for KubeVirt resources (e.g. VMs), already set with the
  `key=kubevirt:NoSchedule` taint. This taint prevents the scheduling of any pod to these nodes; the `tolerations` field in
  the example, allows KubeVirt workloads to be scheduled on these nodes, and that how we can dedicate nodes for KubeVirt
  workloads.
  ```yaml
   apiVersion: hco.kubevirt.io/v1
  kind: HyperConverged
  metadata:
    name: kubevirt-hyperconverged
    namespace: kubevirt-hyperconverged
  spec:
    deployment:
      nodePlacements:
        workload:
          tolerations:
          - key: "key"
            operator: "Equal"
            value: "kubevirt"
            effect: "NoSchedule"
  ```

### Log verbosity
Currently, logging verbosity is only supported for Kubevirt.

#### Kubevirt
In order to define logging verbosity for Kubevirt, it's possible to define per-component (e.g. `virt-handler`,
`virt-launcher`, etc) value, or per-node value. All the log verbosity definitions are optional and would automatically
set to a default value by Kubevirt if not value is defined. While there is no tight definition on the behavior for each
component and log verbosity value, the higher the log verbosity value is the higher the verbosity will get.

For example, the following can be configured on HyperConverged CR:
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  deployment:
    logVerbosityConfig:
      kubevirt:
        virtLauncher: 8
        virtHandler: 4
        virtController: 1
        nodeVerbosity:
          node01: 4
          node02: 3
```

All the values defined [here](https://kubevirt.io/api-reference/master/definitions.html#_v1_logverbosity)
can be applied.

#### Containerized data importer (CDI)
Different levels of verbosity are used in CDI to control the amount of information that is logged. The verbosity level
of logs in CDI can be adjusted using a dedicated field that affect all of its components.
This feature enables users to control the amount of detail displayed in logs, ranging from minimal to detailed debugging
information.

For example:
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  deployment:
    logVerbosityConfig:
      cdi: 3
```

The verbosity levels in CDI typically range from 1 to 3. Level 1 equates to essential log information, while level 3
delves into more detailed logging, providing higher verbosity.

### Workloads protection on uninstall

The `spec.deployment.uninstallStrategy` field defines how to proceed on uninstall when workloads (`VirtualMachines`,
`DataVolumes`) still exist:
- `BlockUninstallIfWorkloadsExist` will prevent the CR from being removed when workloads still exist.
BlockUninstallIfWorkloadsExist is the safest choice to protect your workloads from accidental data loss, so it's strongly advised.
- `RemoveWorkloads` will cause all the workloads to be cascading deleted on uninstallation.
**WARNING**: please notice that RemoveWorkloads will cause your workloads to be deleted as soon as this CR will be, even accidentally, deleted.
Please correctly consider the implications of this option before setting it.

`BlockUninstallIfWorkloadsExist` is the default behavior.

#### Workloads protection Example
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  deployment:
    uninstallStrategy: RemoveWorkloads
```

### Configure Application Aware Quota (AAQ)
To enable the AAQ support, set the `spec.deployment.applicationAwareConfig.enable` field to `true`.

To configure AAQ, set the fields of the `applicationAwareConfig` object in the HyperConverged resource's
`spec.deployment` field. The `applicationAwareConfig` object contains several fields:
* `vmiCalcConfigName` - determines how resource allocation will be done with ApplicationResourceQuota.
  Supported values are:
  * `VmiPodUsage` - calculates pod usage for VM-associated pods while concealing migration-specific resources.
  * `VirtualResources` - allocates resources for VM-associated pods, using the VM's RAM size for memory and CPU threads
     for processing.
  * `DedicatedVirtualResources` (default) - allocates resources for VM-associated pods, appending a /vm suffix to
     `requests/limits.cpu` and `requests/limits.memory`, derived from the VM's RAM size and CPU threads. Notably, it
     does not allocate resources for the standard `requests/limits.cpu` and `requests/limits.memory`.
  * `IgnoreVmiCalculator` - avoids allocating VM-associated pods differently from normal pods, maintaining uniform
     resource allocation.
    * `namespaceSelector` - determines in which namespaces AAQ's scheduling gate will be added to pods at creation time.
     This field follows the standard Kubernetes selector format.
* `allowApplicationAwareClusterResourceQuota` (default = false) - set to true, to allow creation and management of ClusterAppsResourceQuota

  **note**: this setting cause some performance cost. Only set to true if there is a good reason.

#### Limitations

Pods that set `.spec.nodeName` are not allowed to use in any namespace that AAQ is targeting.

#### Example
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  deployment:
    applicationAwareConfig:
      enable: true
      vmiCalcConfigName: "VmiPodUsage"
      namespaceSelector:
        matchLabels:
          some-label: "some-value"
      allowApplicationAwareClusterResourceQuota: true
```

**Note**: if a namespace selector is not being defined, AAQ would target namespaces with the `application-aware-quota/enable-gating` key.
It is also possible to target every namespace by defining an empty (non-nil) namespaceSelector as follows:
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  deployment:
    applicationAwareConfig:
      enable: true
      namespaceSelector: {}
```

### Allow access to the Virtual Machine's VNC Console
In order to allow access to the Virtual Machine's VNC Console, set the `spec.deployment.deployVmConsoleProxy` field to `true`.

SSP operator will deploy a proxy that provides the required access.

**Default**: `false`

#### Example
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  deployment:
    deployVmConsoleProxy: true
```

### Deploy Network Resources Injector
The Network Resources Injector is a webhook that injects network-related resource requests into pod specifications based on network annotations. It is critical for proper SR-IOV and other network resource management.

To control the deployment of the Network Resources Injector, set the `spec.deployment.deployNetworkResourcesInjector` field.

**Default**: `true`

**Note**: This component is mandatory for proper network resource management. Set this to `false` only if another instance is running elsewhere (e.g., under SR-IOV operator) to avoid conflicts, or if your system does not make use of multus with custom network resources.

#### Example
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  deployment:
    deployNetworkResourcesInjector: true
```

To disable the deployment (when running an external instance):
```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  deployment:
    deployNetworkResourcesInjector: false
```

## Configurations via Annotations

In addition to `featureGates` field in HyperConverged CR's spec, the user can set annotations in the HyperConverged CR
to unfold more configuration options.
**Warning:** Annotations are less formal means of cluster configuration and may be dropped without the same deprecation
process of a regular API, such as in the `spec` section.

### OvS Opt-In Annotation

Starting from HCO version 1.3.0, OvS CNI support is disabled by default on new installations.
In order to enable the deployment of OvS CNI DaemonSet on all _workload_ nodes, an annotation of `deployOVS: true` must
be set on HyperConverged CR.
It can be set while creating the HyperConverged custom resource during the initial deployment, or during run time.

* To enable OvS CNI on the cluster, the HyperConverged CR should be similar to:

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  annotations:
    deployOVS: "true"
...
```
* OvS CNI can also be enabled during run time of HCO, by annotating its CR:
```
kubectl annotate HyperConverged kubevirt-hyperconverged -n kubevirt-hyperconverged deployOVS=true --overwrite
```

If HCO was upgraded to 1.3.0 from a previous version, the annotation will be added as `true` and OvS will be deployed.
Subsequent upgrades to newer versions will preserve the state from previous version, i.e. OvS will be deployed in the upgraded version if and only if it was deployed in the previous one.

### jsonpatch Annotations
HCO enables users to modify the operand CRs directly using jsonpatch annotations in HyperConverged CR.
Modifications done to CRs using jsonpatch annotations won't be reconciled back by HCO to the opinionated defaults.
The following annotations are supported in the HyperConverged CR:
* `kubevirt.kubevirt.io/jsonpatch` - for [KubeVirt configurations](https://github.com/kubevirt/api)
* `containerizeddataimporter.kubevirt.io/jsonpatch` - for [CDI configurations](https://github.com/kubevirt/containerized-data-importer-api)
* `networkaddonsconfigs.kubevirt.io/jsonpatch` - for [CNAO](https://github.com/kubevirt/cluster-network-addons-operator) configurations
* `ssp.kubevirt.io/jsonpatch` - for [SSP](https://github.com/kubevirt/ssp-operator) configurations

The content of the annotation will be a json array of patch objects, as defined in [RFC6902](https://tools.ietf.org/html/rfc6902).

#### Examples

##### Allow Post-Copy Migrations
The user wants to set the KubeVirt CR’s `spec.configuration.migrations.allowPostCopy` field to `true`. In order to do that, the following annotation should be added to the HyperConverged CR:
```yaml
metadata:
  annotations:
    kubevirt.kubevirt.io/jsonpatch: |-
      [
        {
          "op": "add",
          "path": "/spec/configuration/migrations",
          "value": {"allowPostCopy": true}
        }
      ]
```

From CLI, it will be:
```bash
$ kubectl annotate --overwrite -n kubevirt-hyperconverged hco kubevirt-hyperconverged \
  kubevirt.kubevirt.io/jsonpatch='[{"op": "add", \
    "path": "/spec/configuration/migrations", \
    "value": {"allowPostCopy": true} }]'
hyperconverged.hco.kubevirt.io/kubevirt-hyperconverged annotated
$ kubectl get kubevirt -n kubevirt-hyperconverged kubevirt-kubevirt-hyperconverged -o json \
  | jq '.spec.configuration.migrations.allowPostCopy'
true
$ kubectl annotate --overwrite -n kubevirt-hyperconverged hco kubevirt-hyperconverged \
  kubevirt.kubevirt.io/jsonpatch='[{"op": "add", \
    "path": "/spec/configuration/migrations", \
    "value": {"allowPostCopy": false} }]'
hyperconverged.hco.kubevirt.io/kubevirt-hyperconverged annotated
$ kubectl get kubevirt -n kubevirt-hyperconverged kubevirt-kubevirt-hyperconverged -o json \
  | jq '.spec.configuration.migrations.allowPostCopy'
false
$ kubectl get hco -n kubevirt-hyperconverged  kubevirt-hyperconverged -o json \
  | jq '.status.conditions[] | select(.type == "TaintedConfiguration")'
{
  "lastHeartbeatTime": "2021-03-24T17:25:49Z",
  "lastTransitionTime": "2021-03-24T11:33:11Z",
  "message": "Unsupported feature was activated via an HCO annotation",
  "reason": "UnsupportedFeatureAnnotation",
  "status": "True",
  "type": "TaintedConfiguration"
}
```

##### Kubevirt Feature Gates
The user wants to enable experimental Kubevirt features
```yaml
metadata:
  annotations:
    kubevirt.kubevirt.io/jsonpatch: |-
      [
        {
          "op":"add",
          "path":"/spec/configuration/developerConfiguration/featureGates/-",
          "value":"CPUManager"
        }
      ]
```

##### Virt-handler Customization
The user wants to forcefully customize virt-handler configuration by setting custom values under `/spec/customizeComponents/patches` or the KV CR. In order to do that, the following annotation should be added to the HyperConverged CR:
```yaml
metadata:
  annotations:
    kubevirt.kubevirt.io/jsonpatch: |-
      [
        {
          "op": "add",
          "path": "/spec/customizeComponents/patches",
          "value": [{
              "patch": "[{\"op\":\"add\",\"path\":\"/spec/template/spec/containers/0/command/-\",\"value\":\"--max-devices=250\"}]",
              "resourceName": "virt-handler",
              "resourceType": "Daemonset",
              "type": "json"
          }]
        }
      ]
```
##### Modify DataVolume Upload URL
The user wants to override the default URL used when uploading to a DataVolume, by setting the CDI CR's `spec.config.uploadProxyURLOverride` to `myproxy.example.com`. In order to do that, the following annotation should be added to the HyperConverged CR:
```yaml
metadata:
  annotations:
    containerizeddataimporter.kubevirt.io/jsonpatch: |-
      [
        {
          "op": "add",
          "path": "/spec/config/uploadProxyURLOverride",
          "value": "myproxy.example.com"
        }
      ]
```

##### Alter the tlsSecurityProfile of a single component
You can potentially alter tlsSecurityProfile of a single component, please be aware that a bad configuration could potentially break the cluster.
Please notice that the old/intermediate/modern/custom stanza that you don't need should be explicitly set to `null` as part of the json-patch.
Please notice that Kubevirt uses a different structure.
```bash
kubectl annotate --overwrite -n kubevirt-hyperconverged hco kubevirt-hyperconverged 'containerizeddataimporter.kubevirt.io/jsonpatch=[{"op": "replace", "path": "/spec/config/tlsSecurityProfile", "value": {"old":{}, "type": "Old", "intermediate": null, "modern": null, "custom": null  }}]'
kubectl annotate --overwrite -n kubevirt-hyperconverged hco kubevirt-hyperconverged 'networkaddonsconfigs.kubevirt.io/jsonpatch=[{"op": "replace","path": "/spec/tlsSecurityProfile", "value": {"old":{}, "type": "Old", "intermediate": null, "modern": null, "custom": null  }}]'
kubectl annotate --overwrite -n kubevirt-hyperconverged hco kubevirt-hyperconverged 'kubevirt.kubevirt.io/jsonpatch=[{"op": "replace","path": "/spec/configuration/tlsConfiguration", "value": {"ciphers": ["TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256", "TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256", "TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384", "TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384", "TLS_ECDHE_ECDSA_WITH_CHACHA20_POLY1305_SHA256", "TLS_ECDHE_RSA_WITH_CHACHA20_POLY1305_SHA256", "TLS_ECDHE_ECDSA_WITH_AES_128_CBC_SHA256", "TLS_ECDHE_RSA_WITH_AES_128_CBC_SHA256", "TLS_ECDHE_ECDSA_WITH_AES_128_CBC_SHA", "TLS_ECDHE_RSA_WITH_AES_128_CBC_SHA", "TLS_ECDHE_ECDSA_WITH_AES_256_CBC_SHA", "TLS_ECDHE_RSA_WITH_AES_256_CBC_SHA", "TLS_RSA_WITH_AES_128_GCM_SHA256", "TLS_RSA_WITH_AES_256_GCM_SHA384", "TLS_RSA_WITH_AES_128_CBC_SHA256", "TLS_RSA_WITH_AES_128_CBC_SHA", "TLS_RSA_WITH_AES_256_CBC_SHA", "TLS_RSA_WITH_3DES_EDE_CBC_SHA"], "minTLSVersion": "VersionTLS10" }}]'
```

##### Disable KubeMacPool
If KubeMacPool is buggy on your cluster and you do not immediately need it you can configure CNAO to not deploy it.
```bash
kubectl annotate --overwrite -n kubevirt-hyperconverged hco kubevirt-hyperconverged 'networkaddonsconfigs.kubevirt.io/jsonpatch=[{"op": "replace","path": "/spec/kubeMacPool","value": null}]'
```

**_Note:_** The full configurations options for Kubevirt, CDI and CNAO which are available on the cluster, can be explored by using `kubectl explain <resource name>.spec`. For example:
```bash
$ kubectl explain kv.spec
KIND:     KubeVirt
VERSION:  kubevirt.io/v1

RESOURCE: spec <Object>

DESCRIPTION:
     <empty>

FIELDS:
   certificateRotateStrategy	<Object>

   configuration	<Object>
     holds kubevirt configurations. same as the virt-configMap

   customizeComponents	<Object>

   imagePullPolicy	<string>
     The ImagePullPolicy to use.

   imageRegistry	<string>
     The image registry to pull the container images from Defaults to the same
     registry the operator's container image is pulled from.

  <truncated>
```

To inspect lower-level objects under `spec`, they can be specified in `kubectl explain`, recursively. e.g.
```bash
$ kubectl explain kv.spec.configuration.network
KIND:     KubeVirt
VERSION:  kubevirt.io/v1

RESOURCE: network <Object>

DESCRIPTION:
     NetworkConfiguration holds network options

FIELDS:
   defaultNetworkInterface	<string>

   permitBridgeInterfaceOnPodNetwork	<boolean>

   permitSlirpInterface	<boolean>
```

* To explore kubevirt configuration options, use `kubectl explain kv.spec`
* To explore CDI configuration options, use `kubectl explain cdi.spec`
* To explore CNAO configuration options, use `kubectl explain networkaddonsconfig.spec`
* To explore SSP configuration options, use `kubectl explain ssp.spec`

### WARNING
Using the jsonpatch annotation feature incorrectly might lead to unexpected results and could potentially render the Kubevirt-Hyperconverged system unstable.
The jsonpatch annotation feature is particularly dangerous when upgrading Kubevirt-Hyperconverged, as the structure or the semantics of the underlying components' CR might be changed. Please remove any jsonpatch annotation usage prior the upgrade, to avoid any potential issues.
**USE WITH CAUTION!**

As the usage of the jsonpatch annotation is not safe, the HyperConverged Cluster Operator will count the number of these
modifications in a metric named kubevirt_hco_unsafe_modifications.
if the counter is not zero, an alert named
`UnsupportedHCOModification` will be eventually fired:
```
Labels
    alertname=UnsupportedHCOModification
    annotation_name="kubevirt.kubevirt.io/jsonpatch"
    severity=info
```

## Kube Descheduler integration
A [Descheduler](https://github.com/kubernetes-sigs/descheduler) is a Kubernetes application that causes the control plane to re-arrange the workloads in a better way.
It operates every pre-defined period and goes back to sleep after it had performed its job.

The descheduler uses the Kubernetes [eviction API](https://kubernetes.io/docs/concepts/scheduling-eviction/api-eviction/) to evict pods, and receives feedback from `kube-api` whether the eviction request was granted or not.
On the other side, in order to keep VM live and trigger live-migration, KubeVirt handles eviction requests in a custom way and unfortunately a live migration takes time.
So from the descheduler's point of view, `virt-launcher` pods fail to be evicted, but they actually migrating to another node in background.
The descheduler notes the failure to evict the `virt-launcher` pod and keeps trying to evict other pods, typically resulting in it attempting to evict substantially all `virt-launcher` pods from the node triggering a migration storm.
In other words, the way KubeVirt handles eviction requests causes the descheduler to make wrong decisions and take wrong actions that could destabilize the cluster.
Using the descheduler operator with the `LowNodeUtilization` strategy results in unstable/oscillatory behavior if the descheduler is used in this way to migrate VMs.
To correctly handle the special case of `VM` pod evicted triggering a live migration to another node, the `Kube Descheduler Operator` introduced a `profileCustomizations` named `devEnableEvictionsInBackground`
which is currently considered an `alpha` [feature](https://github.com/kubernetes-sigs/descheduler/tree/master/keps/1397-evictions-in-background) on `Kube Descheduler Operator` side.
to prevent unexpected behaviours, if the `Kube Descheduler Operator` is installed and configured alongside `HCO`, `HCO` will check its configuration looking for the presence of `devEnableEvictionsInBackground` `profileCustomizations` eventually
suggesting to the cluster admin to fix the configuration of the `Kube Descheduler Operator` via an `alert` and its linked `runbook`.

In order to fix the configuration of the `Kube Descheduler Operator` to be suitable also for the KubeVirt use case,
something like:
```yaml
apiVersion: operator.openshift.io/v1
kind: KubeDescheduler
metadata:
  name: cluster
  namespace: openshift-kube-descheduler-operator
spec:
  profileCustomizations:
    devEnableEvictionsInBackground: true
```
should be merged in its configuration.

## nvidiaAIE Feature Gate

Enable `nvidiaAIE` to use the NVIDIA Accelerated Infrastructure Enablement
(AIE) launcher and its required KubeVirt hardware configuration:

```yaml
apiVersion: hco.kubevirt.io/v1
kind: HyperConverged
metadata:
  name: kubevirt-hyperconverged
spec:
  featureGates:
    - name: nvidiaAIE
      state: Enabled
```

This setting selects the NVIDIA AIE launcher for every newly created VM launcher
Pod across workload namespaces. Enable it only when all workloads should use
that launcher. Existing running Pods retain their image until recreated.
Configure required node selectors and affinity on the VM specification.

Enabling this integration also enables the KubeVirt `GraceIOVirtualization`,
`IOMMUFD`, and `PCINUMAAwareTopology` feature gates. GPU provisioning and host
preparation remain prerequisites. An installation without the AIE launcher image
rejects attempts to enable this feature.

Set the gate's state to `Disabled` to stop selecting the NVIDIA launcher for new
Pods. Existing running Pods retain their image until recreated.

The former `hco.kubevirt.io/deployAIE` annotation is ignored. When upgrading,
replace it with the `nvidiaAIE` feature gate in the v1 API to enable AIE.

On upgrade, the old AIE webhook configuration and
`kubevirt-aie-launcher-config` ConfigMap are removed. Transfer any required
placement constraints from the old rules to VM specifications before upgrading.
Launcher image selection may be briefly interrupted during the upgrade.

**Graduation Status**: Alpha (Developer Preview).

**Default**: `Disabled`.

## AWS workload identity for virtual machines

On OpenShift AWS clusters with the ContainerPathVolumes feature gate enabled,
HCO deploys the cloud identity policy by default. To opt a VM in, set
`cloud-identity.kubevirt.io/inject: "true"` in `spec.template.metadata.labels`
and select a ServiceAccount using `spec.template.spec.serviceAccountName`.
The ServiceAccount must be in the VM namespace and have a nonempty
`eks.amazonaws.com/role-arn` annotation. A ServiceAccount volume can also
select the account. With neither form specified, the launcher uses `default`.

When a new VMI is created, the policy exposes the AWS token directory as a
read-only virtiofs filesystem named `cloud-identity-token`. Inside a Linux guest:

```sh
mkdir -p /mnt/aws-identity
mount -t virtiofs -o ro cloud-identity-token /mnt/aws-identity
```

The token is available at `/mnt/aws-identity/token`. Configure the guest
application with its role ARN and token file. Existing shares take precedence.
If the AWS webhook does not mount the expected directory in the launcher pod
after injection, guest startup may be blocked.

Disabling the ContainerPathVolumes feature gate removes the policy and its binding.
Running guests retain their shares until their VMIs are replaced.
