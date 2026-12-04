package handlers

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	openshiftconfigv1 "github.com/openshift/api/config/v1"
	consolev1 "github.com/openshift/api/console/v1"
	operatorv1 "github.com/openshift/api/operator/v1"
	appsv1 "k8s.io/api/apps/v1"
	v1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/tools/reference"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	sdkapi "kubevirt.io/controller-lifecycle-operator-sdk/api"

	hcov1 "github.com/kubevirt/hyperconverged-cluster-operator/api/v1"
	fg "github.com/kubevirt/hyperconverged-cluster-operator/api/v1/featuregates"
	"github.com/kubevirt/hyperconverged-cluster-operator/controllers/common"
	"github.com/kubevirt/hyperconverged-cluster-operator/controllers/commontestutils"
	"github.com/kubevirt/hyperconverged-cluster-operator/controllers/operands"
	"github.com/kubevirt/hyperconverged-cluster-operator/pkg/nodeinfo"
	"github.com/kubevirt/hyperconverged-cluster-operator/pkg/ownresources"
	"github.com/kubevirt/hyperconverged-cluster-operator/pkg/tlssecprofile"
	hcoutil "github.com/kubevirt/hyperconverged-cluster-operator/pkg/util"
	"github.com/kubevirt/hyperconverged-cluster-operator/pkg/util/fake/clusterinfo"
)

