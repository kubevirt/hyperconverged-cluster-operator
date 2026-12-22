package tests_test

import (
	"context"
	"fmt"
	"slices"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	configv1 "github.com/openshift/api/config/v1"
	admissionv1 "k8s.io/api/admissionregistration/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"sigs.k8s.io/controller-runtime/pkg/client"

	kv "kubevirt.io/api/core/v1"

	"github.com/kubevirt/hyperconverged-cluster-operator/pkg/cloudidentity"
	tests "github.com/kubevirt/hyperconverged-cluster-operator/tests/func-tests"
)

const (
	cloudIdentityPolicyName = "hco-cloud-identity"
	awsLabelError           = "cloud identity requires OpenShift on AWS; use the !OPENSHIFT_AWS_ONLY label filter on other platforms"

	volumeMissingMessage     = `the "` + cloudidentity.VolumeName + `" volume is missing from the VMI`
	fileSystemMissingMessage = `the "` + cloudidentity.VolumeName + `" fileSystem is missing from the VMI`

	volumeExistsMessage     = `the "` + cloudidentity.VolumeName + `" volume exists in the VMI, but it shouldn't'`
	fileSystemExistsMessage = `the "` + cloudidentity.VolumeName + `" fileSystem exists in the VMI, but it shouldn't'`
)

