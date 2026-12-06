package tests_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	configv1 "github.com/openshift/api/config/v1"
	admissionv1 "k8s.io/api/admissionregistration/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	kv "kubevirt.io/api/core/v1"

	"github.com/kubevirt/hyperconverged-cluster-operator/pkg/cloudidentity"
	tests "github.com/kubevirt/hyperconverged-cluster-operator/tests/func-tests"
)

const cloudIdentityPolicyName = "hco-cloud-identity"

var _ = Describe("Cloud identity", Serial, Label(tests.OpenshiftLabel, "OPENSHIFT_AWS_ONLY", "CloudIdentity"), func() {
	tests.FlagParse()
	It("exposes the AWS token to opted-in guests and honors the cluster opt-out", func(ctx SpecContext) {
		cli := tests.GetControllerRuntimeClient()
		openshift, err := tests.IsOpenShift(ctx, cli)
		Expect(err).NotTo(HaveOccurred())
		Expect(openshift).To(BeTrue())
		infra := &configv1.Infrastructure{}
		Expect(cli.Get(ctx, client.ObjectKey{Name: "cluster"}, infra)).To(Succeed())
		Expect(infra.Status.PlatformStatus).NotTo(BeNil())
		Expect(infra.Status.PlatformStatus.Type).To(Equal(configv1.AWSPlatformType))
		hc, err := tests.GetHCO(ctx, cli)
		Expect(err).NotTo(HaveOccurred())
		Expect(hc.Spec.FeatureGates.IsEnabled("ContainerPathVolumes")).To(BeTrue())
		original, err := json.Marshal(hc.Spec.Deployment.DeployCloudIdentityPolicy)
		Expect(err).NotTo(HaveOccurred())
		patchPreference := func(ctx context.Context, value string) {
			tests.PatchMergeHCO(ctx, cli, fmt.Appendf(nil, `{"spec":{"deployment":{"deployCloudIdentityPolicy":%s}}}`, value))
		}
		DeferCleanup(func(ctx SpecContext) { patchPreference(ctx, string(original)) })
		patchPreference(ctx, "null")
		policyKey := client.ObjectKey{Name: cloudIdentityPolicyName}
		bindingKey := client.ObjectKey{Name: cloudIdentityPolicyName + "-binding"}
		Eventually(ctx, func(g Gomega) {
			g.Expect(cli.Get(ctx, policyKey, &admissionv1.MutatingAdmissionPolicy{})).To(Succeed())
			g.Expect(cli.Get(ctx, bindingKey, &admissionv1.MutatingAdmissionPolicyBinding{})).To(Succeed())
		}, 5*time.Minute, 2*time.Second).Should(Succeed())

		ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{GenerateName: "hco-cloud-identity-"}}
		Expect(cli.Create(ctx, ns)).To(Succeed())
		DeferCleanup(func(ctx SpecContext) { Expect(client.IgnoreNotFound(cli.Delete(ctx, ns))).To(Succeed()) })
		account := &corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: "identity", Namespace: ns.Name, Annotations: map[string]string{cloudidentity.RoleAnnotation: "arn:aws:iam::123456789012:role/fake"}}}
		Expect(cli.Create(ctx, account)).To(Succeed())
		empty := &corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: "unannotated", Namespace: ns.Name}}
		Expect(cli.Create(ctx, empty)).To(Succeed())
		newVMI := func(name, sa string, optIn bool) *kv.VirtualMachineInstance {
			vmi := &kv.VirtualMachineInstance{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns.Name}}
			vmi.Spec.ServiceAccountName = sa
			vmi.Spec.Domain.Resources.Requests = corev1.ResourceList{corev1.ResourceMemory: resource.MustParse("256Mi")}
			if optIn {
				vmi.Labels = map[string]string{cloudidentity.InjectLabel: "true"}
			}
			return vmi
		}
		hasVolume := func(vmi *kv.VirtualMachineInstance) bool {
			return slices.ContainsFunc(vmi.Spec.Volumes, func(v kv.Volume) bool { return v.Name == cloudidentity.VolumeName && v.ContainerPath != nil })
		}
		hasFilesystem := func(vmi *kv.VirtualMachineInstance) bool {
			return slices.ContainsFunc(vmi.Spec.Domain.Devices.Filesystems, func(f kv.Filesystem) bool { return f.Name == cloudidentity.VolumeName && f.Virtiofs != nil })
		}
		Eventually(ctx, func(g Gomega) {
			vmi := newVMI("admission-probe", account.Name, true)
			g.Expect(cli.Create(ctx, vmi, client.DryRunAll)).To(Succeed())
			g.Expect(hasVolume(vmi)).To(BeTrue())
			g.Expect(hasFilesystem(vmi)).To(BeTrue())
		}, 2*time.Minute, time.Second).Should(Succeed())
		for _, vmi := range []*kv.VirtualMachineInstance{newVMI("unlabeled", account.Name, false), newVMI("unannotated", empty.Name, true), newVMI("missing", "missing", true)} {
			Expect(cli.Create(ctx, vmi, client.DryRunAll)).To(Succeed())
			Expect(hasVolume(vmi)).To(BeFalse())
			Expect(hasFilesystem(vmi)).To(BeFalse())
		}

		By("resolving an annotated ServiceAccount selected through a volume")
		legacy := newVMI("legacy", "", true)
		legacy.Spec.Volumes = []kv.Volume{{Name: "account", VolumeSource: kv.VolumeSource{
			ServiceAccount: &kv.ServiceAccountVolumeSource{ServiceAccountName: account.Name},
		}}}
		legacy.Spec.Domain.Devices.Disks = []kv.Disk{{Name: "account", DiskDevice: kv.DiskDevice{Disk: &kv.DiskTarget{Bus: kv.DiskBusVirtio}}}}
		Expect(cli.Create(ctx, legacy, client.DryRunAll)).To(Succeed())
		Expect(hasVolume(legacy)).To(BeTrue())
		Expect(hasFilesystem(legacy)).To(BeTrue())

		By("respecting an existing token share with a user-selected mount tag")
		existing := newVMI("existing-share", account.Name, true)
		existing.Spec.Volumes = []kv.Volume{{Name: "user-token", VolumeSource: kv.VolumeSource{
			ContainerPath: &kv.ContainerPathVolumeSource{Path: cloudidentity.TokenDirectory + "/", ReadOnly: new(true)},
		}}}
		existing.Spec.Domain.Devices.Filesystems = []kv.Filesystem{{Name: "user-token", Virtiofs: &kv.FilesystemVirtiofs{}}}
		Expect(cli.Create(ctx, existing, client.DryRunAll)).To(Succeed())
		Expect(hasVolume(existing)).To(BeFalse())
		Expect(hasFilesystem(existing)).To(BeFalse())

		vm := cloudIdentityGuest(newVMI("token-reader", account.Name, true))
		Expect(cli.Create(ctx, vm)).To(Succeed())
		var podName string
		Eventually(ctx, func(g Gomega) {
			vmi := &kv.VirtualMachineInstance{}
			g.Expect(cli.Get(ctx, client.ObjectKeyFromObject(vm), vmi)).To(Succeed())
			g.Expect(hasVolume(vmi)).To(BeTrue())
			g.Expect(hasFilesystem(vmi)).To(BeTrue())
			pods := &corev1.PodList{}
			g.Expect(cli.List(ctx, pods, client.InNamespace(ns.Name), client.MatchingLabels{kv.CreatedByLabel: string(vmi.UID)})).To(Succeed())
			g.Expect(pods.Items).To(HaveLen(1))
			p := &pods.Items[0]
			sidecar := func(c corev1.Container) bool { return c.Name == "virtiofs-"+cloudidentity.VolumeName }
			g.Expect(slices.ContainsFunc(p.Spec.Containers, sidecar) || slices.ContainsFunc(p.Spec.InitContainers, sidecar)).To(BeTrue())
			podName = p.Name
		}, 5*time.Minute, 2*time.Second).Should(Succeed())

		By("reading the token inside the guest without printing it")
		Eventually(ctx, func() (bool, error) {
			data, err := tests.GetK8sClientSet().CoreV1().Pods(ns.Name).GetLogs(podName, &corev1.PodLogOptions{Container: "guest-console-log", LimitBytes: new(int64(256 * 1024))}).DoRaw(ctx)
			return bytes.Contains(data, []byte("HCO_TOKEN_READ_OK")), err
		}, 10*time.Minute, 5*time.Second).Should(BeTrue())

		Expect(cli.Get(ctx, client.ObjectKeyFromObject(vm), vm)).To(Succeed())
		Expect(vm.Status.Conditions).NotTo(ContainElement(HaveField("Type", kv.VirtualMachineRestartRequired)))
		patchPreference(ctx, "false")
		Eventually(ctx, func(g Gomega) {
			g.Expect(apierrors.IsNotFound(cli.Get(ctx, policyKey, &admissionv1.MutatingAdmissionPolicy{}))).To(BeTrue())
			g.Expect(apierrors.IsNotFound(cli.Get(ctx, bindingKey, &admissionv1.MutatingAdmissionPolicyBinding{}))).To(BeTrue())
		}, 2*time.Minute, time.Second).Should(Succeed())
	})
})