var _ = Describe("Kubevirt Console Plugin", func() {
	var (
		hco *hcov1.HyperConverged
		req *common.HcoRequest
	)

	BeforeEach(func() {
		hco = commontestutils.NewHco()
		req = commontestutils.NewReq(hco)
	})

	Context("Console Plugin CR", func() {
		var expectedConsoleConfig = &operatorv1.Console{
			TypeMeta: metav1.TypeMeta{
				Kind:       "Console",
				APIVersion: "operator.openshift.io/v1",
			},
			ObjectMeta: metav1.ObjectMeta{
				Name: "cluster",
			},
		}

		It("should create plugin CR if not present", func() {
			expectedResource := NewKVConsolePlugin()
			cl := commontestutils.InitClient([]client.Object{})
			handler := NewKvUIPluginCRHandler(cl, commontestutils.GetScheme())

			res := handler.Ensure(req)
			Expect(res.UpgradeDone).To(BeTrue())
			Expect(res.Err).ToNot(HaveOccurred())

			foundResource := &consolev1.ConsolePlugin{}
			Expect(
				cl.Get(context.TODO(),
					types.NamespacedName{Name: expectedResource.Name, Namespace: expectedResource.Namespace},
					foundResource),
			).ToNot(HaveOccurred())
			Expect(foundResource.Name).To(Equal(expectedResource.Name))
			Expect(foundResource.Labels).To(HaveKeyWithValue(hcoutil.AppLabel, commontestutils.Name))
			Expect(foundResource.Namespace).To(Equal(expectedResource.Namespace))
		})

		It("should find plugin CR if present", func() {
			expectedResource := NewKVConsolePlugin()

			cl := commontestutils.InitClient([]client.Object{hco, expectedResource, expectedConsoleConfig})
			handler := NewKvUIPluginCRHandler(cl, commontestutils.GetScheme())

			res := handler.Ensure(req)
			Expect(res.UpgradeDone).To(BeFalse())
			Expect(res.Err).ToNot(HaveOccurred())

			// Check HCO's status
			Expect(hco.Status.RelatedObjects).ToNot(BeNil())
			objectRef, err := reference.GetReference(commontestutils.GetScheme(), expectedResource)
			Expect(err).ToNot(HaveOccurred())
			// ObjectReference should have been added
			Expect(hco.Status.RelatedObjects).To(ContainElement(*objectRef))
		})

		It("should reconcile plugin spec to default if changed", func() {
			expectedResource := NewKVConsolePlugin()
			outdatedResource := NewKVConsolePlugin()

			outdatedResource.Spec.Backend.Service.Port = int32(6666)
			outdatedResource.Spec.DisplayName = "fake plugin name"

			cl := commontestutils.InitClient([]client.Object{hco, outdatedResource, expectedConsoleConfig})
			handler := NewKvUIPluginCRHandler(cl, commontestutils.GetScheme())

			res := handler.Ensure(req)
			Expect(res.UpgradeDone).To(BeFalse())
			Expect(res.Updated).To(BeTrue())
			Expect(res.Err).ToNot(HaveOccurred())

			foundResource := &consolev1.ConsolePlugin{}
			Expect(
				cl.Get(context.TODO(),
					types.NamespacedName{Name: expectedResource.Name, Namespace: expectedResource.Namespace},
					foundResource),
			).ToNot(HaveOccurred())

			Expect(reflect.DeepEqual(expectedResource.Spec, foundResource.Spec)).To(BeTrue())

			// ObjectReference should have been updated
			Expect(hco.Status.RelatedObjects).ToNot(BeNil())
			objectRefOutdated, err := reference.GetReference(commontestutils.GetScheme(), outdatedResource)
			Expect(err).ToNot(HaveOccurred())
			objectRefFound, err := reference.GetReference(commontestutils.GetScheme(), foundResource)
			Expect(err).ToNot(HaveOccurred())
			Expect(hco.Status.RelatedObjects).ToNot(ContainElement(*objectRefOutdated))
			Expect(hco.Status.RelatedObjects).To(ContainElement(*objectRefFound))
		})

		It("should reconcile plugin labels to default if changed", func() {
			expectedResource := NewKVConsolePlugin()
			outdatedResource := NewKVConsolePlugin()

			outdatedResource.Labels[hcoutil.AppLabel] = "changed"

			cl := commontestutils.InitClient([]client.Object{hco, outdatedResource, expectedConsoleConfig})
			handler := NewKvUIPluginCRHandler(cl, commontestutils.GetScheme())

			res := handler.Ensure(req)
			Expect(res.UpgradeDone).To(BeFalse())
			Expect(res.Updated).To(BeTrue())
			Expect(res.Err).ToNot(HaveOccurred())

			foundResource := &consolev1.ConsolePlugin{}
			Expect(
				cl.Get(context.TODO(),
					types.NamespacedName{Name: expectedResource.Name, Namespace: expectedResource.Namespace},
					foundResource),
			).ToNot(HaveOccurred())

			Expect(reflect.DeepEqual(foundResource.Labels, expectedResource.Labels)).To(BeTrue())
		})

		It("should reconcile plugin labels to default if added", func() {
			expectedResource := NewKVConsolePlugin()
			outdatedResource := NewKVConsolePlugin()

			outdatedResource.Labels["app.kubernetes.io/managed-by"] = "something"
			// TODO: add another test for extra labels!

			cl := commontestutils.InitClient([]client.Object{hco, outdatedResource, expectedConsoleConfig})
			handler := NewKvUIPluginCRHandler(cl, commontestutils.GetScheme())

			res := handler.Ensure(req)
			Expect(res.UpgradeDone).To(BeFalse())
			Expect(res.Updated).To(BeTrue())
			Expect(res.Err).ToNot(HaveOccurred())

			foundResource := &consolev1.ConsolePlugin{}
			Expect(
				cl.Get(context.TODO(),
					types.NamespacedName{Name: expectedResource.Name, Namespace: expectedResource.Namespace},
					foundResource),
			).ToNot(HaveOccurred())

			Expect(reflect.DeepEqual(foundResource.Labels, expectedResource.Labels)).To(BeTrue())
		})

		It("should reconcile plugin labels to default if deleted", func() {
			expectedResource := NewKVConsolePlugin()
			outdatedResource := NewKVConsolePlugin()

			delete(outdatedResource.Labels, hcoutil.AppLabel)

			cl := commontestutils.InitClient([]client.Object{hco, outdatedResource, expectedConsoleConfig})
			handler := NewKvUIPluginCRHandler(cl, commontestutils.GetScheme())

			res := handler.Ensure(req)
			Expect(res.UpgradeDone).To(BeFalse())
			Expect(res.Updated).To(BeTrue())
			Expect(res.Err).ToNot(HaveOccurred())

			foundResource := &consolev1.ConsolePlugin{}
			Expect(
				cl.Get(context.TODO(),
					types.NamespacedName{Name: expectedResource.Name, Namespace: expectedResource.Namespace},
					foundResource),
			).ToNot(HaveOccurred())

			Expect(reflect.DeepEqual(foundResource.Labels, expectedResource.Labels)).To(BeTrue())
		})

		It("should reconcile managed labels to default without touching user added ones", func() {
			const userLabelKey = "userLabelKey"
			const userLabelValue = "userLabelValue"
			outdatedResource := NewKVConsolePlugin()
			expectedLabels := maps.Clone(outdatedResource.Labels)
			for k, v := range expectedLabels {
				outdatedResource.Labels[k] = "wrong_" + v
			}
			outdatedResource.Labels[userLabelKey] = userLabelValue

			cl := commontestutils.InitClient([]client.Object{hco, outdatedResource})
			handler := NewKvUIPluginCRHandler(cl, commontestutils.GetScheme())

			res := handler.Ensure(req)
			Expect(res.UpgradeDone).To(BeFalse())
			Expect(res.Updated).To(BeTrue())
			Expect(res.Err).ToNot(HaveOccurred())

			foundResource := &consolev1.ConsolePlugin{}
			Expect(
				cl.Get(context.TODO(),
					types.NamespacedName{Name: outdatedResource.Name, Namespace: outdatedResource.Namespace},
					foundResource),
			).ToNot(HaveOccurred())

			for k, v := range expectedLabels {
				Expect(foundResource.Labels).To(HaveKeyWithValue(k, v))
			}
			Expect(foundResource.Labels).To(HaveKeyWithValue(userLabelKey, userLabelValue))
		})

		It("should reconcile managed labels to default on label deletion without touching user added ones", func() {
			const userLabelKey = "userLabelKey"
			const userLabelValue = "userLabelValue"
			outdatedResource := newExpectedDeployment(hco)
			expectedLabels := maps.Clone(outdatedResource.Labels)
			removed := false
			for k := range outdatedResource.Labels {
				if !removed {
					delete(outdatedResource.Labels, k)
					removed = true
				}
			}
			outdatedResource.Labels[userLabelKey] = userLabelValue

			cl := commontestutils.InitClient([]client.Object{hco, outdatedResource})
			handler := operands.NewDeploymentHandler(cl, commontestutils.GetScheme(), newExpectedDeployment, "")

			res := handler.Ensure(req)
			Expect(res.UpgradeDone).To(BeFalse())
			Expect(res.Updated).To(BeTrue())
			Expect(res.Err).ToNot(HaveOccurred())

			foundResource := &appsv1.Deployment{}
			Expect(
				cl.Get(context.TODO(),
					types.NamespacedName{Name: outdatedResource.Name, Namespace: outdatedResource.Namespace},
					foundResource),
			).ToNot(HaveOccurred())

			for k, v := range expectedLabels {
				Expect(foundResource.Labels).To(HaveKeyWithValue(k, v))
			}
			Expect(foundResource.Labels).To(HaveKeyWithValue(userLabelKey, userLabelValue))
		})
	})

	Context("Console operator", func() {
		newConsoleWithLogos := func() *operatorv1.Console {
			console := &operatorv1.Console{
				TypeMeta: metav1.TypeMeta{
					Kind:       "Console",
					APIVersion: "operator.openshift.io/v1",
				},
				ObjectMeta: metav1.ObjectMeta{
					Name: "cluster",
				},
				Spec: operatorv1.ConsoleSpec{
					Plugins: []string{"monitoring-plugin"},
				},
			}
			console.Spec.Customization.Logos = []operatorv1.Logo{{
				Type: operatorv1.LogoTypeMasthead,
				Themes: []operatorv1.Theme{{
					Mode: operatorv1.ThemeModeDark,
					Source: operatorv1.FileReferenceSource{
						From: operatorv1.SourceTypeConfigMap,
						ConfigMap: &operatorv1.ConfigMapFileReference{
							Name: "custom-logos",
							Key:  "masthead.svg",
						},
					},
				}},
			}}
			return console
		}

		It("should enable the plugin without modifying custom logos", func() {
			console := newConsoleWithLogos()
			var patchData []byte

			cl := fake.NewClientBuilder().
				WithScheme(commontestutils.GetScheme()).
				WithObjects(console).
				WithStatusSubresource(console).
				WithInterceptorFuncs(interceptor.Funcs{
					Patch: func(ctx context.Context, underlyingClient client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
						data, err := patch.Data(obj)
						Expect(err).ToNot(HaveOccurred())
						patchData = data
						return underlyingClient.Patch(ctx, obj, patch, opts...)
					},
				}).
				Build()

			res := NewConsoleHandler(cl).Ensure(req)
			Expect(res.Updated).To(BeTrue())
			Expect(res.UpgradeDone).To(BeTrue())
			Expect(res.Err).ToNot(HaveOccurred())

			found := &operatorv1.Console{}
			Expect(cl.Get(context.TODO(), types.NamespacedName{Name: console.Name}, found)).To(Succeed())
			Expect(found.Spec.Plugins).To(Equal([]string{"monitoring-plugin", "kubevirt-plugin"}))
			Expect(found.Spec.Customization.Logos).To(Equal(console.Spec.Customization.Logos))

			var patchObject map[string]any
			Expect(json.Unmarshal(patchData, &patchObject)).To(Succeed())
			Expect(patchObject).To(HaveKey("metadata"))
			Expect(patchObject["metadata"]).To(HaveKey("resourceVersion"))
			patchSpec, ok := patchObject["spec"].(map[string]any)
			Expect(ok).To(BeTrue())
			Expect(patchSpec).To(HaveLen(1))
			Expect(patchSpec).To(HaveKey("plugins"))
		})

		It("should not patch the Console when the plugin is already enabled", func() {
			console := newConsoleWithLogos()
			console.Spec.Plugins = []string{"monitoring-plugin", "kubevirt-plugin"}
			patchCalled := false

			cl := fake.NewClientBuilder().
				WithScheme(commontestutils.GetScheme()).
				WithObjects(console).
				WithStatusSubresource(console).
				WithInterceptorFuncs(interceptor.Funcs{
					Patch: func(ctx context.Context, underlyingClient client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
						patchCalled = true
						return underlyingClient.Patch(ctx, obj, patch, opts...)
					},
				}).
				Build()

			res := NewConsoleHandler(cl).Ensure(req)
			Expect(res.Updated).To(BeFalse())
			Expect(res.UpgradeDone).To(BeTrue())
			Expect(res.Err).ToNot(HaveOccurred())
			Expect(patchCalled).To(BeFalse())

			found := &operatorv1.Console{}
			Expect(cl.Get(context.TODO(), types.NamespacedName{Name: console.Name}, found)).To(Succeed())
			Expect(found.Spec).To(Equal(console.Spec))
		})
	})

	Context("Console Plugin readiness condition", func() {
		It("should set condition to True when deployment is ready", func() {
			dep := NewKvUIPluginDeployment(hco)
			replicas := *dep.Spec.Replicas
			dep.Generation = 1
			dep.Status.ObservedGeneration = 1
			dep.Status.UpdatedReplicas = replicas
			dep.Status.ReadyReplicas = replicas
			dep.Status.Replicas = replicas
			cl := commontestutils.InitClient([]client.Object{hco, dep})

			handler := NewKvUIPluginDeploymentHandler(cl, commontestutils.GetScheme())
			res := handler.Ensure(req)

			Expect(res.Err).ToNot(HaveOccurred())
			Expect(meta.IsStatusConditionTrue(req.Instance.Status.Conditions, hcov1.ConditionKubevirtConsolePluginReady)).To(BeTrue())
			cond := meta.FindStatusCondition(req.Instance.Status.Conditions, hcov1.ConditionKubevirtConsolePluginReady)
			Expect(cond.Reason).To(Equal("DeploymentReady"))
			Expect(req.StatusDirty).To(BeTrue())
		})

		It("should set condition to False when deployment is not ready", func() {
			dep := NewKvUIPluginDeployment(hco)
			dep.Status.ReadyReplicas = 0
			dep.Status.Replicas = *dep.Spec.Replicas
			cl := commontestutils.InitClient([]client.Object{hco, dep})

			handler := NewKvUIPluginDeploymentHandler(cl, commontestutils.GetScheme())
			res := handler.Ensure(req)

			Expect(res.Err).ToNot(HaveOccurred())
			cond := meta.FindStatusCondition(req.Instance.Status.Conditions, hcov1.ConditionKubevirtConsolePluginReady)
			Expect(cond).ToNot(BeNil())
			Expect(cond.Status).To(Equal(metav1.ConditionFalse))
			Expect(cond.Reason).To(Equal("DeploymentNotReady"))
			Expect(cond.Message).To(Equal(fmt.Sprintf("%s: 0/%d replicas ready", dep.Name, *dep.Spec.Replicas)))
		})

		It("should set condition to False when deployment is just created", func() {
			cl := commontestutils.InitClient([]client.Object{hco})

			handler := NewKvUIPluginDeploymentHandler(cl, commontestutils.GetScheme())
			res := handler.Ensure(req)

			Expect(res.Err).ToNot(HaveOccurred())
			Expect(res.Created).To(BeTrue())
			cond := meta.FindStatusCondition(req.Instance.Status.Conditions, hcov1.ConditionKubevirtConsolePluginReady)
			Expect(cond).ToNot(BeNil())
			Expect(cond.Status).To(Equal(metav1.ConditionFalse))
			Expect(cond.Reason).To(Equal("DeploymentNotReady"))
		})
	})

	Context("Apiserver Proxy readiness condition", func() {
		It("should set condition to True when deployment is ready", func() {
			dep := NewKvUIProxyDeployment(hco)
			replicas := *dep.Spec.Replicas
			dep.Generation = 1
			dep.Status.ObservedGeneration = 1
			dep.Status.UpdatedReplicas = replicas
			dep.Status.ReadyReplicas = replicas
			dep.Status.Replicas = replicas
			cl := commontestutils.InitClient([]client.Object{hco, dep})

			handler := NewKvUIProxyDeploymentHandler(cl, commontestutils.GetScheme())
			res := handler.Ensure(req)

			Expect(res.Err).ToNot(HaveOccurred())
			Expect(meta.IsStatusConditionTrue(req.Instance.Status.Conditions, hcov1.ConditionKubevirtApiserverProxyReady)).To(BeTrue())
			cond := meta.FindStatusCondition(req.Instance.Status.Conditions, hcov1.ConditionKubevirtApiserverProxyReady)
			Expect(cond.Reason).To(Equal("DeploymentReady"))
			Expect(req.StatusDirty).To(BeTrue())
		})

		It("should set condition to False when deployment is not ready", func() {
			dep := NewKvUIProxyDeployment(hco)
			dep.Status.ReadyReplicas = 0
			dep.Status.Replicas = *dep.Spec.Replicas
			cl := commontestutils.InitClient([]client.Object{hco, dep})

			handler := NewKvUIProxyDeploymentHandler(cl, commontestutils.GetScheme())
			res := handler.Ensure(req)

			Expect(res.Err).ToNot(HaveOccurred())
			cond := meta.FindStatusCondition(req.Instance.Status.Conditions, hcov1.ConditionKubevirtApiserverProxyReady)
			Expect(cond).ToNot(BeNil())
			Expect(cond.Status).To(Equal(metav1.ConditionFalse))
			Expect(cond.Reason).To(Equal("DeploymentNotReady"))
			Expect(cond.Message).To(Equal(fmt.Sprintf("%s: 0/%d replicas ready", dep.Name, *dep.Spec.Replicas)))
		})

		It("should set condition to False when deployment is not found", func() {
			cl := commontestutils.InitClient([]client.Object{hco})
			// Force Get to return NotFound for the Deployment so the readiness
			// path observes a missing Deployment even after the inner handler creates it.
			cl.InitiateGetErrors(func(key client.ObjectKey) error {
				if key.Name == kvUIProxyDeploymentName {
					return apierrors.NewNotFound(appsv1.Resource("deployments"), key.Name)
				}
				return nil
			})

			handler := NewKvUIProxyDeploymentHandler(cl, commontestutils.GetScheme())
			res := handler.Ensure(req)

			Expect(res.Err).ToNot(HaveOccurred())
			cond := meta.FindStatusCondition(req.Instance.Status.Conditions, hcov1.ConditionKubevirtApiserverProxyReady)
			Expect(cond).ToNot(BeNil())
			Expect(cond.Status).To(Equal(metav1.ConditionFalse))
			Expect(cond.Reason).To(Equal("DeploymentNotFound"))
			Expect(cond.Message).To(Equal(kvUIProxyDeploymentName + " deployment not found"))
			Expect(req.StatusDirty).To(BeTrue())
		})
	})

	Context("Kubevirt Console Plugin and UI Proxy Deployments", func() {
		DescribeTable("should create if not present", func(appComponent hcoutil.AppComponent,
			deploymentManifestor func(*hcov1.HyperConverged) *appsv1.Deployment, handlerFunc func(cli client.Client, Scheme *runtime.Scheme) operands.Operand) {
			expectedResource := deploymentManifestor(hco)

			cl := commontestutils.InitClient([]client.Object{})
			handler := handlerFunc(cl, commontestutils.GetScheme())

			res := handler.Ensure(req)
			Expect(res.UpgradeDone).To(BeTrue())
			Expect(res.Err).ToNot(HaveOccurred())

			foundResource := &appsv1.Deployment{}
			Expect(
				cl.Get(context.TODO(),
					types.NamespacedName{Name: expectedResource.Name, Namespace: expectedResource.Namespace},
					foundResource),
			).To(Succeed())
			Expect(foundResource.Name).To(Equal(expectedResource.Name))
			Expect(foundResource.Labels).To(HaveKeyWithValue(hcoutil.AppLabel, commontestutils.Name))
			Expect(foundResource.Spec.Template.Labels).To(HaveKeyWithValue(hcoutil.AppLabel, commontestutils.Name))
			Expect(foundResource.Spec.Template.Labels).To(HaveKeyWithValue(hcoutil.AppLabelComponent, string(appComponent)))
			Expect(foundResource.Spec.Template.Labels).To(HaveKeyWithValue(hcoutil.AppLabelManagedBy, hcoutil.OperatorName))
			Expect(foundResource.Spec.Template.Labels).To(HaveKeyWithValue(hcoutil.AppLabelVersion, hcoutil.GetHcoKvIoVersion()))
			Expect(foundResource.Spec.Template.Labels).To(HaveKeyWithValue(hcoutil.AppLabelPartOf, hcoutil.HyperConvergedCluster))
			Expect(foundResource.Namespace).To(Equal(expectedResource.Namespace))
			Expect(reflect.DeepEqual(expectedResource.Spec, foundResource.Spec)).To(BeTrue())
		},
			Entry("plugin deployment", hcoutil.AppComponentUIPlugin, NewKvUIPluginDeployment, NewKvUIPluginDeploymentHandler),
			Entry("proxy deployment", hcoutil.AppComponentUIProxy, NewKvUIProxyDeployment, NewKvUIProxyDeploymentHandler),
		)

		DescribeTable("should find deployment if present", func(appComponent hcoutil.AppComponent,
			deploymentManifestor func(*hcov1.HyperConverged) *appsv1.Deployment, handlerFunc func(cli client.Client, Scheme *runtime.Scheme) operands.Operand) {
			expectedResource := deploymentManifestor(hco)

			cl := commontestutils.InitClient([]client.Object{hco, expectedResource})
			handler := handlerFunc(cl, commontestutils.GetScheme())

			res := handler.Ensure(req)
			Expect(res.UpgradeDone).To(BeFalse())
			Expect(res.Err).ToNot(HaveOccurred())

			foundResource := &appsv1.Deployment{}
			Expect(
				cl.Get(context.TODO(),
					types.NamespacedName{Name: expectedResource.Name, Namespace: expectedResource.Namespace},
					foundResource),
			).To(Succeed())

			// Check HCO's status
			Expect(hco.Status.RelatedObjects).ToNot(BeNil())
			objectRef, err := reference.GetReference(commontestutils.GetScheme(), foundResource)
			Expect(err).ToNot(HaveOccurred())
			// ObjectReference should have been added
			Expect(hco.Status.RelatedObjects).To(ContainElement(*objectRef))
		},
			Entry("plugin deployment", hcoutil.AppComponentUIPlugin, NewKvUIPluginDeployment, NewKvUIPluginDeploymentHandler),
			Entry("proxy deployment", hcoutil.AppComponentUIProxy, NewKvUIProxyDeployment, NewKvUIProxyDeploymentHandler),
		)

		DescribeTable("should reconcile deployment to default if changed - (updatable fields)", func(appComponent hcoutil.AppComponent,
			deploymentManifestor func(*hcov1.HyperConverged) *appsv1.Deployment, handlerFunc func(cli client.Client, Scheme *runtime.Scheme) operands.Operand) {
			expectedResource := deploymentManifestor(hco)
			outdatedResource := deploymentManifestor(hco)

			outdatedResource.UID = "oldObjectUID"
			outdatedResource.ResourceVersion = "1234"

			outdatedResource.Spec.Replicas = new(int32(123))
			outdatedResource.Spec.Template.Spec.Containers[0].Image = "quay.io/fake/image:latest"

			cl := commontestutils.InitClient([]client.Object{hco, outdatedResource})
			handler := handlerFunc(cl, commontestutils.GetScheme())

			res := handler.Ensure(req)
			Expect(res.UpgradeDone).To(BeFalse())
			Expect(res.Updated).To(BeTrue())
			Expect(res.Err).ToNot(HaveOccurred())

			foundResource := &appsv1.Deployment{}
			Expect(
				cl.Get(context.TODO(),
					types.NamespacedName{Name: expectedResource.Name, Namespace: expectedResource.Namespace},
					foundResource),
			).To(Succeed())

			Expect(foundResource.Spec.Replicas).ToNot(Equal(outdatedResource.Spec.Replicas))
			Expect(foundResource.Spec.Replicas).To(Equal(expectedResource.Spec.Replicas))
			Expect(foundResource.Spec.Template.Spec.Containers[0].Image).To(Equal(expectedResource.Spec.Template.Spec.Containers[0].Image))
			Expect(reflect.DeepEqual(expectedResource.Spec, foundResource.Spec)).To(BeTrue())

			// ObjectReference should have been updated
			Expect(hco.Status.RelatedObjects).ToNot(BeNil())
			objectRefOutdated, err := reference.GetReference(commontestutils.GetScheme(), outdatedResource)
			Expect(err).ToNot(HaveOccurred())
			objectRefFound, err := reference.GetReference(commontestutils.GetScheme(), foundResource)
			Expect(err).ToNot(HaveOccurred())
			Expect(hco.Status.RelatedObjects).ToNot(ContainElement(*objectRefOutdated))
			Expect(hco.Status.RelatedObjects).To(ContainElement(*objectRefFound))

			// let's check the object UID to Ensure that the object get updated and not deleted and recreated
			Expect(foundResource.GetUID()).To(Equal(types.UID("oldObjectUID")))
		},
			Entry("plugin deployment", hcoutil.AppComponentUIPlugin, NewKvUIPluginDeployment, NewKvUIPluginDeploymentHandler),
			Entry("proxy deployment", hcoutil.AppComponentUIProxy, NewKvUIProxyDeployment, NewKvUIProxyDeploymentHandler),
		)

		DescribeTable("should reconcile deployment to default if changed - (immutable fields)", func(appComponent hcoutil.AppComponent,
			deploymentManifestor func(*hcov1.HyperConverged) *appsv1.Deployment, handlerFunc func(cli client.Client, Scheme *runtime.Scheme) operands.Operand) {
			expectedResource := deploymentManifestor(hco)
			outdatedResource := deploymentManifestor(hco)

			outdatedResource.UID = "oldObjectUID"
			outdatedResource.ResourceVersion = "1234"

			outdatedResource.Labels[hcoutil.AppLabel] = "wrong label"
			outdatedResource.Spec.Selector.MatchLabels[hcoutil.AppLabel] = "wrong label"
			outdatedResource.Spec.Template.Labels[hcoutil.AppLabel] = "wrong label"

			cl := commontestutils.InitClient([]client.Object{hco, outdatedResource})
			handler := handlerFunc(cl, commontestutils.GetScheme())

			res := handler.Ensure(req)
			Expect(res.UpgradeDone).To(BeFalse())
			Expect(res.Updated).To(BeTrue())
			Expect(res.Err).ToNot(HaveOccurred())

			foundResource := &appsv1.Deployment{}
			Expect(
				cl.Get(context.TODO(),
					types.NamespacedName{Name: expectedResource.Name, Namespace: expectedResource.Namespace},
					foundResource),
			).To(Succeed())

			Expect(foundResource.Labels).ToNot(Equal(outdatedResource.Labels))
			Expect(foundResource.Labels).To(Equal(expectedResource.Labels))
			Expect(reflect.DeepEqual(expectedResource.Spec, foundResource.Spec)).To(BeTrue())

			// ObjectReference should have been updated
			Expect(hco.Status.RelatedObjects).ToNot(BeNil())
			objectRefOutdated, err := reference.GetReference(commontestutils.GetScheme(), outdatedResource)
			Expect(err).ToNot(HaveOccurred())
			objectRefFound, err := reference.GetReference(commontestutils.GetScheme(), foundResource)
			Expect(err).ToNot(HaveOccurred())
			Expect(hco.Status.RelatedObjects).ToNot(ContainElement(*objectRefOutdated))
			Expect(hco.Status.RelatedObjects).To(ContainElement(*objectRefFound))

			// let's check the object UID to Ensure that the object get really deleted and recreated
			Expect(foundResource.GetUID()).ToNot(Equal(types.UID("oldObjectUID")))
		},
			Entry("plugin deployment", hcoutil.AppComponentUIPlugin, NewKvUIPluginDeployment, NewKvUIPluginDeploymentHandler),
			Entry("proxy deployment", hcoutil.AppComponentUIProxy, NewKvUIProxyDeployment, NewKvUIProxyDeploymentHandler),
		)

		Context("Kubevirt UI configuration config maps", func() {
			var hco *hcov1.HyperConverged
			var req *common.HcoRequest

			BeforeEach(func() {
				hco = commontestutils.NewHco()
				req = commontestutils.NewReq(hco)
			})

			DescribeTable("should reconcile managed labels to default on label deletion without touching user added ones", func(appComponent hcoutil.AppComponent,
				cmManifestor func() *v1.ConfigMap, handlerFunc func(Client client.Client, Scheme *runtime.Scheme) operands.Operand) {
				const userLabelKey = "userLabelKey"
				const userLabelValue = "userLabelValue"

				outdatedResource := cmManifestor()

				expectedLabels := maps.Clone(outdatedResource.Labels)
				for k, v := range expectedLabels {
					outdatedResource.Labels[k] = "wrong_" + v
				}
				outdatedResource.Labels[userLabelKey] = userLabelValue

				cl := commontestutils.InitClient([]client.Object{hco, outdatedResource})
				handler := handlerFunc(cl, commontestutils.GetScheme())

				res := handler.Ensure(req)
				Expect(res.UpgradeDone).To(BeFalse())
				Expect(res.Err).ToNot(HaveOccurred())

				foundResource := &v1.ConfigMap{}
				Expect(
					cl.Get(context.TODO(),
						types.NamespacedName{Name: outdatedResource.Name, Namespace: outdatedResource.Namespace},
						foundResource),
				).To(Succeed())
				Expect(foundResource.Name).To(Equal(outdatedResource.Name))
				for k, v := range expectedLabels {
					Expect(foundResource.Labels).To(HaveKeyWithValue(k, v))
				}
				Expect(foundResource.Labels).To(HaveKeyWithValue(userLabelKey, userLabelValue))
			},
				Entry("user settings config", hcoutil.AppComponentUIConfig, NewKvUIUserSettingsCM, NewKvUIUserSettingsCMHandler),
				Entry("UI features config", hcoutil.AppComponentUIConfig, NewKvUIFeaturesCM, NewKvUIFeaturesCMHandler),
			)

			DescribeTable("should not reconcile UI settings config map data", func(appComponent hcoutil.AppComponent,
				cmManifestor func() *v1.ConfigMap, handlerFunc func(Client client.Client, Scheme *runtime.Scheme) operands.Operand, managedKeys []string) {
				const userAddedDataKey = "userAddedDataKey"
				const userAddedDataValue = "userAddedDataValue"

				outdatedResource := cmManifestor()

				modifiedData := maps.Clone(outdatedResource.Data)
				for k, v := range modifiedData {
					outdatedResource.Data[k] = "modified_" + v
				}
				outdatedResource.Data[userAddedDataKey] = userAddedDataValue

				managedSet := make(map[string]bool, len(managedKeys))
				for _, k := range managedKeys {
					managedSet[k] = true
				}

				cl := commontestutils.InitClient([]client.Object{hco, outdatedResource})
				handler := handlerFunc(cl, commontestutils.GetScheme())

				res := handler.Ensure(req)
				Expect(res.UpgradeDone).To(BeFalse())
				Expect(res.Err).ToNot(HaveOccurred())

				foundResource := &v1.ConfigMap{}
				Expect(
					cl.Get(context.TODO(),
						types.NamespacedName{Name: outdatedResource.Name, Namespace: outdatedResource.Namespace},
						foundResource),
				).To(Succeed())
				Expect(foundResource.Name).To(Equal(outdatedResource.Name))

				for k, v := range modifiedData {
					if managedSet[k] {
						Expect(foundResource.Data).To(HaveKeyWithValue(k, v))
					} else {
						Expect(foundResource.Data).To(HaveKeyWithValue(k, Equal("modified_"+v)))
					}
				}

				Expect(foundResource.Data).To(HaveKeyWithValue(userAddedDataKey, userAddedDataValue))
			},
				Entry("user settings config", hcoutil.AppComponentUIConfig, NewKvUIUserSettingsCM, NewKvUIUserSettingsCMHandler, []string(nil)),
				Entry("UI features config", hcoutil.AppComponentUIConfig, NewKvUIFeaturesCM, NewKvUIFeaturesCMHandler, []string{ipStackTypeKey, hcoVersionKey}),
			)

			It("omits the cloud identity provider on non-AWS clusters", func(ctx SpecContext) {
				previous := hcoutil.GetClusterInfo
				DeferCleanup(func() { hcoutil.GetClusterInfo = previous })
				hcoutil.GetClusterInfo = clusterinfo.NewGetClusterInfo(clusterinfo.WithIsOpenshift(true), clusterinfo.WithPlatformType(openshiftconfigv1.AzurePlatformType))
				cl := commontestutils.InitClient([]client.Object{hco})
				handler := NewKvUIFeaturesCMHandler(cl, commontestutils.GetScheme())
				Expect(handler.Ensure(req).Err).NotTo(HaveOccurred())
				cm := NewKvUIFeaturesCM()
				Expect(cl.Get(ctx, client.ObjectKeyFromObject(cm), cm)).To(Succeed())
				Expect(cm.Data).NotTo(HaveKey(cloudIdentityProviderKey))
			})
			It("updates cloud identity availability when ContainerPathVolumes is disabled", func(ctx SpecContext) {
				previous := hcoutil.GetClusterInfo
				DeferCleanup(func() { hcoutil.GetClusterInfo = previous })
				hcoutil.GetClusterInfo = clusterinfo.NewGetClusterInfo(clusterinfo.WithIsOpenshift(true), clusterinfo.WithPlatformType(openshiftconfigv1.AWSPlatformType))
				cl := commontestutils.InitClient([]client.Object{hco})
				handler := NewKvUIFeaturesCMHandler(cl, commontestutils.GetScheme())
				cm := NewKvUIFeaturesCM()
				Expect(handler.Ensure(req).Err).NotTo(HaveOccurred())
				Expect(cl.Get(ctx, client.ObjectKeyFromObject(cm), cm)).To(Succeed())
				Expect(cm.Data).To(HaveKeyWithValue(cloudIdentityProviderKey, "aws"))
				hco.Spec.FeatureGates = fg.HyperConvergedFeatureGates{{Name: kvContainerPathVolumes, State: new(fg.Disabled)}}
				handler.Reset()
				Expect(handler.Ensure(req).Err).NotTo(HaveOccurred())
				Expect(cl.Get(ctx, client.ObjectKeyFromObject(cm), cm)).To(Succeed())
				Expect(cm.Data).To(HaveKeyWithValue(cloudIdentityProviderKey, ""))
			})
			It("should include hcoVersion in UI features ConfigMap", func() {
				cm := NewKvUIFeaturesCM()
				Expect(cm.Data).To(HaveKeyWithValue("hcoVersion", ownresources.Version()))
			})
		})

		Context("KubeVirt UI Nginx ConfigMap (NewKVUINginxCM)", func() {
			It("should create nginx ConfigMap with default TLS when TLSSecurityProfile is nil", func() {
				Expect(hco.Spec.Security.TLSSecurityProfile).To(BeNil())
				cm, err := NewKVUINginxCM(hco)
				Expect(err).ToNot(HaveOccurred())
				Expect(cm).ToNot(BeNil())
				Expect(cm.Data).To(HaveKey(HavePrefix("nginx.conf")))
				nginxConf := getNginxConfigFromCM(cm)
				Expect(nginxConf).To(ContainSubstring("listen"))
				Expect(nginxConf).To(ContainSubstring("ssl_protocols"))
				Expect(nginxConf).To(ContainSubstring("ssl_ciphers"))
				Expect(nginxConf).To(ContainSubstring("ssl_ecdh_curve      secp256r1:secp384r1;"))
				Expect(nginxConf).NotTo(ContainSubstring("ssl_protocols ;"))
				Expect(nginxConf).NotTo(ContainSubstring("ssl_ciphers ;"))
			})

			It("should create nginx ConfigMap with Modern TLS profile", func() {
				hco.Spec.Security.TLSSecurityProfile = &openshiftconfigv1.TLSSecurityProfile{
					Type: openshiftconfigv1.TLSProfileModernType,
				}
				cm, err := NewKVUINginxCM(hco)
				Expect(err).ToNot(HaveOccurred())
				Expect(cm).ToNot(BeNil())
				Expect(cm.Data).To(HaveKey(HavePrefix("nginx.conf")))
				nginxConf := getNginxConfigFromCM(cm)
				Expect(nginxConf).To(MatchRegexp(`ssl_protocols +TLSv1\.3`))
				Expect(nginxConf).To(ContainSubstring("ssl_ecdh_curve      secp256r1:secp384r1;"))
				Expect(nginxConf).NotTo(ContainSubstring("ssl_ciphers ;"))
			})

			It("should create nginx ConfigMap with Intermediate TLS profile", func() {
				hco.Spec.Security.TLSSecurityProfile = &openshiftconfigv1.TLSSecurityProfile{
					Type: openshiftconfigv1.TLSProfileIntermediateType,
				}
				cm, err := NewKVUINginxCM(hco)
				Expect(err).ToNot(HaveOccurred())
				Expect(cm).ToNot(BeNil())
				Expect(cm.Data).To(HaveKey(HavePrefix("nginx.conf")))
				nginxConf := getNginxConfigFromCM(cm)
				Expect(nginxConf).To(ContainSubstring("ssl_protocols"))
				Expect(nginxConf).To(ContainSubstring("ssl_ciphers"))
				Expect(nginxConf).To(ContainSubstring("ssl_ecdh_curve      secp256r1:secp384r1;"))
				Expect(nginxConf).NotTo(ContainSubstring("ssl_protocols ;"))
				Expect(nginxConf).NotTo(ContainSubstring("ssl_ciphers ;"))
			})

			It("should create nginx ConfigMap with Custom TLS profile without groups", func() {
				hco.Spec.Security.TLSSecurityProfile = &openshiftconfigv1.TLSSecurityProfile{
					Type: openshiftconfigv1.TLSProfileCustomType,
					Custom: &openshiftconfigv1.CustomTLSProfile{
						TLSProfileSpec: openshiftconfigv1.TLSProfileSpec{
							MinTLSVersion: openshiftconfigv1.VersionTLS13,
							Ciphers:       []string{"TLS_AES_128_GCM_SHA256", "TLS_AES_256_GCM_SHA384"},
						},
					},
				}
				cm, err := NewKVUINginxCM(hco)
				Expect(err).ToNot(HaveOccurred())
				Expect(cm).ToNot(BeNil())
				Expect(cm.Data).To(HaveKey(HavePrefix("nginx.conf")))
				nginxConf := getNginxConfigFromCM(cm)
				Expect(nginxConf).To(MatchRegexp(`ssl_protocols +TLSv1\.3`))
				Expect(nginxConf).NotTo(ContainSubstring("ssl_ecdh_curve"))
				Expect(nginxConf).NotTo(ContainSubstring("ssl_ciphers"))
			})

			It("should create nginx ConfigMap with Custom TLS profile with groups", func() {
				hco.Spec.Security.TLSSecurityProfile = &openshiftconfigv1.TLSSecurityProfile{
					Type: openshiftconfigv1.TLSProfileCustomType,
					Custom: &openshiftconfigv1.CustomTLSProfile{
						TLSProfileSpec: openshiftconfigv1.TLSProfileSpec{
							MinTLSVersion: openshiftconfigv1.VersionTLS12,
							Ciphers:       openshiftconfigv1.TLSProfiles[openshiftconfigv1.TLSProfileIntermediateType].Ciphers,
							Groups: []openshiftconfigv1.TLSGroup{
								openshiftconfigv1.TLSGroupSecP384r1,
								openshiftconfigv1.TLSGroupSecP256r1,
							},
						},
					},
				}
				cm, err := NewKVUINginxCM(hco)
				Expect(err).ToNot(HaveOccurred())
				Expect(cm).ToNot(BeNil())
				Expect(cm.Data).To(HaveKey(HavePrefix("nginx.conf")))
				nginxConf := getNginxConfigFromCM(cm)
				Expect(nginxConf).To(ContainSubstring("ssl_ecdh_curve      secp384r1:secp256r1;"))
			})

			It("should not set non-FIPS groups groups", func() {
				hco.Spec.Security.TLSSecurityProfile = &openshiftconfigv1.TLSSecurityProfile{
					Type: openshiftconfigv1.TLSProfileCustomType,
					Custom: &openshiftconfigv1.CustomTLSProfile{
						TLSProfileSpec: openshiftconfigv1.TLSProfileSpec{
							MinTLSVersion: openshiftconfigv1.VersionTLS12,
							Ciphers:       openshiftconfigv1.TLSProfiles[openshiftconfigv1.TLSProfileIntermediateType].Ciphers,
							Groups: []openshiftconfigv1.TLSGroup{
								openshiftconfigv1.TLSGroupX25519, // should skip
								openshiftconfigv1.TLSGroupSecP256r1,
								openshiftconfigv1.TLSGroupX25519MLKEM768, // should skip
							},
						},
					},
				}
				cm, err := NewKVUINginxCM(hco)
				Expect(err).ToNot(HaveOccurred())
				Expect(cm).ToNot(BeNil())
				Expect(cm.Data).To(HaveKey(HavePrefix("nginx.conf")))
				nginxConf := getNginxConfigFromCM(cm)
				Expect(nginxConf).To(ContainSubstring("ssl_ecdh_curve      secp256r1;"))
			})

			It("should not emit empty ssl_protocols or ssl_ciphers directives", func() {
				cm, err := NewKVUINginxCM(hco)
				Expect(err).ToNot(HaveOccurred())
				Expect(cm.Data).To(HaveKey(HavePrefix("nginx.conf")))
				nginxConf := getNginxConfigFromCM(cm)
				Expect(nginxConf).NotTo(ContainSubstring("ssl_protocols ;"))
				Expect(nginxConf).NotTo(ContainSubstring("ssl_ciphers ;"))
				Expect(nginxConf).To(ContainSubstring("ssl_ecdh_curve"))
			})
		})

		Context("KubeVirt UI Plugin nginx config hashed CM key", func() {

			It("should change the hash when the TLS profile curves change", func() {
				DeferCleanup(func() {
					ngHash.reset()
				})

				hco.Spec.Security.TLSSecurityProfile = &openshiftconfigv1.TLSSecurityProfile{
					Type: openshiftconfigv1.TLSProfileCustomType,
					Custom: &openshiftconfigv1.CustomTLSProfile{
						TLSProfileSpec: openshiftconfigv1.TLSProfileSpec{
							MinTLSVersion: openshiftconfigv1.VersionTLS12,
							Ciphers:       openshiftconfigv1.TLSProfiles[openshiftconfigv1.TLSProfileIntermediateType].Ciphers,
							Groups:        []openshiftconfigv1.TLSGroup{openshiftconfigv1.TLSGroupSecP256r1},
						},
					},
				}

				ngHash.reset()
				cm, err := NewKVUINginxCM(hco)
				Expect(err).ToNot(HaveOccurred())
				Expect(cm.Data).To(HaveLen(1))
				firstCMKey := getNginxConfigKeyFromCM(cm)
				deployment := NewKvUIPluginDeployment(hco)
				firstVolKey, err := getNginxVolumeKey(deployment)
				Expect(err).ToNot(HaveOccurred())
				Expect(firstVolKey).ToNot(BeEmpty())
				Expect(firstVolKey).To(Equal(firstCMKey))

				ngHash.reset()
				hco.Spec.Security.TLSSecurityProfile.Custom.Groups = []openshiftconfigv1.TLSGroup{
					openshiftconfigv1.TLSGroupSecP256r1,
					openshiftconfigv1.TLSGroupSecP384r1,
				}
				cm, err = NewKVUINginxCM(hco)
				Expect(err).ToNot(HaveOccurred())
				Expect(cm.Data).To(HaveLen(1))
				secondCMKey := getNginxConfigKeyFromCM(cm)
				deployment = NewKvUIPluginDeployment(hco)
				secondVolKey, err := getNginxVolumeKey(deployment)
				Expect(err).ToNot(HaveOccurred())
				Expect(secondVolKey).ToNot(BeEmpty())
				Expect(secondVolKey).To(Equal(secondCMKey))

				Expect(secondCMKey).ToNot(Equal(firstCMKey))
			})

			It("should keep the hash stable for an unchanged TLS profile", func() {
				DeferCleanup(func() {
					ngHash.reset()
				})

				hco.Spec.Security.TLSSecurityProfile = &openshiftconfigv1.TLSSecurityProfile{
					Type: openshiftconfigv1.TLSProfileCustomType,
					Custom: &openshiftconfigv1.CustomTLSProfile{
						TLSProfileSpec: openshiftconfigv1.TLSProfileSpec{
							MinTLSVersion: openshiftconfigv1.VersionTLS12,
							Ciphers:       openshiftconfigv1.TLSProfiles[openshiftconfigv1.TLSProfileIntermediateType].Ciphers,
							Groups:        []openshiftconfigv1.TLSGroup{openshiftconfigv1.TLSGroupSecP256r1},
						},
					},
				}
				ngHash.reset()
				cm, err := NewKVUINginxCM(hco)
				Expect(err).ToNot(HaveOccurred())
				Expect(cm.Data).To(HaveLen(1))
				firstCMKey := getNginxConfigKeyFromCM(cm)
				deployment := NewKvUIPluginDeployment(hco)
				firstVolKey, err := getNginxVolumeKey(deployment)
				Expect(err).ToNot(HaveOccurred())
				Expect(firstVolKey).ToNot(BeEmpty())
				Expect(firstVolKey).To(Equal(firstCMKey))

				ngHash.reset()
				cm, err = NewKVUINginxCM(hco)
				Expect(err).ToNot(HaveOccurred())
				Expect(cm.Data).To(HaveLen(1))
				secondCMKey := getNginxConfigKeyFromCM(cm)
				deployment = NewKvUIPluginDeployment(hco)
				secondVolKey, err := getNginxVolumeKey(deployment)
				Expect(err).ToNot(HaveOccurred())
				Expect(secondVolKey).ToNot(BeEmpty())
				Expect(secondVolKey).To(Equal(secondCMKey))

				Expect(secondCMKey).To(Equal(firstCMKey))
			})

			It("should roll the plugin deployment when the TLS profile changes", func(ctx context.Context) {
				DeferCleanup(func() {
					ngHash.reset()
				})

				ngHash.reset()
				existingResource := NewKvUIPluginDeployment(hco)

				ngHash.reset()
				hco.Spec.Security.TLSSecurityProfile = &openshiftconfigv1.TLSSecurityProfile{
					Type: openshiftconfigv1.TLSProfileCustomType,
					Custom: &openshiftconfigv1.CustomTLSProfile{
						TLSProfileSpec: openshiftconfigv1.TLSProfileSpec{
							MinTLSVersion: openshiftconfigv1.VersionTLS12,
							Ciphers:       openshiftconfigv1.TLSProfiles[openshiftconfigv1.TLSProfileIntermediateType].Ciphers,
							Groups:        []openshiftconfigv1.TLSGroup{openshiftconfigv1.TLSGroupSecP256r1},
						},
					},
				}

				cl := commontestutils.InitClient([]client.Object{hco, existingResource})
				handler := NewKvUIPluginDeploymentHandler(cl, commontestutils.GetScheme())

				res := handler.Ensure(req)
				Expect(res.Err).ToNot(HaveOccurred())
				Expect(res.Updated).To(BeTrue())

				foundResource := &appsv1.Deployment{}
				Expect(cl.Get(ctx,
					types.NamespacedName{Name: existingResource.Name, Namespace: existingResource.Namespace},
					foundResource),
				).To(Succeed())

				beforeKey, err := getNginxVolumeKey(existingResource)
				Expect(err).ToNot(HaveOccurred())
				afterKey, err := getNginxVolumeKey(foundResource)
				Expect(err).ToNot(HaveOccurred())

				Expect(beforeKey).ToNot(BeEmpty())
				Expect(afterKey).ToNot(Equal(beforeKey))
			})

			It("should not roll the deployment for an unmanaged pod-template annotation", func() {
				existingResource := NewKvUIPluginDeployment(hco)
				existingResource.Spec.Template.Annotations["example.com/injected"] = "keep-me"

				cl := commontestutils.InitClient([]client.Object{hco, existingResource})
				handler := NewKvUIPluginDeploymentHandler(cl, commontestutils.GetScheme())

				res := handler.Ensure(req)
				Expect(res.Err).ToNot(HaveOccurred())
				Expect(res.Updated).To(BeFalse())
			})
		})

		Context("Node Placement", func() {
			DescribeTable("should add node placement if missing", func(appComponent hcoutil.AppComponent,
				deploymentManifestor func(*hcov1.HyperConverged) *appsv1.Deployment, handlerFunc func(cli client.Client, Scheme *runtime.Scheme) operands.Operand) {
				existingResource := deploymentManifestor(hco)

				commontestutils.SetNodeCustomPlacement(hco, commontestutils.NewOtherNodePlacement(), commontestutils.NewNodePlacement())

				cl := commontestutils.InitClient([]client.Object{hco, existingResource})
				handler := handlerFunc(cl, commontestutils.GetScheme())

				res := handler.Ensure(req)
				Expect(res.Created).To(BeFalse())
				Expect(res.Updated).To(BeTrue())
				Expect(res.Overwritten).To(BeFalse())
				Expect(res.UpgradeDone).To(BeFalse())
				Expect(res.Err).ToNot(HaveOccurred())

				foundResource := &appsv1.Deployment{}
				Expect(
					cl.Get(context.TODO(),
						types.NamespacedName{Name: existingResource.Name, Namespace: existingResource.Namespace},
						foundResource),
				).To(Succeed())

				Expect(existingResource.Spec.Template.Spec.NodeSelector).To(BeEmpty())
				Expect(existingResource.Spec.Template.Spec.Affinity).To(BeNil())
				Expect(existingResource.Spec.Template.Spec.Tolerations).To(BeEmpty())

				infra := hco.Spec.Deployment.NodePlacements.Infra
				Expect(foundResource.Spec.Template.Spec.NodeSelector).To(BeEquivalentTo(infra.NodeSelector))
				Expect(foundResource.Spec.Template.Spec.Affinity).To(BeEquivalentTo(infra.Affinity))
				Expect(foundResource.Spec.Template.Spec.Tolerations).To(BeEquivalentTo(infra.Tolerations))
			},
				Entry("plugin deployment", hcoutil.AppComponentUIPlugin, NewKvUIPluginDeployment, NewKvUIPluginDeploymentHandler),
				Entry("proxy deployment", hcoutil.AppComponentUIProxy, NewKvUIProxyDeployment, NewKvUIProxyDeploymentHandler),
			)

			DescribeTable("should remove node placement if missing in HCO CR", func(appComponent hcoutil.AppComponent,
				deploymentManifestor func(*hcov1.HyperConverged) *appsv1.Deployment, handlerFunc func(cli client.Client, Scheme *runtime.Scheme) operands.Operand) {
				hcoNodePlacement := commontestutils.NewHco()
				commontestutils.SetNodeCustomPlacement(hcoNodePlacement, commontestutils.NewOtherNodePlacement(), commontestutils.NewNodePlacement())

				existingResource := deploymentManifestor(hcoNodePlacement)

				cl := commontestutils.InitClient([]client.Object{hco, existingResource})
				handler := handlerFunc(cl, commontestutils.GetScheme())

				res := handler.Ensure(req)
				Expect(res.Created).To(BeFalse())
				Expect(res.Updated).To(BeTrue())
				Expect(res.Overwritten).To(BeFalse())
				Expect(res.UpgradeDone).To(BeFalse())
				Expect(res.Err).ToNot(HaveOccurred())

				foundResource := &appsv1.Deployment{}
				Expect(
					cl.Get(context.TODO(),
						types.NamespacedName{Name: existingResource.Name, Namespace: existingResource.Namespace},
						foundResource),
				).To(Succeed())

				Expect(existingResource.Spec.Template.Spec.NodeSelector).ToNot(BeEmpty())
				Expect(existingResource.Spec.Template.Spec.Affinity).ToNot(BeNil())
				Expect(existingResource.Spec.Template.Spec.Tolerations).ToNot(BeEmpty())
				Expect(foundResource.Spec.Template.Spec.NodeSelector).To(BeEmpty())
				Expect(foundResource.Spec.Template.Spec.Affinity).To(BeNil())
				Expect(foundResource.Spec.Template.Spec.Tolerations).To(BeEmpty())
				Expect(req.Conditions).To(BeEmpty())
			},
				Entry("plugin deployment", hcoutil.AppComponentUIPlugin, NewKvUIPluginDeployment, NewKvUIPluginDeploymentHandler),
				Entry("proxy deployment", hcoutil.AppComponentUIProxy, NewKvUIProxyDeployment, NewKvUIProxyDeploymentHandler),
			)

			DescribeTable("should modify node placement according to HCO CR", func(appComponent hcoutil.AppComponent,
				deploymentManifestor func(*hcov1.HyperConverged) *appsv1.Deployment, handlerFunc func(cli client.Client, Scheme *runtime.Scheme) operands.Operand) {
				commontestutils.SetNodeCustomPlacement(hco, commontestutils.NewOtherNodePlacement(), commontestutils.NewNodePlacement())

				existingResource := deploymentManifestor(hco)

				// now, modify HCO's node placement
				infra := hco.Spec.Deployment.NodePlacements.Infra
				infra.Tolerations = append(infra.Tolerations, v1.Toleration{
					Key: "key34", Operator: "operator34", Value: "value34", Effect: "effect34", TolerationSeconds: new(int64(34)),
				})
				infra.NodeSelector["key3"] = "something entirely else"

				cl := commontestutils.InitClient([]client.Object{hco, existingResource})
				handler := handlerFunc(cl, commontestutils.GetScheme())

				res := handler.Ensure(req)
				Expect(res.Created).To(BeFalse())
				Expect(res.Updated).To(BeTrue())
				Expect(res.Overwritten).To(BeFalse())
				Expect(res.UpgradeDone).To(BeFalse())
				Expect(res.Err).ToNot(HaveOccurred())

				foundResource := &appsv1.Deployment{}
				Expect(
					cl.Get(context.TODO(),
						types.NamespacedName{Name: existingResource.Name, Namespace: existingResource.Namespace},
						foundResource),
				).To(Succeed())

				Expect(existingResource.Spec.Template.Spec.Affinity.NodeAffinity).ToNot(BeNil())
				Expect(existingResource.Spec.Template.Spec.Tolerations).To(HaveLen(2))
				Expect(existingResource.Spec.Template.Spec.NodeSelector).To(HaveKeyWithValue("key3", "value3"))

				Expect(foundResource.Spec.Template.Spec.Affinity.NodeAffinity).ToNot(BeNil())
				Expect(foundResource.Spec.Template.Spec.Tolerations).To(HaveLen(3))
				Expect(foundResource.Spec.Template.Spec.NodeSelector).To(HaveKeyWithValue("key3", "something entirely else"))

				Expect(req.Conditions).To(BeEmpty())
			},
				Entry("plugin deployment", hcoutil.AppComponentUIPlugin, NewKvUIPluginDeployment, NewKvUIPluginDeploymentHandler),
				Entry("proxy deployment", hcoutil.AppComponentUIProxy, NewKvUIProxyDeployment, NewKvUIProxyDeploymentHandler),
			)

			DescribeTable("should overwrite node placement if directly set on Kubevirt Console Plugin Deployment", func(appComponent hcoutil.AppComponent,
				deploymentManifestor func(*hcov1.HyperConverged) *appsv1.Deployment, handlerFunc func(cli client.Client, Scheme *runtime.Scheme) operands.Operand) {
				commontestutils.SetNodeCustomPlacement(hco, commontestutils.NewOtherNodePlacement(), commontestutils.NewNodePlacement())
				existingResource := deploymentManifestor(hco)

				// mock a reconciliation triggered by a change in the deployment
				req.HCOTriggered = false

				// now, modify deployment Kubevirt Console Plugin Deployment node placement
				existingResource.Spec.Template.Spec.Tolerations = append(hco.Spec.Deployment.NodePlacements.Infra.Tolerations, v1.Toleration{
					Key: "key34", Operator: "operator34", Value: "value34", Effect: "effect34", TolerationSeconds: new(int64(34)),
				})
				existingResource.Spec.Template.Spec.NodeSelector["key3"] = "BADvalue3"

				cl := commontestutils.InitClient([]client.Object{hco, existingResource})
				handler := handlerFunc(cl, commontestutils.GetScheme())

				res := handler.Ensure(req)
				Expect(res.UpgradeDone).To(BeFalse())
				Expect(res.Updated).To(BeTrue())
				Expect(res.Overwritten).To(BeTrue())
				Expect(res.Err).ToNot(HaveOccurred())

				foundResource := &appsv1.Deployment{}
				Expect(
					cl.Get(context.TODO(),
						types.NamespacedName{Name: existingResource.Name, Namespace: existingResource.Namespace},
						foundResource),
				).To(Succeed())

				Expect(existingResource.Spec.Template.Spec.Tolerations).To(HaveLen(3))
				Expect(existingResource.Spec.Template.Spec.NodeSelector).To(HaveKeyWithValue("key3", "BADvalue3"))

				Expect(foundResource.Spec.Template.Spec.Tolerations).To(HaveLen(2))
				Expect(foundResource.Spec.Template.Spec.NodeSelector).To(HaveKeyWithValue("key3", "value3"))

				Expect(req.Conditions).To(BeEmpty())
			},
				Entry("plugin deployment", hcoutil.AppComponentUIPlugin, NewKvUIPluginDeployment, NewKvUIPluginDeploymentHandler),
				Entry("proxy deployment", hcoutil.AppComponentUIProxy, NewKvUIProxyDeployment, NewKvUIProxyDeploymentHandler),
			)

			DescribeTable("apply only NodeSelector if missing", func(appComponent hcoutil.AppComponent,
				deploymentManifestor func(converged *hcov1.HyperConverged) *appsv1.Deployment, handlerFunc func(cli client.Client, Scheme *runtime.Scheme) operands.Operand) {
				existingResource := deploymentManifestor(hco)

				hco.Spec.Deployment.NodePlacements = &hcov1.NodePlacements{
					Infra: &sdkapi.NodePlacement{
						NodeSelector: commontestutils.NewNodePlacement().NodeSelector,
					},
				}

				cl := commontestutils.InitClient([]client.Object{hco, existingResource})
				handler := handlerFunc(cl, commontestutils.GetScheme())

				res := handler.Ensure(req)
				Expect(res.Created).To(BeFalse())
				Expect(res.Updated).To(BeTrue())
				Expect(res.Overwritten).To(BeFalse())
				Expect(res.UpgradeDone).To(BeFalse())
				Expect(res.Err).ToNot(HaveOccurred())

				foundResource := &appsv1.Deployment{}
				Expect(
					cl.Get(context.TODO(),
						types.NamespacedName{Name: existingResource.Name, Namespace: existingResource.Namespace},
						foundResource),
				).To(Succeed())

				Expect(existingResource.Spec.Template.Spec.NodeSelector).To(BeEmpty())
				Expect(foundResource.Spec.Template.Spec.NodeSelector).To(BeEquivalentTo(hco.Spec.Deployment.NodePlacements.Infra.NodeSelector))
			},
				Entry("plugin deployment", hcoutil.AppComponentUIPlugin, NewKvUIPluginDeployment, NewKvUIPluginDeploymentHandler),
				Entry("proxy deployment", hcoutil.AppComponentUIProxy, NewKvUIProxyDeployment, NewKvUIProxyDeploymentHandler),
			)

			DescribeTable("apply only Affinity if missing", func(appComponent hcoutil.AppComponent,
				deploymentManifestor func(converged *hcov1.HyperConverged) *appsv1.Deployment, handlerFunc func(cli client.Client, Scheme *runtime.Scheme) operands.Operand) {
				existingResource := deploymentManifestor(hco)

				hco.Spec.Deployment.NodePlacements = &hcov1.NodePlacements{
					Infra: &sdkapi.NodePlacement{
						Affinity: commontestutils.NewNodePlacement().Affinity,
					},
				}

				cl := commontestutils.InitClient([]client.Object{hco, existingResource})
				handler := handlerFunc(cl, commontestutils.GetScheme())

				res := handler.Ensure(req)
				Expect(res.Created).To(BeFalse())
				Expect(res.Updated).To(BeTrue())
				Expect(res.Overwritten).To(BeFalse())
				Expect(res.UpgradeDone).To(BeFalse())
				Expect(res.Err).ToNot(HaveOccurred())

				foundResource := &appsv1.Deployment{}
				Expect(
					cl.Get(context.TODO(),
						types.NamespacedName{Name: existingResource.Name, Namespace: existingResource.Namespace},
						foundResource),
				).To(Succeed())

				Expect(existingResource.Spec.Template.Spec.Affinity).To(BeNil())
				Expect(foundResource.Spec.Template.Spec.Affinity).To(BeEquivalentTo(hco.Spec.Deployment.NodePlacements.Infra.Affinity))
			},
				Entry("plugin deployment", hcoutil.AppComponentUIPlugin, NewKvUIPluginDeployment, NewKvUIPluginDeploymentHandler),
				Entry("proxy deployment", hcoutil.AppComponentUIProxy, NewKvUIProxyDeployment, NewKvUIProxyDeploymentHandler),
			)

			DescribeTable("apply only Tolerations if missing", func(appComponent hcoutil.AppComponent,
				deploymentManifestor func(converged *hcov1.HyperConverged) *appsv1.Deployment, handlerFunc func(cli client.Client, Scheme *runtime.Scheme) operands.Operand) {
				existingResource := deploymentManifestor(hco)

				hco.Spec.Deployment.NodePlacements = &hcov1.NodePlacements{
					Infra: &sdkapi.NodePlacement{
						Tolerations: commontestutils.NewNodePlacement().Tolerations,
					},
				}

				cl := commontestutils.InitClient([]client.Object{hco, existingResource})
				handler := handlerFunc(cl, commontestutils.GetScheme())

				res := handler.Ensure(req)
				Expect(res.Created).To(BeFalse())
				Expect(res.Updated).To(BeTrue())
				Expect(res.Overwritten).To(BeFalse())
				Expect(res.UpgradeDone).To(BeFalse())
				Expect(res.Err).ToNot(HaveOccurred())

				foundResource := &appsv1.Deployment{}
				Expect(
					cl.Get(context.TODO(),
						types.NamespacedName{Name: existingResource.Name, Namespace: existingResource.Namespace},
						foundResource),
				).To(Succeed())

				Expect(existingResource.Spec.Template.Spec.Tolerations).To(BeEmpty())
				Expect(foundResource.Spec.Template.Spec.Tolerations).To(BeEquivalentTo(hco.Spec.Deployment.NodePlacements.Infra.Tolerations))
			},
				Entry("plugin deployment", hcoutil.AppComponentUIPlugin, NewKvUIPluginDeployment, NewKvUIPluginDeploymentHandler),
				Entry("proxy deployment", hcoutil.AppComponentUIProxy, NewKvUIProxyDeployment, NewKvUIProxyDeploymentHandler),
			)

			DescribeTable("apply PodAntiAffinity and two replicas if HighlyAvailable", func(ctx context.Context, appComponent hcoutil.AppComponent,
				deploymentManifestor func(converged *hcov1.HyperConverged) *appsv1.Deployment, handlerFunc func(cli client.Client, Scheme *runtime.Scheme) operands.Operand) {

				originalNodeInfoFunc := nodeinfo.IsInfrastructureHighlyAvailable
				nodeinfo.IsInfrastructureHighlyAvailable = func() bool {
					return true
				}

				DeferCleanup(func() {
					nodeinfo.IsInfrastructureHighlyAvailable = originalNodeInfoFunc
				})

				existingResource := deploymentManifestor(hco)

				hco.Spec.Deployment.NodePlacements = &hcov1.NodePlacements{
					Infra: nil,
				}
				existingResource.Spec.Template.Spec.Affinity = nil
				existingResource.Spec.Replicas = new(int32(1))

				cl := commontestutils.InitClient([]client.Object{hco, existingResource})
				handler := handlerFunc(cl, commontestutils.GetScheme())

				res := handler.Ensure(req)
				Expect(res.Created).To(BeFalse())
				Expect(res.Updated).To(BeTrue())
				Expect(res.Overwritten).To(BeFalse())
				Expect(res.UpgradeDone).To(BeFalse())
				Expect(res.Err).ToNot(HaveOccurred())

				foundResource := &appsv1.Deployment{}
				Expect(
					cl.Get(ctx,
						types.NamespacedName{Name: existingResource.Name, Namespace: existingResource.Namespace},
						foundResource),
				).To(Succeed())

				Expect(existingResource.Spec.Template.Spec.Affinity).To(BeNil())
				Expect(*existingResource.Spec.Replicas).To(Equal(int32(1)))

				expectedAffinity := expectedPodAntiAffinity(appComponent)
				Expect(foundResource.Spec.Template.Spec.Affinity).To(BeEquivalentTo(expectedAffinity))
				Expect(*foundResource.Spec.Replicas).To(Equal(int32(2)))
			},
				Entry("plugin deployment", hcoutil.AppComponentUIPlugin, NewKvUIPluginDeployment, NewKvUIPluginDeploymentHandler),
				Entry("proxy deployment", hcoutil.AppComponentUIProxy, NewKvUIProxyDeployment, NewKvUIProxyDeploymentHandler),
			)

			DescribeTable("use one replica on SNO", func(ctx context.Context, appComponent hcoutil.AppComponent,
				deploymentManifestor func(converged *hcov1.HyperConverged) *appsv1.Deployment, handlerFunc func(cli client.Client, Scheme *runtime.Scheme) operands.Operand) {

				commontestutils.SNONodeInfoMock()
				DeferCleanup(func() {
					commontestutils.ResetNodeInfoMocks()
				})

				existingResource := deploymentManifestor(hco)
				existingResource.Spec.Replicas = new(int32(3))

				cl := commontestutils.InitClient([]client.Object{hco, existingResource})
				handler := handlerFunc(cl, commontestutils.GetScheme())

				res := handler.Ensure(req)
				Expect(res.Created).To(BeFalse())
				Expect(res.Updated).To(BeTrue())
				Expect(res.Overwritten).To(BeFalse())
				Expect(res.UpgradeDone).To(BeFalse())
				Expect(res.Err).ToNot(HaveOccurred())

				foundResource := &appsv1.Deployment{}
				Expect(
					cl.Get(ctx,
						types.NamespacedName{Name: existingResource.Name, Namespace: existingResource.Namespace},
						foundResource),
				).To(Succeed())

				Expect(existingResource.Spec.Template.Spec.Affinity).To(BeNil())
				Expect(foundResource.Spec.Template.Spec.Affinity).To(BeNil())
				Expect(*foundResource.Spec.Replicas).To(Equal(int32(1)))
			},
				Entry("plugin deployment", hcoutil.AppComponentUIPlugin, NewKvUIPluginDeployment, NewKvUIPluginDeploymentHandler),
				Entry("proxy deployment", hcoutil.AppComponentUIProxy, NewKvUIProxyDeployment, NewKvUIProxyDeploymentHandler),
			)
		})

		Context("TLS Security Profile", func() {
			BeforeEach(func() {
				originalGetCipherSuitesFunc := tlssecprofile.GetCipherSuitesAndMinTLSVersionInGolangFormat
				originalGetGroupsInStringFormat := tlssecprofile.GetGroupsInStringFormat

				DeferCleanup(func() {
					tlssecprofile.GetCipherSuitesAndMinTLSVersionInGolangFormat = originalGetCipherSuitesFunc
					tlssecprofile.GetGroupsInStringFormat = originalGetGroupsInStringFormat
				})
			})

			It("should add TLS cipher suites, min TLS version and TLS curves args, when they are set", func() {
				tlssecprofile.GetCipherSuitesAndMinTLSVersionInGolangFormat = func(_ *openshiftconfigv1.TLSSecurityProfile) ([]uint16, uint16) {
					return []uint16{
						tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256,
						tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256,
					}, tls.VersionTLS12
				}
				tlssecprofile.GetGroupsInStringFormat = func(_ *openshiftconfigv1.TLSSecurityProfile) string {
					return "23,24"
				}

				deployment := NewKvUIProxyDeployment(hco)

				Expect(deployment.Spec.Template.Spec.Containers).To(HaveLen(1))
				args := deployment.Spec.Template.Spec.Containers[0].Args

				Expect(args).To(ContainElement("--tls-cipher-suites=49195,49199"))
				Expect(args).To(ContainElement("--tls-min-version=771"))
				Expect(args).To(ContainElement("--tls-curve-ids=23,24"))
			})

			It("should add only min TLS version arg when no ciphers are returned (TLS 1.3)", func() {
				tlssecprofile.GetCipherSuitesAndMinTLSVersionInGolangFormat = func(_ *openshiftconfigv1.TLSSecurityProfile) ([]uint16, uint16) {
					return []uint16{}, tls.VersionTLS13
				}

				tlssecprofile.GetGroupsInStringFormat = func(_ *openshiftconfigv1.TLSSecurityProfile) string {
					return ""
				}
				deployment := NewKvUIProxyDeployment(hco)

				Expect(deployment.Spec.Template.Spec.Containers).To(HaveLen(1))
				args := deployment.Spec.Template.Spec.Containers[0].Args

				hasCipherArg := slices.ContainsFunc(args, func(arg string) bool {
					return strings.HasPrefix(arg, "--tls-cipher-suites=")
				})
				hasCurveArg := slices.ContainsFunc(args, func(arg string) bool {
					return strings.HasPrefix(arg, "--tls-curve-ids=")
				})
				Expect(hasCipherArg).To(BeFalseBecause("should not have cipher suites arg when no ciphers are returned"))
				Expect(hasCurveArg).To(BeFalseBecause("should not have curve IDs arg when no curves are returned"))
				Expect(args).To(ContainElement("--tls-min-version=772"))
			})

			It("should add only --tls-min-version=0 arg when both ciphers and min version are zero values", func() {
				tlssecprofile.GetCipherSuitesAndMinTLSVersionInGolangFormat = func(_ *openshiftconfigv1.TLSSecurityProfile) ([]uint16, uint16) {
					return nil, 0
				}

				tlssecprofile.GetGroupsInStringFormat = func(_ *openshiftconfigv1.TLSSecurityProfile) string {
					return ""
				}

				deployment := NewKvUIProxyDeployment(hco)

				Expect(deployment.Spec.Template.Spec.Containers).To(HaveLen(1))
				args := deployment.Spec.Template.Spec.Containers[0].Args

				Expect(args).To(HaveLen(1))
				Expect(args[0]).ToNot(HavePrefix("--tls-cipher-suites="))
				Expect(args[0]).To(HavePrefix("--tls-min-version=0"))
			})

			It("should handle single cipher correctly", func() {
				tlssecprofile.GetCipherSuitesAndMinTLSVersionInGolangFormat = func(_ *openshiftconfigv1.TLSSecurityProfile) ([]uint16, uint16) {
					return []uint16{tls.TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384}, tls.VersionTLS12
				}
				tlssecprofile.GetGroupsInStringFormat = func(_ *openshiftconfigv1.TLSSecurityProfile) string {
					return "23"
				}

				deployment := NewKvUIProxyDeployment(hco)

				args := deployment.Spec.Template.Spec.Containers[0].Args
				Expect(args).To(ContainElement("--tls-cipher-suites=49196"))
				Expect(args).To(ContainElement("--tls-curve-ids=23"))
			})
		})
	})

	Context("Kubevirt Plugin and UI Proxy Service", func() {
		DescribeTable("should create service if not present",
			func(appComponent hcoutil.AppComponent, serviceManifestor func() *v1.Service) {
				var expectedResource *v1.Service
				var handler *operands.GenericOperand
				cl := commontestutils.InitClient([]client.Object{})
				expectedResource = serviceManifestor()
				handler = operands.NewServiceHandler(cl, commontestutils.GetScheme(), serviceManifestor())

				res := handler.Ensure(req)
				Expect(res.UpgradeDone).To(BeTrue())
				Expect(res.Err).ToNot(HaveOccurred())

				foundResource := &v1.Service{}
				Expect(
					cl.Get(context.TODO(),
						types.NamespacedName{Name: expectedResource.Name, Namespace: expectedResource.Namespace},
						foundResource),
				).To(Succeed())
				Expect(foundResource.Name).To(Equal(expectedResource.Name))
				Expect(foundResource.Labels).To(HaveKeyWithValue(hcoutil.AppLabel, commontestutils.Name))
				Expect(foundResource.Namespace).To(Equal(expectedResource.Namespace))
			},
			Entry("ui plugin service", hcoutil.AppComponentUIPlugin, NewKvUIPluginSvc),
			Entry("ui proxy service", hcoutil.AppComponentUIProxy, NewKvUIProxySvc),
		)

		DescribeTable("should find service if present",
			func(appComponent hcoutil.AppComponent, serviceManifestor func() *v1.Service) {
				expectedResource := serviceManifestor()
				cl := commontestutils.InitClient([]client.Object{hco, expectedResource})
				handler := operands.NewServiceHandler(cl, commontestutils.GetScheme(), serviceManifestor())

				res := handler.Ensure(req)
				Expect(res.UpgradeDone).To(BeFalse())
				Expect(res.Err).ToNot(HaveOccurred())

				foundResource := &v1.Service{}
				Expect(
					cl.Get(context.TODO(),
						types.NamespacedName{Name: expectedResource.Name, Namespace: expectedResource.Namespace},
						foundResource),
				).To(Succeed())

				// Check HCO's status
				Expect(hco.Status.RelatedObjects).ToNot(BeNil())
				objectRef, err := reference.GetReference(commontestutils.GetScheme(), foundResource)
				Expect(err).ToNot(HaveOccurred())
				// ObjectReference should have been added
				Expect(hco.Status.RelatedObjects).To(ContainElement(*objectRef))
			},
			Entry("ui plugin service", hcoutil.AppComponentUIPlugin, NewKvUIPluginSvc),
			Entry("ui proxy service", hcoutil.AppComponentUIProxy, NewKvUIProxySvc),
		)

		DescribeTable("should reconcile service to default if changed",
			func(appComponent hcoutil.AppComponent, serviceManifestor func() *v1.Service) {
				expectedResource := serviceManifestor()
				outdatedResource := serviceManifestor()

				outdatedResource.Labels[hcoutil.AppLabel] = "wrong label"
				outdatedResource.Spec.Ports[0].Port = 6666

				cl := commontestutils.InitClient([]client.Object{hco, outdatedResource})
				handler := operands.NewServiceHandler(cl, commontestutils.GetScheme(), serviceManifestor())

				res := handler.Ensure(req)
				Expect(res.UpgradeDone).To(BeFalse())
				Expect(res.Updated).To(BeTrue())
				Expect(res.Err).ToNot(HaveOccurred())

				foundResource := &v1.Service{}
				Expect(
					cl.Get(context.TODO(),
						types.NamespacedName{Name: expectedResource.Name, Namespace: expectedResource.Namespace},
						foundResource),
				).To(Succeed())

				Expect(foundResource.Labels).ToNot(Equal(outdatedResource.Labels))
				Expect(foundResource.Labels).To(Equal(expectedResource.Labels))
				Expect(foundResource.Spec.Ports).ToNot(Equal(outdatedResource.Spec.Ports))
				Expect(foundResource.Spec.Ports).To(Equal(expectedResource.Spec.Ports))

				// ObjectReference should have been updated
				Expect(hco.Status.RelatedObjects).ToNot(BeNil())
				objectRefOutdated, err := reference.GetReference(commontestutils.GetScheme(), outdatedResource)
				Expect(err).ToNot(HaveOccurred())
				objectRefFound, err := reference.GetReference(commontestutils.GetScheme(), foundResource)
				Expect(err).ToNot(HaveOccurred())
				Expect(hco.Status.RelatedObjects).ToNot(ContainElement(*objectRefOutdated))
				Expect(hco.Status.RelatedObjects).To(ContainElement(*objectRefFound))
			},
			Entry("ui plugin service", hcoutil.AppComponentUIPlugin, NewKvUIPluginSvc),
			Entry("ui proxy service", hcoutil.AppComponentUIProxy, NewKvUIProxySvc),
		)
	})

	Context("Kubevirt Plugin and UI Proxy With NetworkPolicies", func() {
		When("ShouldDeployNetworkPolicy returns true", func() {
			BeforeEach(func() {
				origFunc := common.ShouldDeployNetworkPolicy

				common.ShouldDeployNetworkPolicy = func() bool {
					return true
				}

				DeferCleanup(func() {
					common.ShouldDeployNetworkPolicy = origFunc
				})
			})

			It("should deploy NetworkPolicies for console plugin", func() {
				cl := commontestutils.InitClient([]client.Object{hco})
				handler := NewKVConsolePluginNetworkPolicyHandler(cl, commontestutils.GetScheme())

				res := handler.Ensure(req)
				Expect(res.Created).To(BeTrue())
				Expect(res.Err).ToNot(HaveOccurred())

				foundNP := &networkingv1.NetworkPolicy{}
				Expect(
					cl.Get(context.TODO(),
						types.NamespacedName{Name: "kubevirt-console-plugin-np", Namespace: hco.Namespace},
						foundNP),
				).To(Succeed())

				expectedNP := newKVConsolePluginNetworkPolicy()

				Expect(foundNP.Name).To(Equal(expectedNP.Name))
				Expect(foundNP.Namespace).To(Equal(expectedNP.Namespace))
				Expect(foundNP.Labels).To(Equal(expectedNP.Labels))

				Expect(foundNP.Spec).To(Equal(expectedNP.Spec))
			})

			It("should deploy NetworkPolicies for api-server proxy", func() {
				cl := commontestutils.InitClient([]client.Object{})
				handler := NewKVAPIServerProxyNetworkPolicyHandler(cl, commontestutils.GetScheme())

				res := handler.Ensure(req)
				Expect(res.UpgradeDone).To(BeTrue())
				Expect(res.Err).ToNot(HaveOccurred())

				foundResource := &networkingv1.NetworkPolicy{}
				Expect(
					cl.Get(context.TODO(),
						types.NamespacedName{Name: "kubevirt-apiserver-proxy-np", Namespace: hco.Namespace},
						foundResource),
				).To(Succeed())
				Expect(foundResource.Name).To(Equal("kubevirt-apiserver-proxy-np"))
				Expect(foundResource.Labels).To(HaveKeyWithValue(hcoutil.AppLabel, commontestutils.Name))
				Expect(foundResource.Namespace).To(Equal(hco.Namespace))
			})

			It("should update NetworkPolicies for console plugin, if it was modified", func() {
				expectedNP := newKVConsolePluginNetworkPolicy()

				existingNP := expectedNP.DeepCopy()
				existingNP.Spec.Egress = []networkingv1.NetworkPolicyEgressRule{
					{
						Ports: []networkingv1.NetworkPolicyPort{
							{
								Port: &intstr.IntOrString{Type: intstr.Int, IntVal: 8888},
							},
						},
					},
				}

				existingNP.Spec.Ingress[0].Ports = append(existingNP.Spec.Ingress[0].Ports, networkingv1.NetworkPolicyPort{
					Port: &intstr.IntOrString{Type: intstr.Int, IntVal: 8888},
				})

				existingNP.Labels[hcoutil.AppLabel] = "wrong-label"

				cl := commontestutils.InitClient([]client.Object{hco, existingNP})

				handler := NewKVConsolePluginNetworkPolicyHandler(cl, commontestutils.GetScheme())

				res := handler.Ensure(req)
				Expect(res.Created).To(BeFalse())
				Expect(res.Updated).To(BeTrue())
				Expect(res.Err).ToNot(HaveOccurred())

				foundNP := &networkingv1.NetworkPolicy{}
				Expect(
					cl.Get(context.TODO(),
						types.NamespacedName{Name: "kubevirt-console-plugin-np", Namespace: hco.Namespace},
						foundNP),
				).To(Succeed())

				Expect(foundNP.Name).To(Equal(expectedNP.Name))
				Expect(foundNP.Namespace).To(Equal(expectedNP.Namespace))
				Expect(foundNP.Labels).To(Equal(expectedNP.Labels))

				Expect(foundNP.Spec).To(Equal(expectedNP.Spec))

				Expect(foundNP.Labels).ToNot(HaveKeyWithValue(hcoutil.AppLabel, "wrong-label"))
				Expect(foundNP.Labels).To(Equal(expectedNP.Labels))

				// ObjectReference should have been updated
				Expect(hco.Status.RelatedObjects).ToNot(BeNil())
				objectRefOutdated, err := reference.GetReference(commontestutils.GetScheme(), existingNP)
				Expect(err).ToNot(HaveOccurred())
				objectRefFound, err := reference.GetReference(commontestutils.GetScheme(), foundNP)
				Expect(err).ToNot(HaveOccurred())
				Expect(hco.Status.RelatedObjects).ToNot(ContainElement(*objectRefOutdated))
				Expect(hco.Status.RelatedObjects).To(ContainElement(*objectRefFound))
			})

			It("should update NetworkPolicies for api-server proxy, if it was modified", func() {
				expectedNP := newKVAPIServerProxyNetworkPolicy()
				existingNP := expectedNP.DeepCopy()
				existingNP.Spec.Egress = []networkingv1.NetworkPolicyEgressRule{
					{
						Ports: []networkingv1.NetworkPolicyPort{
							{
								Port: &intstr.IntOrString{Type: intstr.Int, IntVal: 8888},
							},
						},
					},
				}

				existingNP.Spec.Ingress[0].Ports = append(existingNP.Spec.Ingress[0].Ports, networkingv1.NetworkPolicyPort{
					Port: &intstr.IntOrString{Type: intstr.Int, IntVal: 8888},
				})

				existingNP.Labels[hcoutil.AppLabel] = "wrong-label"

				cl := commontestutils.InitClient([]client.Object{hco, existingNP})
				handler := NewKVAPIServerProxyNetworkPolicyHandler(cl, commontestutils.GetScheme())

				res := handler.Ensure(req)
				Expect(res.UpgradeDone).To(BeFalse())
				Expect(res.Updated).To(BeTrue())
				Expect(res.Err).ToNot(HaveOccurred())

				foundNP := &networkingv1.NetworkPolicy{}
				Expect(
					cl.Get(context.TODO(),
						types.NamespacedName{Name: "kubevirt-apiserver-proxy-np", Namespace: hco.Namespace},
						foundNP),
				).To(Succeed())

				Expect(foundNP.Name).To(Equal(expectedNP.Name))
				Expect(foundNP.Namespace).To(Equal(expectedNP.Namespace))
				Expect(foundNP.Labels).To(Equal(expectedNP.Labels))

				Expect(foundNP.Spec).To(Equal(expectedNP.Spec))

				Expect(foundNP.Labels).ToNot(HaveKeyWithValue(hcoutil.AppLabel, "wrong-label"))
				Expect(foundNP.Labels).To(Equal(expectedNP.Labels))

				// ObjectReference should have been updated
				Expect(hco.Status.RelatedObjects).ToNot(BeNil())
				objectRefOutdated, err := reference.GetReference(commontestutils.GetScheme(), existingNP)
				Expect(err).ToNot(HaveOccurred())
				objectRefFound, err := reference.GetReference(commontestutils.GetScheme(), foundNP)
				Expect(err).ToNot(HaveOccurred())
				Expect(hco.Status.RelatedObjects).ToNot(ContainElement(*objectRefOutdated))
				Expect(hco.Status.RelatedObjects).To(ContainElement(*objectRefFound))
			})
		})

		When("ShouldDeployNetworkPolicy returns false", func() {
			BeforeEach(func() {
				origFunc := common.ShouldDeployNetworkPolicy

				common.ShouldDeployNetworkPolicy = func() bool {
					return false
				}

				DeferCleanup(func() {
					common.ShouldDeployNetworkPolicy = origFunc
				})
			})

			It("should not add the NetworkPolicies label to the api-server-proxy deployment", func() {
				apiServerProxyDeployment := NewKvUIProxyDeployment(hco)
				Expect(apiServerProxyDeployment.Spec.Template.Labels).ToNot(HaveKey(hcoutil.AllowEgressToDNSAndAPIServerLabel))
			})

			It("should not add the NetworkPolicies label to the console plugin deployment", func() {
				consolePluginDeployment := NewKvUIPluginDeployment(hco)
				Expect(consolePluginDeployment.Spec.Template.Labels).ToNot(HaveKey(hcoutil.AllowEgressToDNSAndAPIServerLabel))
			})
		})
	})
})

