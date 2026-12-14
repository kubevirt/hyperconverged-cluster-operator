package operandhandler

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	configv1 "github.com/openshift/api/config/v1"
	consolev1 "github.com/openshift/api/console/v1"
	imagev1 "github.com/openshift/api/image/v1"
	objectreferencesv1 "github.com/openshift/custom-resource-status/objectreferences/v1"
	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/tools/reference"
	"sigs.k8s.io/controller-runtime/pkg/client"

	networkaddonsv1 "github.com/kubevirt/cluster-network-addons-operator/pkg/apis/networkaddonsoperator/v1"
	kubevirtcorev1 "kubevirt.io/api/core/v1"
	cdiv1beta1 "kubevirt.io/containerized-data-importer-api/pkg/apis/core/v1beta1"

	hcov1 "github.com/kubevirt/hyperconverged-cluster-operator/api/v1"
	"github.com/kubevirt/hyperconverged-cluster-operator/api/v1/featuregates"
	"github.com/kubevirt/hyperconverged-cluster-operator/controllers/commontestutils"
	"github.com/kubevirt/hyperconverged-cluster-operator/controllers/dirtest"
	"github.com/kubevirt/hyperconverged-cluster-operator/controllers/handlers"
	"github.com/kubevirt/hyperconverged-cluster-operator/controllers/handlers/aie"
	observabilitycontroller "github.com/kubevirt/hyperconverged-cluster-operator/controllers/handlers/observabilitycontroller"
	fakeownresources "github.com/kubevirt/hyperconverged-cluster-operator/pkg/ownresources/fake"
	hcoutil "github.com/kubevirt/hyperconverged-cluster-operator/pkg/util"
	"github.com/kubevirt/hyperconverged-cluster-operator/pkg/util/fake/clusterinfo"
)

func TestOperandHandler(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "OperandHandler Suite")
}