var _ = Describe("Cloud identity", Serial, Ordered, Label(tests.OpenshiftLabel, "OPENSHIFT_AWS_ONLY", "CloudIdentity"), func() {
	const (
		validSAName = "identity"
		emptySAName = "unannotated"
	)

	tests.FlagParse()

	var (
		cli              client.Client
		k8sCli           *kubernetes.Clientset
		ns               *corev1.Namespace
		validSA, emptySA *corev1.ServiceAccount
	)

	newVMI := func(name, saName string, optIn bool) *kv.VirtualMachineInstance {
		vmi := &kv.VirtualMachineInstance{Name: name, Namespace: ns.Name}
		vmi.Spec.ServiceAccountName = saName
		vmi.Spec.Domain.Resources.Requests = corev1.ResourceList{corev1.ResourceMemory: resource.MustParse("256Mi")}
		if optIn {
			vmi.Labels = map[string]string{cloudidentity.InjectLabel: "true"}
		}
		return vmi
	}

	hasVolume := func(vmi *kv.VirtualMachineInstance) bool {
		return slices.ContainsFunc(vmi.Spec.Volumes, func(v kv.Volume) bool {
			return v.Name == cloudidentity.VolumeName && v.ContainerPath != nil
		})
	}

	hasFilesystem := func(vmi *kv.VirtualMachineInstance) bool {
		return slices.ContainsFunc(vmi.Spec.Domain.Devices.Filesystems, func(f kv.Filesystem) bool {
			return f.Name == cloudidentity.VolumeName && f.Virtiofs != nil
		})
	}

	BeforeAll(func(ctx SpecContext) {
		cli = tests.GetControllerRuntimeClient()
		k8sCli = tests.GetK8sClientSet()

		tests.FailIfNotOpenShift(ctx, cli, "cloud identity")

		Expect(getCloudPlatform(ctx, cli)).To(Succeed(), awsLabelError)

		hc, err := tests.GetHCO(ctx, cli)
		Expect(err).NotTo(HaveOccurred())

		origFG := hc.Spec.FeatureGates.IsEnabled(cloudidentity.ContainerPathVolumes)
		DeferCleanup(func(ctx SpecContext) {
			if !origFG {
				Expect(tests.DisableFG(ctx, cli, cloudidentity.ContainerPathVolumes)).To(Succeed())
			}
		})

		if !origFG {
			Expect(tests.EnableFG(ctx, cli, cloudidentity.ContainerPathVolumes)).To(Succeed())
		}

		ns = &corev1.Namespace{GenerateName: "hco-cloud-identity-"}
		ns, err = k8sCli.CoreV1().Namespaces().Create(ctx, ns, metav1.CreateOptions{})
		Expect(err).NotTo(HaveOccurred())

		validSA = &corev1.ServiceAccount{Name: validSAName, Namespace: ns.Name, Annotations: map[string]string{cloudidentity.RoleAnnotation: "arn:aws:iam::123456789012:role/fake"}}
		emptySA = &corev1.ServiceAccount{Name: emptySAName, Namespace: ns.Name}

		DeferCleanup(func(ctx SpecContext) {
			Expect(
				client.IgnoreNotFound(
					k8sCli.CoreV1().ServiceAccounts(ns.Name).Delete(ctx, validSA.Name, metav1.DeleteOptions{}),
				),
			).To(Succeed())

			Expect(
				client.IgnoreNotFound(
					k8sCli.CoreV1().ServiceAccounts(ns.Name).Delete(ctx, emptySA.Name, metav1.DeleteOptions{}),
				),
			).To(Succeed())

			Expect(
				client.IgnoreNotFound(
					k8sCli.CoreV1().Namespaces().Delete(ctx, ns.Name, metav1.DeleteOptions{}),
				),
			).To(Succeed())
		})

		validSA, err = k8sCli.CoreV1().ServiceAccounts(ns.Name).Create(ctx, validSA, metav1.CreateOptions{})
		Expect(err).NotTo(HaveOccurred())

		emptySA, err = k8sCli.CoreV1().ServiceAccounts(ns.Name).Create(ctx, emptySA, metav1.CreateOptions{})
		Expect(err).ToNot(HaveOccurred())
	})

	It("the cloud identity Policy should be in place", func(ctx SpecContext) {
		policyKey := client.ObjectKey{Name: cloudIdentityPolicyName}
		bindingKey := client.ObjectKey{Name: cloudIdentityPolicyName + "-binding"}

		Eventually(func(g Gomega, ctx context.Context) {
			g.Expect(cli.Get(ctx, policyKey, &admissionv1.MutatingAdmissionPolicy{})).To(Succeed())
			g.Expect(cli.Get(ctx, bindingKey, &admissionv1.MutatingAdmissionPolicyBinding{})).To(Succeed())
		}).WithContext(ctx).WithTimeout(5 * time.Minute).WithPolling(2 * time.Second).Should(Succeed())
	})

	It("exposes the AWS token to opted-in guests", func(ctx SpecContext) {
		Eventually(func(g Gomega, ctx context.Context) {
			vmi := newVMI("admission-probe", validSA.Name, true)
			g.Expect(cli.Create(ctx, vmi, client.DryRunAll)).To(Succeed())
			g.Expect(hasVolume(vmi)).To(BeTrueBecause(volumeMissingMessage))
			g.Expect(hasFilesystem(vmi)).To(BeTrueBecause(fileSystemMissingMessage))
		}).WithContext(ctx).WithTimeout(5 * time.Minute).WithPolling(time.Second).Should(Succeed())
	})

	It("resolving an annotated ServiceAccount selected through a volume", func(ctx SpecContext) {
		Eventually(func(g Gomega, ctx context.Context) {
			vmi := newVMI("legacy", "", true)
			vmi.Spec.Volumes = []kv.Volume{
				{
					Name: "account",
					ServiceAccount: &kv.ServiceAccountVolumeSource{
						ServiceAccountName: validSA.Name,
					},
				},
			}
			vmi.Spec.Domain.Devices.Disks = []kv.Disk{
				{
					Name: "account",
					Disk: &kv.DiskTarget{Bus: kv.DiskBusVirtio},
				},
			}

			g.Expect(cli.Create(ctx, vmi, client.DryRunAll)).To(Succeed())
			g.Expect(hasVolume(vmi)).To(BeTrueBecause(volumeMissingMessage))
			g.Expect(hasFilesystem(vmi)).To(BeTrueBecause(fileSystemMissingMessage))
		}).WithContext(ctx).WithTimeout(5 * time.Minute).WithPolling(time.Second).Should(Succeed())
	})

	It("respecting an existing token share with a user-selected mount tag", func(ctx SpecContext) {
		Eventually(func(g Gomega, ctx context.Context) {
			vmi := newVMI("existing-share", validSA.Name, true)
			vmi.Spec.Volumes = []kv.Volume{
				{
					Name: "user-token",
					ContainerPath: &kv.ContainerPathVolumeSource{
						Path: cloudidentity.TokenDirectory + "/", ReadOnly: new(true),
					},
				},
			}

			vmi.Spec.Domain.Devices.Filesystems = []kv.Filesystem{
				{
					Name:     "user-token",
					Virtiofs: &kv.FilesystemVirtiofs{},
				},
			}

			g.Expect(cli.Create(ctx, vmi, client.DryRunAll)).To(Succeed())
			g.Expect(hasVolume(vmi)).To(BeFalseBecause(volumeExistsMessage))
			g.Expect(hasFilesystem(vmi)).To(BeFalseBecause(fileSystemExistsMessage))
		}).WithContext(ctx).WithTimeout(5 * time.Minute).WithPolling(time.Second).Should(Succeed())
	})

	It("should mount the token properly", func(ctx SpecContext) {
		var (
			podName string
			vm      *kv.VirtualMachine
			vmi     *kv.VirtualMachineInstance
		)

		Eventually(func(g Gomega, ctx context.Context) {
			vm = cloudIdentityGuest(newVMI("token-reader", validSA.Name, true))
			g.Expect(cli.Create(ctx, vm)).To(Succeed())
		}).WithContext(ctx).WithTimeout(5 * time.Minute).WithPolling(time.Second).Should(Succeed())

		Eventually(func(g Gomega, ctx context.Context) {
			vmi = &kv.VirtualMachineInstance{}
			g.Expect(cli.Get(ctx, client.ObjectKeyFromObject(vm), vmi)).To(Succeed())
			g.Expect(hasVolume(vmi)).To(BeTrue())
			g.Expect(hasFilesystem(vmi)).To(BeTrue())
		}).WithContext(ctx).WithTimeout(5 * time.Minute).WithPolling(time.Second).Should(Succeed())

		Eventually(func(g Gomega, ctx context.Context) {
			pods, err := k8sCli.CoreV1().Pods(ns.Name).List(ctx, metav1.ListOptions{
				LabelSelector: fmt.Sprintf("%s=%v", kv.CreatedByLabel, vmi.UID),
			})

			g.Expect(err).ToNot(HaveOccurred())
			g.Expect(pods.Items).To(HaveLen(1))

			p := &pods.Items[0]
			var names []string
			for _, c := range slices.Concat(p.Spec.Containers, p.Spec.InitContainers) {
				names = append(names, c.Name)
			}
			g.Expect(names).To(ContainElement("virtiofs-" + cloudidentity.VolumeName))
			podName = p.Name
		}).WithContext(ctx).WithTimeout(5 * time.Minute).WithPolling(2 * time.Second).Should(Succeed())

		By("wait for the pod to start running")
		Eventually(func(g Gomega, ctx context.Context) corev1.PodPhase {
			pod, err := k8sCli.CoreV1().Pods(ns.Name).Get(ctx, podName, metav1.GetOptions{})
			g.Expect(err).ToNot(HaveOccurred())
			return pod.Status.Phase
		}).WithContext(ctx).WithTimeout(5 * time.Minute).WithPolling(2 * time.Second).Should(Equal(corev1.PodRunning))

		By("reading the token inside the guest without printing it")
		logStream, err := k8sCli.CoreV1().Pods(ns.Name).GetLogs(podName, &corev1.PodLogOptions{Container: "guest-console-log", LimitBytes: new(int64(256 * 1024)), Follow: true}).Stream(ctx)
		Expect(err).ToNot(HaveOccurred())
		DeferCleanup(func() {
			Expect(logStream.Close()).To(Succeed())
		})

		buffer := gbytes.BufferReader(logStream)

		Eventually(buffer).WithTimeout(10 * time.Minute).Should(gbytes.Say(`HCO_TOKEN_READ_OK`))

		Expect(cli.Get(ctx, client.ObjectKeyFromObject(vm), vm)).To(Succeed())
		Expect(vm.Status.Conditions).NotTo(ContainElement(HaveField("Type", kv.VirtualMachineRestartRequired)))
	})

	DescribeTable("should not add cloud identity when", func(ctx SpecContext, vmName, saName string, optIn bool) {
		vmi := newVMI(vmName, saName, optIn)

		Expect(cli.Create(ctx, vmi, client.DryRunAll)).To(Succeed())
		Expect(hasVolume(vmi)).To(BeFalseBecause(volumeExistsMessage))
		Expect(hasFilesystem(vmi)).To(BeFalseBecause(fileSystemExistsMessage))
	},
		Entry("the vmi is not labeled with "+cloudidentity.InjectLabel, "unlabeled", validSAName, false),
		Entry("the ServiceAccount is not annotated with "+cloudidentity.RoleAnnotation, "unannotated", emptySAName, true),
		Entry("the ServiceAccount is missing", "missing", "missing", true),
	)
})