func expectedPodAntiAffinity(appComponent hcoutil.AppComponent) *v1.Affinity {
	return &v1.Affinity{
		PodAntiAffinity: &v1.PodAntiAffinity{
			PreferredDuringSchedulingIgnoredDuringExecution: []v1.WeightedPodAffinityTerm{
				{
					Weight: 90,
					PodAffinityTerm: v1.PodAffinityTerm{
						LabelSelector: &metav1.LabelSelector{
							MatchExpressions: []metav1.LabelSelectorRequirement{
								{
									Key:      hcoutil.AppLabelComponent,
									Operator: metav1.LabelSelectorOpIn,
									Values:   []string{string(appComponent)},
								},
							},
						},
						TopologyKey: v1.LabelHostname,
					},
				},
			},
		},
	}
}

func newExpectedDeployment(_ *hcov1.HyperConverged) *appsv1.Deployment {
	return &appsv1.Deployment{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Deployment",
			APIVersion: "apps/v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:   "modifiedDeployment",
			Labels: map[string]string{"key1": "value1"},
		},
		Spec: appsv1.DeploymentSpec{
			Selector: &metav1.LabelSelector{
				MatchLabels: map[string]string{"key1": "value1"},
			},
		},
	}
}

func getNginxConfigFromCM(cm *v1.ConfigMap) string {
	for k, v := range cm.Data {
		if strings.HasPrefix(k, nginxConfigFileName+".") {
			return v
		}
	}

	return ""
}

func getNginxConfigKeyFromCM(cm *v1.ConfigMap) string {
	for k := range cm.Data {
		if strings.HasPrefix(k, nginxConfigFileName+".") {
			return k
		}
	}

	return ""
}

func getNginxVolumeKey(dep *appsv1.Deployment) (string, error) {
	if dep == nil {
		return "", fmt.Errorf("deployment is nil")
	}

	idx := slices.IndexFunc(dep.Spec.Template.Spec.Volumes, func(volume v1.Volume) bool {
		return volume.Name == nginxConfigMapName
	})

	if idx == -1 {
		return "", fmt.Errorf("volume not found")
	}

	volume := dep.Spec.Template.Spec.Volumes[idx]
	if volume.ConfigMap == nil {
		return "", fmt.Errorf("should be a ConfigMap volume")
	}

	if len(volume.ConfigMap.Items) != 1 {
		return "", fmt.Errorf("expected 1 ConfigMap item")
	}

	return volume.ConfigMap.Items[0].Key, nil
}