var _ = Describe("Test operandHandler", func() {
	origLogger := logger

	var pwdFS fs.FS

	BeforeEach(func() {
		logger = GinkgoLogr
		fakeownresources.OLMV0OwnResourcesMock()
		origNS := os.Getenv(hcoutil.OperatorNamespaceEnv)
		Expect(os.Setenv(hcoutil.OperatorNamespaceEnv, commontestutils.Namespace)).To(Succeed())

		pwdFS = dirtest.New(
			dirtest.WithFile(path.Join(handlers.DashboardManifestLocation, "test-dashboard.yaml"), kubevirtTopConsumersFileContent),
			dirtest.WithFile(path.Join(handlers.ImageStreamDefaultManifestLocation, "test-image-stream.yaml"), imageStreamFileContent),
			dirtest.WithFile(path.Join(handlers.QuickStartDefaultManifestLocation, "test-quick-start.yaml"), quickstartFileContent),
		)

		DeferCleanup(func() {
			logger = origLogger
			fakeownresources.ResetOwnResources()
			Expect(os.Setenv(hcoutil.OperatorNamespaceEnv, origNS)).To(Succeed())
		})
	})

	Context("Test operandHandler", func() {

		var (
			hcoNamespace *corev1.Namespace
		)

		BeforeEach(func() {
			hcoNamespace = commontestutils.NewHcoNamespace()

		})

		DescribeTable("deploys the cloud identity policy only on AWS", func(platform configv1.PlatformType, want bool) {
			ci := clusterinfo.New(clusterinfo.WithIsOpenshift(true), clusterinfo.WithPlatformType(platform))
			hc := commontestutils.NewHco()
			cli := commontestutils.InitClient([]client.Object{hcoNamespace, hc, commontestutils.GetCSV()})
			handler := NewOperandHandler(cli, commontestutils.GetScheme(), ci, commontestutils.NewEventEmitterMock())
			handler.FirstUseInitiation(commontestutils.GetScheme(), ci, hc, dirtest.New())
			req := commontestutils.NewReq(hc)
			Expect(handler.Ensure(req)).To(Succeed())
			err := cli.Get(req.Ctx, client.ObjectKey{Name: "hco-cloud-identity"}, &admissionregistrationv1.MutatingAdmissionPolicy{})
			if want {
				Expect(err).NotTo(HaveOccurred())
			} else {
				Expect(apierrors.IsNotFound(err)).To(BeTrue())
			}
		}, Entry("AWS", configv1.AWSPlatformType, true), Entry("Azure", configv1.AzurePlatformType, false))

		It("removes enabled AIE policies during normal uninstall", func() {
			original, present := os.LookupEnv(hcoutil.AIELauncherImageEnvV)
			Expect(os.Setenv(hcoutil.AIELauncherImageEnvV, "registry.example/virt-launcher-4-nv:test")).To(Succeed())
			DeferCleanup(func() {
				if present {
					Expect(os.Setenv(hcoutil.AIELauncherImageEnvV, original)).To(Succeed())
				} else {
					Expect(os.Unsetenv(hcoutil.AIELauncherImageEnvV)).To(Succeed())
				}
			})
			hco := commontestutils.NewHco()
			hco.Spec.FeatureGates.Enable(featuregates.NVIDIAAIE)
			ci := commontestutils.ClusterInfoMock{}
			cli := commontestutils.InitClient([]client.Object{hcoNamespace, hco, commontestutils.GetCSV()})
			handler := NewOperandHandler(cli, commontestutils.GetScheme(), ci, commontestutils.NewEventEmitterMock())
			handler.FirstUseInitiation(commontestutils.GetScheme(), ci, hco, dirtest.New())
			req := commontestutils.NewReq(hco)
			Expect(handler.Ensure(req)).To(Succeed())
			Expect(cli.Get(req.Ctx, client.ObjectKey{Name: "kubevirt-aie-launcher"}, &admissionregistrationv1.MutatingAdmissionPolicy{})).To(Succeed())
			Expect(handler.EnsureDeleted(req)).To(Succeed())
			Expect(cli.Get(req.Ctx, client.ObjectKey{Name: "kubevirt-aie-launcher"}, &admissionregistrationv1.MutatingAdmissionPolicy{})).To(MatchError(apierrors.IsNotFound, "not found"))
			Expect(cli.Get(req.Ctx, client.ObjectKey{Name: "kubevirt-aie-launcher-binding"}, &admissionregistrationv1.MutatingAdmissionPolicyBinding{})).To(MatchError(apierrors.IsNotFound, "not found"))
		})

		DescribeTable("cleans up AIE after restarting without its launcher image", func(disable, uninstall bool) {
			original, present := os.LookupEnv(hcoutil.AIELauncherImageEnvV)
			Expect(os.Setenv(hcoutil.AIELauncherImageEnvV, "registry.example/virt-launcher-4-nv:test")).To(Succeed())
			DeferCleanup(func() {
				if present {
					Expect(os.Setenv(hcoutil.AIELauncherImageEnvV, original)).To(Succeed())
				} else {
					Expect(os.Unsetenv(hcoutil.AIELauncherImageEnvV)).To(Succeed())
				}
			})
			hco := commontestutils.NewHco()
			hco.Spec.FeatureGates.Enable(featuregates.NVIDIAAIE)
			ci := commontestutils.ClusterInfoMock{}
			cli := commontestutils.InitClient([]client.Object{hcoNamespace, hco, commontestutils.GetCSV()})
			handler := NewOperandHandler(cli, commontestutils.GetScheme(), ci, commontestutils.NewEventEmitterMock())
			req := commontestutils.NewReq(hco)
			Expect(handler.Ensure(req)).To(Succeed())
			policy := &admissionregistrationv1.MutatingAdmissionPolicy{}
			binding := &admissionregistrationv1.MutatingAdmissionPolicyBinding{}
			policyKey := client.ObjectKey{Name: "kubevirt-aie-launcher"}
			bindingKey := client.ObjectKey{Name: "kubevirt-aie-launcher-binding"}
			Expect(cli.Get(req.Ctx, policyKey, policy)).To(Succeed())
			Expect(cli.Get(req.Ctx, bindingKey, binding)).To(Succeed())

			Expect(os.Unsetenv(hcoutil.AIELauncherImageEnvV)).To(Succeed())
			handler = NewOperandHandler(cli, commontestutils.GetScheme(), ci, commontestutils.NewEventEmitterMock())
			handler.FirstUseInitiation(commontestutils.GetScheme(), ci, hco, dirtest.New())
			if disable {
				hco.Spec.FeatureGates.Disable(featuregates.NVIDIAAIE)
			}
			if uninstall {
				Expect(handler.EnsureDeleted(req)).To(Succeed())
			} else {
				Expect(handler.Ensure(req)).To(Succeed())
				Expect(handler.Ensure(req)).To(Succeed())
				Expect(hco.Status.RelatedObjects).NotTo(ContainElement(HaveField("Name", policyKey.Name)))
				Expect(hco.Status.RelatedObjects).NotTo(ContainElement(HaveField("Name", bindingKey.Name)))
			}
			Expect(cli.Get(req.Ctx, policyKey, policy)).To(MatchError(apierrors.IsNotFound, "not found"))
			Expect(cli.Get(req.Ctx, bindingKey, binding)).To(MatchError(apierrors.IsNotFound, "not found"))
		},
			Entry("disable", true, false),
			Entry("enabled without an image", false, false),
			Entry("uninstall while enabled", false, true),
			Entry("uninstall while disabled", true, true),
		)

		DescribeTable("reports AIE cleanup failures in reconciliation status", func(resourceIndex int, deleteFailure bool) {
			original, present := os.LookupEnv(hcoutil.AIELauncherImageEnvV)
			Expect(os.Unsetenv(hcoutil.AIELauncherImageEnvV)).To(Succeed())
			DeferCleanup(func() {
				if present {
					Expect(os.Setenv(hcoutil.AIELauncherImageEnvV, original)).To(Succeed())
				}
			})
			hco := commontestutils.NewHco()
			hco.Generation = 7
			resources := aie.LauncherResources()
			cli := commontestutils.InitClient(append([]client.Object{hcoNamespace, hco, commontestutils.GetCSV()}, resources...))
			handler := NewOperandHandler(cli, commontestutils.GetScheme(), commontestutils.ClusterInfoMock{}, commontestutils.NewEventEmitterMock())
			failedResource := resources[resourceIndex]
			fakeError := fmt.Errorf("AIE cleanup failed")
			if deleteFailure {
				cli.InitiateDeleteErrors(func(obj client.Object) error {
					if obj.GetName() == failedResource.GetName() {
						return fakeError
					}
					return nil
				})
			} else {
				cli.InitiateGetErrors(func(key client.ObjectKey) error {
					if key.Name == failedResource.GetName() {
						return fakeError
					}
					return nil
				})
			}
			req := commontestutils.NewReq(hco)
			req.ComponentUpgradeInProgress = true
			Expect(handler.Ensure(req)).To(MatchError(fakeError))
			Expect(req.ComponentUpgradeInProgress).To(BeFalse())
			condition := req.Conditions[hcov1.ConditionReconcileComplete]
			Expect(condition).NotTo(BeNil())
			Expect(condition.Status).To(Equal(metav1.ConditionFalse))
			Expect(condition.Reason).To(Equal(reconcileFailed))
			Expect(condition.Message).To(ContainSubstring(fakeError.Error()))
			Expect(condition.ObservedGeneration).To(Equal(hco.Generation))

			cli.InitiateGetErrors(nil)
			cli.InitiateDeleteErrors(nil)
			Expect(handler.Ensure(req)).To(Succeed())
			Expect(cli.Get(req.Ctx, client.ObjectKeyFromObject(failedResource), failedResource)).To(MatchError(apierrors.IsNotFound, "not found"))
			Expect(cli.Get(req.Ctx, client.ObjectKeyFromObject(handlers.NewKubeVirtWithNameOnly()), &kubevirtcorev1.KubeVirt{})).To(Succeed())
		},
			Entry("binding Get failure", 0, false),
			Entry("policy Get failure", 1, false),
			Entry("binding deletion failure", 0, true),
			Entry("policy deletion failure", 1, true),
		)

		DescribeTable("keeps reconciling other operands when the AIE image is unavailable", func(enabled bool) {
			original, present := os.LookupEnv(hcoutil.AIELauncherImageEnvV)
			Expect(os.Unsetenv(hcoutil.AIELauncherImageEnvV)).To(Succeed())
			DeferCleanup(func() {
				if present {
					Expect(os.Setenv(hcoutil.AIELauncherImageEnvV, original)).To(Succeed())
				}
			})
			hco := commontestutils.NewHco()
			if enabled {
				hco.Spec.FeatureGates.Enable(featuregates.NVIDIAAIE)
			}
			cli := commontestutils.InitClient([]client.Object{hcoNamespace, hco, commontestutils.GetCSV()})
			handler := NewOperandHandler(cli, commontestutils.GetScheme(), commontestutils.ClusterInfoMock{}, commontestutils.NewEventEmitterMock())
			req := commontestutils.NewReq(hco)
			Expect(handler.Ensure(req)).To(Succeed())
			Expect(cli.Get(req.Ctx, client.ObjectKey{Name: "kubevirt-aie-launcher"}, &admissionregistrationv1.MutatingAdmissionPolicy{})).To(MatchError(apierrors.IsNotFound, "not found"))
			Expect(cli.Get(req.Ctx, client.ObjectKeyFromObject(handlers.NewKubeVirtWithNameOnly()), &kubevirtcorev1.KubeVirt{})).To(Succeed())
		}, Entry("disabled installation", false), Entry("enabled installation", true))

		It("includes VMExport admission operands in normal uninstall cleanup", func() {
			hco := commontestutils.NewHco()
			ci := commontestutils.ClusterInfoMock{}
			cli := commontestutils.InitClient([]client.Object{hcoNamespace, hco, commontestutils.GetCSV()})
			handler := NewOperandHandler(cli, commontestutils.GetScheme(), ci, commontestutils.NewEventEmitterMock())
			handler.FirstUseInitiation(commontestutils.GetScheme(), ci, hco, dirtest.New())

			req := commontestutils.NewReq(hco)
			Expect(handler.Ensure(req)).To(Succeed())
			Expect(handler.EnsureDeleted(req)).To(Succeed())

			Expect(cli.Get(context.Background(), client.ObjectKey{Name: "kubevirt-vmexport-open-default-ports"}, &admissionregistrationv1.MutatingAdmissionPolicy{})).To(MatchError(apierrors.IsNotFound, "not found error"))
			Expect(cli.Get(context.Background(), client.ObjectKey{Name: "kubevirt-vmexport-open-default-ports-binding"}, &admissionregistrationv1.MutatingAdmissionPolicyBinding{})).To(MatchError(apierrors.IsNotFound, "not found error"))
		})

		It("should create all objects are created", func() {
			hco := commontestutils.NewHco()
			ci := commontestutils.ClusterInfoMock{}
			cli := commontestutils.InitClient([]client.Object{hcoNamespace, hco, commontestutils.GetCSV()})

			eventEmitter := commontestutils.NewEventEmitterMock()

			handler := NewOperandHandler(cli, commontestutils.GetScheme(), ci, eventEmitter)
			handler.FirstUseInitiation(commontestutils.GetScheme(), ci, hco, pwdFS)

			req := commontestutils.NewReq(hco)

			Expect(handler.Ensure(req)).To(Succeed())
			expectedEvents := []commontestutils.MockEvent{
				{
					EventType: corev1.EventTypeNormal,
					Reason:    "Created",
					Msg:       "Created PriorityClass kubevirt-cluster-critical",
				},
				{
					EventType: corev1.EventTypeNormal,
					Reason:    "Created",
					Msg:       "Created KubeVirt kubevirt-kubevirt-hyperconverged",
				},
				{
					EventType: corev1.EventTypeNormal,
					Reason:    "Created",
					Msg:       "Created CDI cdi-kubevirt-hyperconverged",
				},
				{
					EventType: corev1.EventTypeNormal,
					Reason:    "Created",
					Msg:       "Created NetworkAddonsConfig cluster",
				},
				{
					EventType: corev1.EventTypeNormal,
					Reason:    "Created",
					Msg:       "Created SSP ssp-kubevirt-hyperconverged",
				},
				{
					EventType: corev1.EventTypeNormal,
					Reason:    "Created",
					Msg:       "Created ConsoleQuickStart test-quick-start",
				},
				{
					EventType: corev1.EventTypeNormal,
					Reason:    "Created",
					Msg:       "Created ConfigMap grafana-dashboard-kubevirt-top-consumers",
				},
			}
			Expect(eventEmitter.CheckEvents(expectedEvents)).To(BeTrue())

			By("make sure the KV object created", func() {
				// Read back KV
				kvList := kubevirtcorev1.KubeVirtList{}
				Expect(cli.List(req.Ctx, &kvList)).To(Succeed())
				Expect(kvList).ToNot(BeNil())
				Expect(kvList.Items).To(HaveLen(1))
				Expect(kvList.Items[0].Name).To(Equal("kubevirt-kubevirt-hyperconverged"))
			})

			By("make sure the CNA object created", func() {
				// Read back CNA
				cnaList := networkaddonsv1.NetworkAddonsConfigList{}
				Expect(cli.List(req.Ctx, &cnaList)).To(Succeed())
				Expect(cnaList).ToNot(BeNil())
				Expect(cnaList.Items).To(HaveLen(1))
				Expect(cnaList.Items[0].Name).To(Equal("cluster"))
			})

			By("make sure the CDI object created", func() {
				// Read back CDI
				cdiList := cdiv1beta1.CDIList{}
				Expect(cli.List(req.Ctx, &cdiList)).To(Succeed())
				Expect(cdiList).ToNot(BeNil())
				Expect(cdiList.Items).To(HaveLen(1))
				Expect(cdiList.Items[0].Name).To(Equal("cdi-kubevirt-hyperconverged"))
			})

			By("make sure the ConsoleQuickStart object created", func() {
				// Read back the ConsoleQuickStart
				qsList := consolev1.ConsoleQuickStartList{}
				Expect(cli.List(req.Ctx, &qsList)).To(Succeed())
				Expect(qsList).ToNot(BeNil())
				Expect(qsList.Items).To(HaveLen(1))
				Expect(qsList.Items[0].Name).To(Equal("test-quick-start"))
			})

			By("make sure the Dashboard confimap created", func() {
				cmList := corev1.ConfigMapList{}
				Expect(cli.List(req.Ctx, &cmList, &client.ListOptions{Namespace: "openshift-config-managed"})).To(Succeed())
				Expect(cmList).ToNot(BeNil())
				Expect(cmList.Items).To(HaveLen(1))
				Expect(cmList.Items[0].Name).To(Equal("grafana-dashboard-kubevirt-top-consumers"))
			})
		})

		Context("guest device drivers reference ConfigMap", func() {
			const sampleDriversYAML = `version: v1alpha2
devices:
  - deviceID: "1041"
    deviceName: "VirtIO network device"
    minimum:
      - guestOSVersionID: "2022"
        driverVersion: "100.95.104.26200"
`

			BeforeEach(func() {
				origImage, origImageSet := os.LookupEnv(hcoutil.ObservabilityControllerImageEnvV)
				Expect(os.Setenv(hcoutil.ObservabilityControllerImageEnvV, "quay.io/kubevirt/virt-observability-controller:test")).To(Succeed())
				DeferCleanup(func() {
					if origImageSet {
						Expect(os.Setenv(hcoutil.ObservabilityControllerImageEnvV, origImage)).To(Succeed())
					} else {
						Expect(os.Unsetenv(hcoutil.ObservabilityControllerImageEnvV)).To(Succeed())
					}
				})
			})

			It("should deploy the reference ConfigMap when the image ships the drivers file", func() {
				hco := commontestutils.NewHco()
				hco.Spec.FeatureGates.Enable("deployObservabilityController")
				cli := commontestutils.InitClient([]client.Object{hcoNamespace, hco, commontestutils.GetCSV()})
				ci := commontestutils.ClusterInfoMock{}

				driversFS := dirtest.New(
					dirtest.WithFile(path.Join(observabilitycontroller.GuestDeviceDriversManifestLocation, "drivers.yaml"), []byte(sampleDriversYAML)),
				)

				handler := NewOperandHandler(cli, commontestutils.GetScheme(), ci, commontestutils.NewEventEmitterMock())
				handler.FirstUseInitiation(commontestutils.GetScheme(), ci, hco, driversFS)

				req := commontestutils.NewReq(hco)
				Expect(handler.Ensure(req)).To(Succeed())

				cm := &corev1.ConfigMap{}
				Expect(cli.Get(context.Background(), client.ObjectKey{
					Name:      "kubevirt-guest-device-drivers-config",
					Namespace: commontestutils.Namespace,
				}, cm)).To(Succeed())
				Expect(cm.Data).To(HaveKeyWithValue("drivers.yaml", sampleDriversYAML))
			})

			It("should not deploy the reference ConfigMap when the image does not ship the drivers file", func() {
				hco := commontestutils.NewHco()
				hco.Spec.FeatureGates.Enable("deployObservabilityController")
				cli := commontestutils.InitClient([]client.Object{hcoNamespace, hco, commontestutils.GetCSV()})
				ci := commontestutils.ClusterInfoMock{}

				handler := NewOperandHandler(cli, commontestutils.GetScheme(), ci, commontestutils.NewEventEmitterMock())
				handler.FirstUseInitiation(commontestutils.GetScheme(), ci, hco, dirtest.New())

				req := commontestutils.NewReq(hco)
				Expect(handler.Ensure(req)).To(Succeed())

				cm := &corev1.ConfigMap{}
				err := cli.Get(context.Background(), client.ObjectKey{
					Name:      "kubevirt-guest-device-drivers-config",
					Namespace: commontestutils.Namespace,
				}, cm)
				Expect(err).To(MatchError(apierrors.IsNotFound, "not found error"))
			})
		})

		It("should handle errors on Ensure loop", func() {
			hco := commontestutils.NewHco()
			cli := commontestutils.InitClient([]client.Object{hcoNamespace, hco})

			eventEmitter := commontestutils.NewEventEmitterMock()
			ci := commontestutils.ClusterInfoMock{}

			handler := NewOperandHandler(cli, commontestutils.GetScheme(), ci, eventEmitter)
			handler.FirstUseInitiation(commontestutils.GetScheme(), ci, hco, pwdFS)

			req := commontestutils.NewReq(hco)

			// fail to create CDI
			fakeError := fmt.Errorf("fake create CDI error")
			cli.InitiateCreateErrors(func(obj client.Object) error {
				if _, ok := obj.(*cdiv1beta1.CDI); ok {
					return fakeError
				}

				return nil
			})

			Expect(handler.Ensure(req)).To(Equal(fakeError))

			Expect(req.ComponentUpgradeInProgress).To(BeFalse())
			cond := req.Conditions[hcov1.ConditionReconcileComplete]
			Expect(cond).ToNot(BeNil())
			Expect(cond.Status).To(Equal(metav1.ConditionFalse))
			Expect(cond.Reason).To(Equal(reconcileFailed))
			Expect(cond.Message).To(Equal(fmt.Sprintf("Error while reconciling: %v", fakeError)))

			By("make sure the CDI object not created", func() {
				// Read back CDI
				cdiList := cdiv1beta1.CDIList{}
				Expect(cli.List(req.Ctx, &cdiList)).To(Succeed())
				Expect(cdiList).ToNot(BeNil())
				Expect(cdiList.Items).To(BeEmpty())
			})
		})

		It("make sure the all objects are deleted", func() {
			hco := commontestutils.NewHco()
			ci := commontestutils.ClusterInfoMock{}
			cli := commontestutils.InitClient([]client.Object{hcoNamespace, hco, commontestutils.GetCSV()})

			eventEmitter := commontestutils.NewEventEmitterMock()

			handler := NewOperandHandler(cli, commontestutils.GetScheme(), ci, eventEmitter)
			handler.FirstUseInitiation(commontestutils.GetScheme(), ci, hco, pwdFS)

			req := commontestutils.NewReq(hco)
			Expect(handler.Ensure(req)).To(Succeed())

			eventEmitter.Reset()
			Expect(handler.EnsureDeleted(req)).To(Succeed())

			expectedEvents := []commontestutils.MockEvent{
				{
					EventType: corev1.EventTypeNormal,
					Reason:    "Killing",
					Msg:       "Removed ConsoleCLIDownload virtctl-clidownloads-kubevirt-hyperconverged",
				},
				{
					EventType: corev1.EventTypeNormal,
					Reason:    "Killing",
					Msg:       "Removed NetworkAddonsConfig cluster",
				},
				{
					EventType: corev1.EventTypeNormal,
					Reason:    "Killing",
					Msg:       "Removed CDI cdi-kubevirt-hyperconverged",
				},
				{
					EventType: corev1.EventTypeNormal,
					Reason:    "Killing",
					Msg:       "Removed ConsoleQuickStart test-quick-start",
				},
				{
					EventType: corev1.EventTypeNormal,
					Reason:    "Killing",
					Msg:       "Removed SSP ssp-kubevirt-hyperconverged",
				},
				{
					EventType: corev1.EventTypeNormal,
					Reason:    "Killing",
					Msg:       "Removed KubeVirt kubevirt-kubevirt-hyperconverged",
				},
				{
					EventType: corev1.EventTypeNormal,
					Reason:    "Killing",
					Msg:       "Removed ConfigMap grafana-dashboard-kubevirt-top-consumers",
				},
			}
			Expect(eventEmitter.CheckEvents(expectedEvents)).To(BeTrue())

			By("check that KV is deleted", func() {
				// Read back KV
				kvList := kubevirtcorev1.KubeVirtList{}
				Expect(cli.List(req.Ctx, &kvList)).To(Succeed())
				Expect(kvList).ToNot(BeNil())
				Expect(kvList.Items).To(BeEmpty())
			})

			By("make sure the CNA object deleted", func() {
				// Read back CNA
				cnaList := networkaddonsv1.NetworkAddonsConfigList{}
				Expect(cli.List(req.Ctx, &cnaList)).To(Succeed())
				Expect(cnaList).ToNot(BeNil())
				Expect(cnaList.Items).To(BeEmpty())
			})

			By("make sure the CDI object deleted", func() {
				// Read back CDI
				cdiList := cdiv1beta1.CDIList{}
				Expect(cli.List(req.Ctx, &cdiList)).To(Succeed())
				Expect(cdiList).ToNot(BeNil())
				Expect(cdiList.Items).To(BeEmpty())
			})

			By("check that ConsoleQuickStart is deleted", func() {
				// Read back the ConsoleQuickStart
				qsList := consolev1.ConsoleQuickStartList{}
				Expect(cli.List(req.Ctx, &qsList)).To(Succeed())
				Expect(qsList).ToNot(BeNil())
				Expect(qsList.Items).To(BeEmpty())
			})
		})

		It("delete KV error handling", func() {
			hco := commontestutils.NewHco()
			ci := commontestutils.ClusterInfoMock{}
			cli := commontestutils.InitClient([]client.Object{hcoNamespace, hco, commontestutils.GetCSV()})

			eventEmitter := commontestutils.NewEventEmitterMock()

			handler := NewOperandHandler(cli, commontestutils.GetScheme(), ci, eventEmitter)
			handler.FirstUseInitiation(commontestutils.GetScheme(), ci, hco, pwdFS)

			req := commontestutils.NewReq(hco)
			Expect(handler.Ensure(req)).To(Succeed())

			fakeError := fmt.Errorf("fake KV deletion error")
			cli.InitiateDeleteErrors(func(obj client.Object) error {
				if unstructed, ok := obj.(runtime.Unstructured); ok {
					kind := unstructed.GetObjectKind()
					if kind.GroupVersionKind().Kind == "KubeVirt" {
						return fakeError
					}
				}
				return nil
			})

			expectedEvents := []commontestutils.MockEvent{
				{
					EventType: corev1.EventTypeWarning,
					Reason:    ErrVirtUninstall,
					Msg:       uninstallVirtErrorMsg + fakeError.Error(),
				},
			}
			eventEmitter.Reset()
			err := handler.EnsureDeleted(req)
			Expect(err).To(Equal(fakeError))

			By("Check that event was emitted", func() {
				Expect(eventEmitter.CheckEvents(expectedEvents)).To(BeTrue())
			})

			By("check that KV still exists", func() {
				// Read back KV
				kvList := kubevirtcorev1.KubeVirtList{}
				Expect(cli.List(req.Ctx, &kvList)).To(Succeed())
				Expect(kvList).ToNot(BeNil())
				Expect(kvList.Items).To(HaveLen(1))
				Expect(kvList.Items[0].Name).To(Equal("kubevirt-kubevirt-hyperconverged"))
			})
		})

		It("delete CDI error handling", func() {
			hco := commontestutils.NewHco()
			ci := commontestutils.ClusterInfoMock{}
			cli := commontestutils.InitClient([]client.Object{hcoNamespace, hco, commontestutils.GetCSV()})

			eventEmitter := commontestutils.NewEventEmitterMock()

			handler := NewOperandHandler(cli, commontestutils.GetScheme(), ci, eventEmitter)
			handler.FirstUseInitiation(commontestutils.GetScheme(), ci, hco, pwdFS)

			req := commontestutils.NewReq(hco)
			Expect(handler.Ensure(req)).To(Succeed())

			fakeError := fmt.Errorf("fake CDI deletion error")
			cli.InitiateDeleteErrors(func(obj client.Object) error {
				if unstructed, ok := obj.(runtime.Unstructured); ok {
					kind := unstructed.GetObjectKind()
					if kind.GroupVersionKind().Kind == "CDI" {
						return fakeError
					}
				}
				return nil
			})

			expectedEvents := []commontestutils.MockEvent{
				{
					EventType: corev1.EventTypeWarning,
					Reason:    ErrCDIUninstall,
					Msg:       uninstallCDIErrorMsg + fakeError.Error(),
				},
			}

			eventEmitter.Reset()
			err := handler.EnsureDeleted(req)
			Expect(err).To(Equal(fakeError))

			By("Check that event was emitted", func() {
				Expect(eventEmitter.CheckEvents(expectedEvents)).To(BeTrue())
			})

			By("make sure the CDI object still exists", func() {
				// Read back KV
				cdiList := cdiv1beta1.CDIList{}
				Expect(cli.List(req.Ctx, &cdiList)).To(Succeed())
				Expect(cdiList).ToNot(BeNil())
				Expect(cdiList.Items).To(HaveLen(1))
				Expect(cdiList.Items[0].Name).To(Equal("cdi-kubevirt-hyperconverged"))
			})
		})

		It("default delete error handling", func() {
			hco := commontestutils.NewHco()
			ci := commontestutils.ClusterInfoMock{}
			cli := commontestutils.InitClient([]client.Object{hcoNamespace, hco, commontestutils.GetCSV()})

			fakeError := fmt.Errorf("fake CNA deletion error")
			eventEmitter := commontestutils.NewEventEmitterMock()

			handler := NewOperandHandler(cli, commontestutils.GetScheme(), ci, eventEmitter)
			handler.FirstUseInitiation(commontestutils.GetScheme(), ci, hco, pwdFS)

			req := commontestutils.NewReq(hco)
			Expect(handler.Ensure(req)).To(Succeed())

			cli.InitiateDeleteErrors(func(obj client.Object) error {
				if unstructed, ok := obj.(runtime.Unstructured); ok {
					kind := unstructed.GetObjectKind()
					if kind.GroupVersionKind().Kind == "NetworkAddonsConfig" {
						return fakeError
					}
				}
				return nil
			})

			expectedEvents := []commontestutils.MockEvent{
				{
					EventType: corev1.EventTypeWarning,
					Reason:    ErrHCOUninstall,
					Msg:       uninstallHCOErrorMsg,
				},
			}

			eventEmitter.Reset()
			err := handler.EnsureDeleted(req)
			Expect(err).To(Equal(fakeError))

			By("Check that event was emitted", func() {
				Expect(eventEmitter.CheckEvents(expectedEvents)).To(BeTrue())
			})

			By("make sure the CNA object still exists", func() {
				// Read back CNA
				cnaList := networkaddonsv1.NetworkAddonsConfigList{}
				Expect(cli.List(req.Ctx, &cnaList)).To(Succeed())
				Expect(cnaList).ToNot(BeNil())
				Expect(cnaList.Items).To(HaveLen(1))
				Expect(cnaList.Items[0].Name).To(Equal("cluster"))
			})
		})

		It("delete timeout error handling", func() {
			hco := commontestutils.NewHco()
			ci := commontestutils.ClusterInfoMock{}
			cli := commontestutils.InitClient([]client.Object{hcoNamespace, hco, commontestutils.GetCSV()})

			eventEmitter := commontestutils.NewEventEmitterMock()

			handler := NewOperandHandler(cli, commontestutils.GetScheme(), ci, eventEmitter)
			handler.FirstUseInitiation(commontestutils.GetScheme(), ci, hco, pwdFS)

			req := commontestutils.NewReq(hco)
			Expect(handler.Ensure(req)).To(Succeed())

			cli.InitiateDeleteErrors(func(obj client.Object) error {
				if unstructed, ok := obj.(runtime.Unstructured); ok {
					kind := unstructed.GetObjectKind()
					if kind.GroupVersionKind().Kind == "NetworkAddonsConfig" {
						time.Sleep(time.Millisecond * 500)
					}
				}
				return nil
			})

			eventEmitter.Reset()
			ctx, cancelFunc := context.WithTimeout(req.Ctx, time.Millisecond*300)
			defer cancelFunc()
			req.Ctx = ctx
			err := handler.EnsureDeleted(req)
			Expect(err).To(MatchError("context deadline exceeded"))

			expectedEvents := []commontestutils.MockEvent{
				{
					EventType: corev1.EventTypeNormal,
					Reason:    "Killing",
					Msg:       "Removed NetworkAddonsConfig cluster",
				},
			}

			By("Check that event was *not* emitted", func() {
				Expect(eventEmitter.CheckEvents(expectedEvents)).To(BeFalse())
			})
		})
	})

	Context("test imageStream deletion", func() {
		It("should delete the ImageStream resource if the FG is not set, and emit event", func() {
			hcoNamespace := commontestutils.NewHcoNamespace()
			hco := commontestutils.NewHco()
			hco.Spec.WorkloadSources.EnableCommonBootImageImport = new(true)
			eventEmitter := commontestutils.NewEventEmitterMock()
			ci := commontestutils.ClusterInfoMock{}
			cli := commontestutils.InitClient([]client.Object{hcoNamespace, hco, commontestutils.GetCSV()})

			handler := NewOperandHandler(cli, commontestutils.GetScheme(), ci, eventEmitter)
			handler.FirstUseInitiation(commontestutils.GetScheme(), ci, hco, pwdFS)

			req := commontestutils.NewReq(hco)
			Expect(handler.Ensure(req)).To(Succeed())

			ImageStreamObjects := &imagev1.ImageStreamList{}
			Expect(cli.List(context.TODO(), ImageStreamObjects)).To(Succeed())
			Expect(ImageStreamObjects.Items).To(HaveLen(1))
			Expect(ImageStreamObjects.Items[0].Name).To(Equal("test-image-stream"))

			objectRef, err := reference.GetReference(commontestutils.GetScheme(), &ImageStreamObjects.Items[0])
			Expect(err).ToNot(HaveOccurred())
			hco.Status.RelatedObjects = append(hco.Status.RelatedObjects, *objectRef)

			By("check related object - the imageStream ref should be there")
			existingRef, err := objectreferencesv1.FindObjectReference(hco.Status.RelatedObjects, *objectRef)
			Expect(err).ToNot(HaveOccurred())
			Expect(existingRef).ToNot(BeNil())

			By("Run again, this time when the FG is false")
			eventEmitter.Reset()
			hco.Spec.WorkloadSources.EnableCommonBootImageImport = new(false)
			req = commontestutils.NewReq(hco)
			Expect(handler.Ensure(req)).To(Succeed())

			By("check that the image stream was removed")
			ImageStreamObjects = &imagev1.ImageStreamList{}
			Expect(cli.List(context.TODO(), ImageStreamObjects)).To(Succeed())
			Expect(ImageStreamObjects.Items).To(BeEmpty())

			By("check that the delete event was emitted")
			expectedEvents := []commontestutils.MockEvent{
				{
					EventType: corev1.EventTypeNormal,
					Reason:    "Killing",
					Msg:       "Removed ImageStream test-image-stream",
				},
			}
			Expect(eventEmitter.CheckEvents(expectedEvents)).To(BeTrue())

			By("check that the related object was removed")
			existingRef, err = objectreferencesv1.FindObjectReference(hco.Status.RelatedObjects, *objectRef)
			Expect(err).ToNot(HaveOccurred())
			Expect(existingRef).To(BeNil())
		})

		It("should not emit event if the FG is not set and the image stream is not exist", func() {
			hcoNamespace := commontestutils.NewHcoNamespace()
			hco := commontestutils.NewHco()
			ci := commontestutils.ClusterInfoMock{}
			cli := commontestutils.InitClient([]client.Object{hcoNamespace, hco, commontestutils.GetCSV()})

			eventEmitter := commontestutils.NewEventEmitterMock()

			handler := NewOperandHandler(cli, commontestutils.GetScheme(), ci, eventEmitter)
			handler.FirstUseInitiation(commontestutils.GetScheme(), ci, hco, pwdFS)

			req := commontestutils.NewReq(hco)
			Expect(handler.Ensure(req)).To(Succeed())

			expectedEvents := []commontestutils.MockEvent{
				{
					EventType: corev1.EventTypeNormal,
					Reason:    "Killing",
					Msg:       "Removed ImageStream test-image-stream",
				},
			}
			Expect(eventEmitter.CheckEvents(expectedEvents)).To(BeFalse())
		})

	})
})