func cloudIdentityGuest(vmi *kv.VirtualMachineInstance) *kv.VirtualMachine {
	vmi.Spec.Domain.Resources.Requests[corev1.ResourceMemory] = resource.MustParse("1Gi")
	vmi.Spec.Domain.Devices.LogSerialConsole = new(true)
	const readTokenScript = `#!/bin/sh
set -eu
mkdir -p /mnt/identity
mount -t virtiofs -o ro ` + cloudidentity.VolumeName + ` /mnt/identity
test -s /mnt/identity/token
head -c 1 /mnt/identity/token > /dev/null
echo 'HCO_TOKEN_READ_OK' > /dev/console
`
	vmi.Spec.Volumes = []kv.Volume{
		{Name: "root", ContainerDisk: &kv.ContainerDiskSource{Image: "quay.io/containerdisks/centos-stream:9"}},
		{Name: "cloudinit", CloudInitNoCloud: &kv.CloudInitNoCloudSource{UserData: readTokenScript}},
	}

	for _, v := range vmi.Spec.Volumes {
		vmi.Spec.Domain.Devices.Disks = append(vmi.Spec.Domain.Devices.Disks, kv.Disk{Name: v.Name, Disk: &kv.DiskTarget{Bus: kv.DiskBusVirtio}})
	}

	return &kv.VirtualMachine{
		Name:      vmi.Name,
		Namespace: vmi.Namespace,
		Spec: kv.VirtualMachineSpec{
			RunStrategy: new(kv.RunStrategyAlways),
			Template: &kv.VirtualMachineInstanceTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: vmi.Labels,
				},
				Spec: vmi.Spec,
			},
		},
	}
}

func getCloudPlatform(ctx context.Context, cli client.Client) error {
	ocpInfra := &configv1.Infrastructure{}

	if err := cli.Get(ctx, client.ObjectKey{Name: "cluster"}, ocpInfra); err != nil {
		return fmt.Errorf("can't read the OCP Infrastructure CR; %w", err)
	}

	if ocpInfra.Status.PlatformStatus == nil {
		return fmt.Errorf("the OCP Infrastructure status.platformStatus field is empty")
	}

	if platformType := ocpInfra.Status.PlatformStatus.Type; platformType != configv1.AWSPlatformType {
		return fmt.Errorf(`the OCP platform type is "%v"; expected "%v"`, platformType, configv1.AWSPlatformType)
	}

	return nil
}