func cloudIdentityGuest(vmi *kv.VirtualMachineInstance) *kv.VirtualMachine {
	vmi.Spec.Domain.Resources.Requests[corev1.ResourceMemory] = resource.MustParse("1Gi")
	vmi.Spec.Domain.Devices.LogSerialConsole = new(true)
	const readToken = "#!/bin/sh\nset -eu\nmkdir -p /mnt/identity\nmount -t virtiofs -o ro " + cloudidentity.VolumeName + " /mnt/identity\ntest -s /mnt/identity/token\nhead -c 1 /mnt/identity/token >/dev/null\nprintf 'HCO_TOKEN_%s\\n' READ_OK >/dev/console\n"
	vmi.Spec.Volumes = []kv.Volume{
		{Name: "root", VolumeSource: kv.VolumeSource{ContainerDisk: &kv.ContainerDiskSource{Image: "quay.io/containerdisks/centos-stream:9"}}},
		{Name: "cloudinit", VolumeSource: kv.VolumeSource{CloudInitNoCloud: &kv.CloudInitNoCloudSource{UserData: readToken}}},
	}
	for _, v := range vmi.Spec.Volumes {
		vmi.Spec.Domain.Devices.Disks = append(vmi.Spec.Domain.Devices.Disks, kv.Disk{Name: v.Name, DiskDevice: kv.DiskDevice{Disk: &kv.DiskTarget{Bus: kv.DiskBusVirtio}}})
	}
	return &kv.VirtualMachine{ObjectMeta: metav1.ObjectMeta{Name: vmi.Name, Namespace: vmi.Namespace}, Spec: kv.VirtualMachineSpec{
		RunStrategy: new(kv.RunStrategyAlways), Template: &kv.VirtualMachineInstanceTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: vmi.Labels}, Spec: vmi.Spec},
	}}
}
