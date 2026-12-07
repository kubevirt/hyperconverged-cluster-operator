package hyperconverged

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"slices"

	"github.com/blang/semver/v4"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	consolev1 "github.com/openshift/api/console/v1"
	imagev1 "github.com/openshift/api/image/v1"
	securityv1 "github.com/openshift/api/security/v1"
	objectreferencesv1 "github.com/openshift/custom-resource-status/objectreferences/v1"
	admissionv1 "k8s.io/api/admissionregistration/v1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	v1 "k8s.io/api/networking/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimetav1 "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/reference"
	"sigs.k8s.io/controller-runtime/pkg/client"

	kubevirtv1 "kubevirt.io/api/core/v1"

	hcov1 "github.com/kubevirt/hyperconverged-cluster-operator/api/v1"
	"github.com/kubevirt/hyperconverged-cluster-operator/api/v1/featuregates"
	"github.com/kubevirt/hyperconverged-cluster-operator/controllers/common"
	"github.com/kubevirt/hyperconverged-cluster-operator/controllers/commontestutils"
	"github.com/kubevirt/hyperconverged-cluster-operator/controllers/operandhandler"
	"github.com/kubevirt/hyperconverged-cluster-operator/controllers/reqresolver"
	"github.com/kubevirt/hyperconverged-cluster-operator/pkg/monitoring/hyperconverged/metrics"
	fakeownresources "github.com/kubevirt/hyperconverged-cluster-operator/pkg/ownresources/fake"
	hcoutil "github.com/kubevirt/hyperconverged-cluster-operator/pkg/util"
	fakeclusterinfo "github.com/kubevirt/hyperconverged-cluster-operator/pkg/util/fake/clusterinfo"
	"github.com/kubevirt/hyperconverged-cluster-operator/version"
)

var _ = Describe("Upgrade Mode", func() {
	var (
		oldVersion          string // to be sure to cover v2v CRDs removal during upgrades
		newHCOVersion       string
		oldComponentVersion string
		newComponentVersion string
		expected            *BasicExpected
		origConditions      []metav1.Condition
		okConds             []metav1.Condition
	)

	BeforeEach(func() {
		getClusterInfo := hcoutil.GetClusterInfo
		fakeownresources.OLMV0OwnResourcesMock()

		origOperatorCondVarName := os.Getenv(hcoutil.OperatorConditionNameEnvVar)
		origVirtIOWinContainer := os.Getenv(hcoutil.VirtioWinImageEnvV)
		origVersion := os.Getenv(hcoutil.HcoKvIoVersionName)

		hcoutil.GetClusterInfo = func() hcoutil.ClusterInfo {
			return commontestutils.ClusterInfoMock{}
		}
		Expect(os.Setenv(hcoutil.OperatorConditionNameEnvVar, "OPERATOR_CONDITION")).To(Succeed())
		Expect(os.Setenv(hcoutil.VirtioWinImageEnvV, commontestutils.VirtioWinImage)).To(Succeed())
		Expect(os.Setenv(hcoutil.HcoKvIoVersionName, version.Version)).To(Succeed())

		reqresolver.GeneratePlaceHolders()

		newHCOVersion = version.Version
		oldComponentVersion = version.Version

		verComp := semver.MustParse(version.Version)
		verComp.Patch += 3
		newComponentVersion = verComp.String()

		verComp = semver.MustParse(version.Version)
		verComp.Minor--
		oldVersion = verComp.String()

		// this is used for version label and the tests below
		// assumes there is no change in labels. Therefore, it should be
		// set before getBasicDeployment so that the existing resource can
		// have the correct labels
		Expect(os.Setenv(hcoutil.HcoKvIoVersionName, newHCOVersion)).To(Succeed())

		expected = getBasicDeployment()
		origConditions = expected.hco.Status.Conditions
		okConds = expected.hco.Status.Conditions

		expected.kv.Status.ObservedKubeVirtVersion = newComponentVersion
		Expect(os.Setenv(hcoutil.KubevirtVersionEnvV, newComponentVersion)).To(Succeed())

		expected.cdi.Status.ObservedVersion = newComponentVersion
		Expect(os.Setenv(hcoutil.CdiVersionEnvV, newComponentVersion)).To(Succeed())

		expected.cna.Status.ObservedVersion = newComponentVersion
		Expect(os.Setenv(hcoutil.CnaoVersionEnvV, newComponentVersion)).To(Succeed())

		Expect(os.Setenv(hcoutil.SspVersionEnvV, newComponentVersion)).To(Succeed())
		expected.ssp.Status.ObservedVersion = newComponentVersion

		expected.migController.Status.ObservedVersion = newComponentVersion
		Expect(os.Setenv(hcoutil.MigrationOperatorVersionEnvV, newComponentVersion)).To(Succeed())

		expected.vmFileRestore.Status.ObservedVersion = newComponentVersion
		Expect(os.Setenv(hcoutil.VMFileRestoreOperatorVersionEnvV, newComponentVersion)).To(Succeed())

		Expect(os.Setenv(hcoutil.AaqVersionEnvV, newComponentVersion)).To(Succeed())

		expected.hco.Status.Conditions = origConditions

		DeferCleanup(func() {
			hcoutil.GetClusterInfo = getClusterInfo
			fakeownresources.ResetOwnResources()

			Expect(os.Setenv(hcoutil.OperatorConditionNameEnvVar, origOperatorCondVarName)).To(Succeed())
			Expect(os.Setenv(hcoutil.VirtioWinImageEnvV, origVirtIOWinContainer)).To(Succeed())
			Expect(os.Setenv(hcoutil.HcoKvIoVersionName, origVersion)).To(Succeed())
		})
	})

	It("Should update OperatorCondition Upgradeable to False", func() {
		_ = commontestutils.GetScheme() // ensure the scheme is loaded so this test can be focused

		// old HCO Version is set
		UpdateVersion(&expected.hco.Status, hcoVersionName, oldVersion)

		cl := expected.initClient()
		r := initReconciler(cl, nil)

		r.ownVersion = cmp.Or(os.Getenv(hcoutil.HcoKvIoVersionName), version.Version)

		_, err := r.Reconcile(context.TODO(), request)
		Expect(err).ToNot(HaveOccurred())

		validateOperatorCondition(r, metav1.ConditionFalse, hcoutil.UpgradeableUpgradingReason, hcoutil.UpgradeableUpgradingMessage)
	})

	It("Should update HCO Version Id in the CR on init", func() {

		expected.hco.Status.Conditions = nil

		cl := expected.initClient()
		foundResource, _, requeue := doReconcile(cl, expected.hco, nil)
		Expect(requeue).To(BeTrue())
		checkAvailability(foundResource, metav1.ConditionFalse)

		for _, cond := range foundResource.Status.Conditions {
			if cond.Type == hcov1.ConditionAvailable {
				Expect(cond.Reason).To(Equal("Init"))
				break
			}
		}
		ver, ok := GetVersion(&foundResource.Status, hcoVersionName)
		Expect(ok).To(BeTrue())
		Expect(ver).To(Equal(newHCOVersion))

		expected.hco.Status.Conditions = okConds
	})

	It("detect upgrade existing HCO Version", func() {
		// old HCO Version is set
		UpdateVersion(&expected.hco.Status, hcoVersionName, oldVersion)

		// CDI is not ready
		expected.cdi.Status.Conditions = getGenericProgressingConditions()

		cl := expected.initClient()
		foundResource, reconciler, requeue := doReconcile(cl, expected.hco, nil)
		Expect(requeue).To(BeTrue())
		checkAvailability(foundResource, metav1.ConditionFalse)
		// check that the HCO version is not set, because upgrade is not completed
		ver, ok := GetVersion(&foundResource.Status, hcoVersionName)
		Expect(ok).To(BeTrue())
		Expect(ver).To(Equal(oldVersion))

		// ensure we are not hot-looping setting the version
		_, reconciler, requeue = doReconcile(cl, expected.hco, reconciler)
		Expect(requeue).To(BeFalse())

		validateOperatorCondition(reconciler, metav1.ConditionFalse, hcoutil.UpgradeableUpgradingReason, hcoutil.UpgradeableUpgradingMessage)

		// now, complete the upgrade
		expected.cdi.Status.Conditions = getGenericCompletedConditions()
		cl = expected.initClient()
		foundResource, reconciler, requeue = doReconcile(cl, expected.hco, reconciler)
		Expect(requeue).To(BeTrue())
		checkAvailability(foundResource, metav1.ConditionTrue)

		ver, ok = GetVersion(&foundResource.Status, hcoVersionName)
		Expect(ok).To(BeTrue())
		Expect(ver).To(Equal(oldVersion))
		cond := apimetav1.FindStatusCondition(foundResource.Status.Conditions, hcov1.ConditionProgressing)
		Expect(cond.Status).To(BeEquivalentTo(metav1.ConditionTrue))

		// Call again, to start complete the upgrade
		// check that the image Id is set, now, when upgrade is completed
		foundResource, reconciler, requeue = doReconcile(cl, expected.hco, reconciler)
		Expect(requeue).To(BeFalse())
		checkAvailability(foundResource, metav1.ConditionTrue)

		ver, ok = GetVersion(&foundResource.Status, hcoVersionName)
		Expect(ok).To(BeTrue())
		Expect(ver).To(Equal(newHCOVersion))
		cond = apimetav1.FindStatusCondition(foundResource.Status.Conditions, hcov1.ConditionProgressing)
		Expect(cond.Status).To(BeEquivalentTo(metav1.ConditionFalse))
		validateOperatorCondition(reconciler, metav1.ConditionTrue, hcoutil.UpgradeableAllowReason, hcoutil.UpgradeableAllowMessage)

		// Call again, to start complete the upgrade
		// check that the image Id is set, now, when upgrade is completed
		_, _, requeue = doReconcile(cl, expected.hco, reconciler)
		Expect(requeue).To(BeFalse())
		validateOperatorCondition(reconciler, metav1.ConditionTrue, hcoutil.UpgradeableAllowReason, hcoutil.UpgradeableAllowMessage)
	})

	It("don't increase the overwrittenModifications metric during upgrade", func() {
		// old HCO Version is set
		UpdateVersion(&expected.hco.Status, hcoVersionName, oldVersion)

		// CDI is not ready
		expected.cdi.Status.Conditions = getGenericProgressingConditions()
		expected.cdi.Spec.Config.FeatureGates = []string{"fake_feature_gate"}

		cl := expected.initClient()
		r := initReconciler(cl, nil)

		rq := reqresolver.GetSecondaryCRRequest()

		counterValueBefore, err := metrics.GetOverwrittenModificationsCount(expected.cdi.Kind, expected.cdi.Name)
		Expect(err).ToNot(HaveOccurred())

		result, err := r.Reconcile(context.Background(), rq)
		Expect(err).ToNot(HaveOccurred())
		Expect(result.RequeueAfter).To(Equal(requeueAfter))

		foundHC := &hcov1.HyperConverged{}
		Expect(
			cl.Get(context.TODO(),
				types.NamespacedName{Name: expected.hco.Name, Namespace: expected.hco.Namespace},
				foundHC),
		).ToNot(HaveOccurred())

		// check that the HCO version is not set, because upgrade is not completed
		ver, ok := GetVersion(&foundHC.Status, hcoVersionName)
		Expect(ok).To(BeTrue())
		Expect(ver).To(Equal(oldVersion))

		counterValueAfter, err := metrics.GetOverwrittenModificationsCount(expected.cdi.Kind, expected.cdi.Name)
		Expect(err).ToNot(HaveOccurred())
		Expect(counterValueAfter).To(Equal(counterValueBefore))
	})

	DescribeTable(
		"be tolerant parsing parse version",
		func(testHcoVersion string, acceptableVersion bool, errorMessage string) {
			foundResource := &hcov1.HyperConverged{}
			UpdateVersion(&expected.hco.Status, hcoVersionName, testHcoVersion)

			cl := expected.initClient()

			r := initReconciler(cl, nil)
			r.firstLoop = false
			r.ownVersion = newHCOVersion

			res, err := r.Reconcile(context.TODO(), request)
			Expect(
				cl.Get(context.TODO(),
					types.NamespacedName{Name: request.Name, Namespace: request.Namespace},
					foundResource),
			).To(Succeed())
			ver, ok := GetVersion(&foundResource.Status, hcoVersionName)

			if acceptableVersion {
				Expect(err).ToNot(HaveOccurred())
				Expect(res.RequeueAfter).To(Equal(requeueAfter))
				Expect(ok).To(BeTrue())
				Expect(ver).To(Equal(testHcoVersion))
				// reconcile again to complete the upgrade
				res, err = r.Reconcile(context.TODO(), request)
				Expect(err).ToNot(HaveOccurred())
				Expect(res.RequeueAfter).To(BeZero())
				Expect(
					cl.Get(context.TODO(),
						types.NamespacedName{Name: request.Name, Namespace: request.Namespace},
						foundResource),
				).To(Succeed())
				ver, ok = GetVersion(&foundResource.Status, hcoVersionName)
				Expect(ok).To(BeTrue())
				Expect(ver).To(Equal(newHCOVersion))
			} else {
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring(errorMessage))
				Expect(res.IsZero()).To(BeTrueBecause("when returning error, the result must be empty"))
				Expect(ok).To(BeTrue())
				Expect(ver).To(Equal(testHcoVersion))
				// try a second time
				res, err = r.Reconcile(context.TODO(), request)
				Expect(err).To(MatchError(ContainSubstring(errorMessage)))
				Expect(res.IsZero()).To(BeTrueBecause("when returning error, the result must be empty"))
				Expect(
					cl.Get(context.TODO(),
						types.NamespacedName{Name: request.Name, Namespace: request.Namespace},
						foundResource),
				).To(Succeed())
				ver, ok = GetVersion(&foundResource.Status, hcoVersionName)
				Expect(ok).To(BeTrue())
				Expect(ver).To(Equal(testHcoVersion))
				// and a third
				res, err = r.Reconcile(context.TODO(), request)
				Expect(err).To(MatchError(ContainSubstring(errorMessage)))
				Expect(res.IsZero()).To(BeTrueBecause("when returning error, the result must be empty"))
				Expect(
					cl.Get(context.TODO(),
						types.NamespacedName{Name: request.Name, Namespace: request.Namespace},
						foundResource),
				).To(Succeed())
				ver, ok = GetVersion(&foundResource.Status, hcoVersionName)
				Expect(ok).To(BeTrue())
				Expect(ver).To(Equal(testHcoVersion))
			}
		},
		Entry(
			"semver",
			"1.11.0",
			true,
			"",
		),
		Entry(
			"semver with leading spaces",
			"  1.11.0",
			true,
			"",
		),
		Entry(
			"semver with trailing spaces",
			"1.11.0  ",
			true,
			"",
		),
		Entry(
			"semver with leading and trailing spaces",
			"  1.11.0  ",
			true,
			"",
		),
		Entry(
			"quasi semver with leading v",
			"  v1.11.0  ",
			true,
			"",
		),
		Entry(
			"quasi semver with leading v",
			"v1.11.0",
			true,
			"",
		),
		Entry(
			"only major and minor",
			"1.11",
			true,
			"",
		),
		Entry(
			"only major",
			"1",
			true,
			"",
		),
		Entry(
			"only major with leading v",
			"v1",
			true,
			"",
		),
		Entry(
			"additional zeros",
			"0000001.0000012.000000",
			true,
			"",
		),
		Entry(
			"negative numbers",
			"-1.7.0",
			false,
			"Invalid character(s) found in major number",
		),
		Entry(
			"additional dots",
			"1...12..0",
			false,
			"invalid syntax",
		),
		Entry(
			"x.y.z",
			"x.y.z",
			false,
			"Invalid character(s) found in",
		),
		Entry(
			"completely broken version",
			"completelyBrokenVersion",
			false,
			"Invalid character(s) found in major number",
		),
	)

	It("detect upgrade w/o HCO Version", func() {
		// CDI is not ready
		expected.cdi.Status.Conditions = getGenericProgressingConditions()
		expected.hco.Status.Versions = nil

		cl := expected.initClient()
		foundResource, reconciler, requeue := doReconcile(cl, expected.hco, nil)
		Expect(requeue).To(BeTrue())
		checkAvailability(foundResource, metav1.ConditionFalse)

		expected.hco = foundResource
		cl = expected.initClient()
		foundResource, reconciler, requeue = doReconcile(cl, expected.hco, reconciler)
		Expect(requeue).To(BeFalse())
		checkAvailability(foundResource, metav1.ConditionFalse)

		// check that the image Id is not set, because upgrade is not completed
		ver, ok := GetVersion(&foundResource.Status, hcoVersionName)
		_, _ = fmt.Fprintln(GinkgoWriter, "foundResource.Status.Versions", foundResource.Status.Versions)
		Expect(ok).To(BeFalse())
		Expect(ver).To(BeEmpty())

		// now, complete the upgrade
		expected.cdi.Status.Conditions = getGenericCompletedConditions()
		expected.hco = foundResource
		cl = expected.initClient()
		foundResource, _, requeue = doReconcile(cl, expected.hco, reconciler)
		Expect(requeue).To(BeFalse())
		checkAvailability(foundResource, metav1.ConditionTrue)

		_, ok = GetVersion(&foundResource.Status, hcoVersionName)
		Expect(ok).To(BeTrue())
		cond := apimetav1.FindStatusCondition(foundResource.Status.Conditions, hcov1.ConditionProgressing)
		Expect(cond.Status).To(BeEquivalentTo(metav1.ConditionFalse))

		ver, ok = GetVersion(&foundResource.Status, hcoVersionName)
		Expect(ok).To(BeTrue())
		Expect(ver).To(Equal(newHCOVersion))

		cond = apimetav1.FindStatusCondition(foundResource.Status.Conditions, hcov1.ConditionProgressing)
		Expect(cond.Status).To(BeEquivalentTo(metav1.ConditionFalse))
	})

	DescribeTable(
		"don't complete upgrade if a component version is not match to the component's version env ver",
		func(makeComponentNotReady, makeComponentReady, updateComponentVersion func()) {
			_ = os.Setenv(hcoutil.HcoKvIoVersionName, newHCOVersion)

			// old HCO Version is set
			UpdateVersion(&expected.hco.Status, hcoVersionName, oldVersion)

			makeComponentNotReady()

			cl := expected.initClient()
			foundResource, reconciler, requeue := doReconcile(cl, expected.hco, nil)
			Expect(requeue).To(BeTrue())
			checkAvailability(foundResource, metav1.ConditionFalse)

			expected.hco = foundResource
			cl = expected.initClient()
			foundResource, reconciler, requeue = doReconcile(cl, expected.hco, reconciler)
			Expect(requeue).To(BeFalse())
			checkAvailability(foundResource, metav1.ConditionFalse)

			// check that the image Id is not set, because upgrade is not completed
			ver, ok := GetVersion(&foundResource.Status, hcoVersionName)
			Expect(ok).To(BeTrue())
			Expect(ver).To(Equal(oldVersion))
			cond := apimetav1.FindStatusCondition(foundResource.Status.Conditions, hcov1.ConditionProgressing)
			Expect(cond.Status).To(BeEquivalentTo(metav1.ConditionTrue))
			Expect(cond.Reason).To(Equal("HCOUpgrading"))
			Expect(cond.Message).To(Equal("HCO is now upgrading to version " + newHCOVersion))

			// system health should remain healthy during upgrade progression
			verifySystemHealthStatusHealthy(foundResource)

			// check that the upgrade is not done if the not all the versions are match.
			// Conditions are valid
			makeComponentReady()

			expected.hco = foundResource
			cl = expected.initClient()
			foundResource, reconciler, requeue = doReconcile(cl, expected.hco, reconciler)
			Expect(requeue).To(BeFalse())
			checkAvailability(foundResource, metav1.ConditionTrue)

			// check that the image Id is set, now, when upgrade is completed
			ver, ok = GetVersion(&foundResource.Status, hcoVersionName)
			Expect(ok).To(BeTrue())
			Expect(ver).To(Equal(oldVersion))
			cond = apimetav1.FindStatusCondition(foundResource.Status.Conditions, hcov1.ConditionProgressing)
			Expect(cond.Status).To(BeEquivalentTo(metav1.ConditionTrue))
			Expect(cond.Reason).To(Equal("HCOUpgrading"))
			Expect(cond.Message).To(Equal("HCO is now upgrading to version " + newHCOVersion))

			// system health should remain healthy during upgrade progression
			verifySystemHealthStatusHealthy(foundResource)

			// now, complete the upgrade
			updateComponentVersion()

			expected.hco = foundResource
			cl = expected.initClient()
			foundResource, _, requeue = doReconcile(cl, expected.hco, reconciler)
			Expect(requeue).To(BeFalse())
			checkAvailability(foundResource, metav1.ConditionTrue)

			// check that the image Id is set, now, when upgrade is completed
			ver, ok = GetVersion(&foundResource.Status, hcoVersionName)
			Expect(ok).To(BeTrue())
			Expect(ver).To(Equal(newHCOVersion))
			cond = apimetav1.FindStatusCondition(foundResource.Status.Conditions, hcov1.ConditionProgressing)
			Expect(cond.Status).To(BeEquivalentTo(metav1.ConditionFalse))
			Expect(cond.Reason).To(Equal("ReconcileCompleted"))
		},
		Entry(
			"don't complete upgrade if kubevirt version is not match to the kubevirt version env ver",
			func() {
				expected.kv.Status.ObservedKubeVirtVersion = oldComponentVersion
				expected.kv.Status.Conditions[0].Status = "False"
			},
			func() {
				expected.kv.Status.Conditions[0].Status = "True"
			},
			func() {
				expected.kv.Status.ObservedKubeVirtVersion = newComponentVersion
			},
		),
		Entry(
			"don't complete upgrade if CDI version is not match to the CDI version env ver",
			func() {
				expected.cdi.Status.ObservedVersion = oldComponentVersion
				// CDI is not ready
				expected.cdi.Status.Conditions = getGenericProgressingConditions()
			},
			func() {
				// CDI is now ready
				expected.cdi.Status.Conditions = getGenericCompletedConditions()
			},
			func() {
				expected.cdi.Status.ObservedVersion = newComponentVersion
			},
		),
		Entry(
			"don't complete upgrade if CNA version is not match to the CNA version env ver",
			func() {
				expected.cna.Status.ObservedVersion = oldComponentVersion
				// CNA is not ready
				expected.cna.Status.Conditions = getGenericProgressingConditions()
			},
			func() {
				// CNA is now ready
				expected.cna.Status.Conditions = getGenericCompletedConditions()
			},
			func() {
				expected.cna.Status.ObservedVersion = newComponentVersion
			},
		),
	)

	Context("apply upgrade patches", func() {
		DescribeTable("containerPathVolumes defaults and opt-outs on v1 upgrades", func(gates featuregates.HyperConvergedFeatureGates, enabled bool) {
			UpdateVersion(&expected.hco.Status, hcoVersionName, "1.19.0")
			expected.hco.Spec.FeatureGates = gates
			originalGates := expected.hco.DeepCopy().Spec.FeatureGates
			expected.kv.Spec.Configuration.DeveloperConfiguration.FeatureGates = slices.DeleteFunc(
				expected.kv.Spec.Configuration.DeveloperConfiguration.FeatureGates,
				func(name string) bool { return name == "ContainerPathVolumes" },
			)

			cl := expected.initClient()
			_, reconciler, requeue := doReconcile(cl, expected.hco, nil)
			Expect(requeue).To(BeTrue())
			foundResource, _, requeue := doReconcile(cl, expected.hco, reconciler)
			Expect(requeue).To(BeFalse())
			Expect(foundResource.Spec.FeatureGates).To(Equal(originalGates))
			Expect(foundResource.Spec.FeatureGates.IsEnabled("containerPathVolumes")).To(Equal(enabled))

			kv := &kubevirtv1.KubeVirt{}
			Expect(cl.Get(context.Background(), client.ObjectKeyFromObject(expected.kv), kv)).To(Succeed())
			Expect(slices.Contains(kv.Spec.Configuration.DeveloperConfiguration.FeatureGates, "ContainerPathVolumes")).To(Equal(enabled))
		},
			Entry("omitted gates use the new enabled default", nil, true),
			Entry("omitted gate with unrelated settings", featuregates.HyperConvergedFeatureGates{
				{Name: "downwardMetrics", State: new(featuregates.Enabled)},
				{Name: "declarativeHotplugVolumes", State: new(featuregates.Disabled)},
			}, true),
			Entry("explicit opt-out is preserved", featuregates.HyperConvergedFeatureGates{
				{Name: "containerPathVolumes", State: new(featuregates.Disabled)},
			}, false),
			Entry("mixed-case opt-out and unrelated settings are preserved", featuregates.HyperConvergedFeatureGates{
				{Name: "downwardMetrics", State: new(featuregates.Enabled)},
				{Name: "ContainerPathVolumes", State: new(featuregates.Disabled)},
				{Name: "declarativeHotplugVolumes", State: new(featuregates.Disabled)},
			}, false),
			Entry("explicit enablement is preserved", featuregates.HyperConvergedFeatureGates{
				{Name: "containerPathVolumes", State: new(featuregates.Enabled)},
			}, true),
		)

		It("should apply spec patch when upgrading from an affected version", func() {
			UpdateVersion(&expected.hco.Status, hcoVersionName, "1.16.5")
			expected.hco.Spec.Virtualization.VirtualMachineOptions.DisableFreePageReporting = new(false)

			cl := expected.initClient()
			_, reconciler, requeue := doReconcile(cl, expected.hco, nil)
			Expect(requeue).To(BeTrue())
			foundResource, _, requeue := doReconcile(cl, expected.hco, reconciler)
			Expect(requeue).To(BeTrue())
			_, _, requeue = doReconcile(cl, expected.hco, reconciler)
			Expect(requeue).To(BeFalse())
			Expect(foundResource.Spec.Virtualization.VirtualMachineOptions.DisableFreePageReporting).To(HaveValue(BeTrue()))
		})

		It("should not apply spec patch when upgrading from an unaffected version", func() {
			UpdateVersion(&expected.hco.Status, hcoVersionName, oldVersion)
			expected.hco.Spec.Virtualization.VirtualMachineOptions.DisableFreePageReporting = new(false)

			cl := expected.initClient()
			_, reconciler, requeue := doReconcile(cl, expected.hco, nil)
			Expect(requeue).To(BeTrue())
			foundResource, _, requeue := doReconcile(cl, expected.hco, reconciler)
			Expect(requeue).To(BeFalse())
			Expect(foundResource.Spec.Virtualization.VirtualMachineOptions.DisableFreePageReporting).To(HaveValue(BeFalse()))
		})

		It("should skip test+replace patch when test value does not match", func() {
			UpdateVersion(&expected.hco.Status, hcoVersionName, "1.16.5")
			expected.hco.Spec.Virtualization.VirtualMachineOptions.DisableFreePageReporting = new(true)

			cl := expected.initClient()
			_, reconciler, requeue := doReconcile(cl, expected.hco, nil)
			Expect(requeue).To(BeTrue())
			foundResource, _, requeue := doReconcile(cl, expected.hco, reconciler)
			Expect(requeue).To(BeFalse())
			Expect(foundResource.Spec.Virtualization.VirtualMachineOptions.DisableFreePageReporting).To(HaveValue(BeTrue()))
		})

		It("should update completionTimeoutPerGiB from old default on upgrade", func() {
			UpdateVersion(&expected.hco.Status, hcoVersionName, "1.18.5")
			expected.hco.Spec.Virtualization.LiveMigrationConfig.CompletionTimeoutPerGiB = new(int64(150))

			cl := expected.initClient()
			_, reconciler, requeue := doReconcile(cl, expected.hco, nil)
			Expect(requeue).To(BeTrue())
			foundResource, _, requeue := doReconcile(cl, expected.hco, reconciler)
			Expect(requeue).To(BeTrue())
			_, _, requeue = doReconcile(cl, expected.hco, reconciler)
			Expect(requeue).To(BeFalse())
			Expect(foundResource.Spec.Virtualization.LiveMigrationConfig.CompletionTimeoutPerGiB).To(HaveValue(BeEquivalentTo(20)))
		})

		It("should not update completionTimeoutPerGiB when user customized the value", func() {
			UpdateVersion(&expected.hco.Status, hcoVersionName, "1.18.5")
			expected.hco.Spec.Virtualization.LiveMigrationConfig.CompletionTimeoutPerGiB = new(int64(800))

			cl := expected.initClient()
			_, reconciler, requeue := doReconcile(cl, expected.hco, nil)
			Expect(requeue).To(BeTrue())
			foundResource, _, requeue := doReconcile(cl, expected.hco, reconciler)
			Expect(requeue).To(BeFalse())
			Expect(foundResource.Spec.Virtualization.LiveMigrationConfig.CompletionTimeoutPerGiB).To(HaveValue(BeEquivalentTo(800)))
		})

		It("should update memoryOvercommitPercentage from old default on upgrade", func() {
			UpdateVersion(&expected.hco.Status, hcoVersionName, "1.19.5")
			expected.hco.Spec.Virtualization.HigherWorkloadDensity = &hcov1.HigherWorkloadDensityConfiguration{
				MemoryOvercommitPercentage: 100,
			}

			cl := expected.initClient()
			_, reconciler, requeue := doReconcile(cl, expected.hco, nil)
			Expect(requeue).To(BeTrue())
			foundResource, _, requeue := doReconcile(cl, expected.hco, reconciler)
			Expect(requeue).To(BeTrue())
			_, _, requeue = doReconcile(cl, expected.hco, reconciler)
			Expect(requeue).To(BeFalse())
			Expect(foundResource.Spec.Virtualization.HigherWorkloadDensity).NotTo(BeNil())
			Expect(foundResource.Spec.Virtualization.HigherWorkloadDensity.MemoryOvercommitPercentage).To(Equal(110))
		})

		It("should not update memoryOvercommitPercentage when user customized the value", func() {
			UpdateVersion(&expected.hco.Status, hcoVersionName, "1.19.5")
			expected.hco.Spec.Virtualization.HigherWorkloadDensity = &hcov1.HigherWorkloadDensityConfiguration{
				MemoryOvercommitPercentage: 800,
			}

			cl := expected.initClient()
			_, reconciler, requeue := doReconcile(cl, expected.hco, nil)
			Expect(requeue).To(BeTrue())
			foundResource, _, requeue := doReconcile(cl, expected.hco, reconciler)
			Expect(requeue).To(BeFalse())
			Expect(foundResource.Spec.Virtualization.HigherWorkloadDensity).NotTo(BeNil())
			Expect(foundResource.Spec.Virtualization.HigherWorkloadDensity.MemoryOvercommitPercentage).To(Equal(800))
		})

		It("should not update memoryOvercommitPercentage when upgrading from an unaffected version", func() {
			UpdateVersion(&expected.hco.Status, hcoVersionName, "1.20.0")
			expected.hco.Spec.Virtualization.HigherWorkloadDensity = &hcov1.HigherWorkloadDensityConfiguration{
				MemoryOvercommitPercentage: 100,
			}

			cl := expected.initClient()
			foundResource, _, requeue := doReconcile(cl, expected.hco, nil)
			Expect(requeue).To(BeFalse())
			Expect(foundResource.Spec.Virtualization.HigherWorkloadDensity).NotTo(BeNil())
			Expect(foundResource.Spec.Virtualization.HigherWorkloadDensity.MemoryOvercommitPercentage).To(Equal(100))
		})
	})

	Context("remove old quickstart guides", func() {
		It("should drop old quickstart guide", func() {
			const oldQSName = "old-quickstart-guide"
			UpdateVersion(&expected.hco.Status, hcoVersionName, oldVersion)

			oldQs := &consolev1.ConsoleQuickStart{
				ObjectMeta: metav1.ObjectMeta{
					Name: oldQSName,
					Labels: map[string]string{
						hcoutil.AppLabel:          expected.hco.Name,
						hcoutil.AppLabelManagedBy: hcoutil.OperatorName,
					},
				},
			}

			kvRef, err := reference.GetReference(commontestutils.GetScheme(), expected.kv)
			Expect(err).ToNot(HaveOccurred())
			Expect(objectreferencesv1.SetObjectReference(&expected.hco.Status.RelatedObjects, *kvRef)).ToNot(HaveOccurred())

			oldQsRef, err := reference.GetReference(commontestutils.GetScheme(), oldQs)
			Expect(err).ToNot(HaveOccurred())
			Expect(objectreferencesv1.SetObjectReference(&expected.hco.Status.RelatedObjects, *oldQsRef)).ToNot(HaveOccurred())

			resources := append(expected.toArray(), oldQs)

			cl := commontestutils.InitClient(resources)
			foundResource, _, requeue := doReconcile(cl, expected.hco, nil)
			Expect(requeue).To(BeTrue())
			checkAvailability(foundResource, metav1.ConditionTrue)

			foundOldQs := &consolev1.ConsoleQuickStart{
				ObjectMeta: metav1.ObjectMeta{
					Name: "old-quickstart-guide",
				},
			}
			Expect(cl.Get(context.Background(), client.ObjectKeyFromObject(oldQs), foundOldQs)).To(HaveOccurred())

			Expect(searchInRelatedObjects(foundResource.Status.RelatedObjects, "ConsoleQuickStart", oldQSName)).To(BeFalse())
		})
	})

	Context("remove old ImageStream guides", func() {
		It("should drop old ImageStream guide", func() {
			const oldISName = "old-imagestream-guide"
			UpdateVersion(&expected.hco.Status, hcoVersionName, oldVersion)

			oldIs := &imagev1.ImageStream{
				ObjectMeta: metav1.ObjectMeta{
					Name:      oldISName,
					Namespace: "some-namespace",
					Labels: map[string]string{
						hcoutil.AppLabel:          expected.hco.Name,
						hcoutil.AppLabelManagedBy: hcoutil.OperatorName,
					},
				},
			}

			kvRef, err := reference.GetReference(commontestutils.GetScheme(), expected.kv)
			Expect(err).ToNot(HaveOccurred())
			Expect(objectreferencesv1.SetObjectReference(&expected.hco.Status.RelatedObjects, *kvRef)).ToNot(HaveOccurred())

			oldQsRef, err := reference.GetReference(commontestutils.GetScheme(), oldIs)
			Expect(err).ToNot(HaveOccurred())
			Expect(objectreferencesv1.SetObjectReference(&expected.hco.Status.RelatedObjects, *oldQsRef)).ToNot(HaveOccurred())

			resources := append(expected.toArray(), oldIs)

			cl := commontestutils.InitClient(resources)
			foundResource, _, requeue := doReconcile(cl, expected.hco, nil)
			Expect(requeue).To(BeTrue())
			checkAvailability(foundResource, metav1.ConditionTrue)

			foundOldQs := &consolev1.ConsoleQuickStart{
				ObjectMeta: metav1.ObjectMeta{
					Name: "old-quickstart-guide",
				},
			}
			Expect(cl.Get(context.Background(), client.ObjectKeyFromObject(oldIs), foundOldQs)).To(HaveOccurred())

			Expect(searchInRelatedObjects(foundResource.Status.RelatedObjects, "ConsoleQuickStart", oldISName)).To(BeFalse())
		})
	})

	Context("remove leftovers on upgrades", func() {
		const cniName = "passt-binding-cni"
		const iommufdName = "iommufd-device-plugin"

		var (
			dsToBeRemoved     *appsv1.DaemonSet
			nadToBeRemoved    *unstructured.Unstructured
			saToBeRemoved     *corev1.ServiceAccount
			sccToBeRemoved    *securityv1.SecurityContextConstraints
			dsToNotBeRemoved  *appsv1.DaemonSet
			nadToNotBeRemoved *unstructured.Unstructured
			saToNotBeRemoved  *corev1.ServiceAccount
			sccToNotBeRemoved *securityv1.SecurityContextConstraints

			iommufdDsToBeRemoved  *appsv1.DaemonSet
			iommufdSaToBeRemoved  *corev1.ServiceAccount
			iommufdSccToBeRemoved *securityv1.SecurityContextConstraints

			waspDSToBeRemoved                 *appsv1.DaemonSet
			waspSCCToBeRemoved                *securityv1.SecurityContextConstraints
			waspSAToBeRemoved                 *corev1.ServiceAccount
			waspClusterRoleToBeRemoved        *rbacv1.ClusterRole
			waspClusterRoleBindingToBeRemoved *rbacv1.ClusterRoleBinding

			resources []client.Object
		)

		getWaspRelatedObjects := func() []corev1.ObjectReference {
			return []corev1.ObjectReference{
				{
					APIVersion:      "apps/v1",
					Kind:            "DaemonSet",
					Name:            waspDSToBeRemoved.Name,
					Namespace:       waspDSToBeRemoved.Namespace,
					ResourceVersion: "999",
				},
				{
					APIVersion:      "v1",
					Kind:            "ServiceAccount",
					Name:            waspSAToBeRemoved.GetName(),
					Namespace:       waspSAToBeRemoved.GetNamespace(),
					ResourceVersion: "999",
				},
				{
					APIVersion:      "security.openshift.io/v1",
					Kind:            "SecurityContextConstraints",
					Name:            waspSCCToBeRemoved.GetName(),
					ResourceVersion: "999",
				},
				{
					APIVersion:      "rbac.authorization.k8s.io/v1",
					Kind:            "ClusterRole",
					Name:            waspClusterRoleToBeRemoved.GetName(),
					ResourceVersion: "999",
				},
				{
					APIVersion:      "rbac.authorization.k8s.io/v1",
					Kind:            "ClusterRoleBinding",
					Name:            waspClusterRoleBindingToBeRemoved.GetName(),
					ResourceVersion: "999",
				},
			}
		}

		BeforeEach(func() {
			dsToBeRemoved = &appsv1.DaemonSet{
				ObjectMeta: metav1.ObjectMeta{
					Name:      cniName,
					Namespace: namespace,
					Labels: map[string]string{
						hcoutil.AppLabel: expected.hco.Name,
					},
				},
			}
			nadToBeRemoved = &unstructured.Unstructured{
				Object: map[string]any{
					"apiVersion": "k8s.cni.cncf.io/v1",
					"kind":       "NetworkAttachmentDefinition",
					"metadata": map[string]any{
						"name":      "primary-udn-kubevirt-binding",
						"namespace": "default",
					},
				},
			}
			saToBeRemoved = &corev1.ServiceAccount{
				ObjectMeta: metav1.ObjectMeta{
					Name:      cniName,
					Namespace: namespace,
					Labels: map[string]string{
						hcoutil.AppLabel: expected.hco.Name,
					},
				},
			}
			sccToBeRemoved = &securityv1.SecurityContextConstraints{
				ObjectMeta: metav1.ObjectMeta{
					Name: cniName,
					Labels: map[string]string{
						hcoutil.AppLabel: expected.hco.Name,
					},
				},
			}

			dsToNotBeRemoved = &appsv1.DaemonSet{
				ObjectMeta: metav1.ObjectMeta{
					Name:      cniName,
					Namespace: "something-else",
					Labels: map[string]string{
						hcoutil.AppLabel: expected.hco.Name,
					},
				},
			}
			nadToNotBeRemoved = &unstructured.Unstructured{
				Object: map[string]any{
					"apiVersion": "k8s.cni.cncf.io/v1",
					"kind":       "NetworkAttachmentDefinition",
					"metadata": map[string]any{
						"name":      "something-else",
						"namespace": "default",
					},
				},
			}
			saToNotBeRemoved = &corev1.ServiceAccount{
				ObjectMeta: metav1.ObjectMeta{
					Name:      cniName,
					Namespace: "something-else",
					Labels: map[string]string{
						hcoutil.AppLabel: expected.hco.Name,
					},
				},
			}
			sccToNotBeRemoved = &securityv1.SecurityContextConstraints{
				ObjectMeta: metav1.ObjectMeta{
					Name: "something-else",
					Labels: map[string]string{
						hcoutil.AppLabel: expected.hco.Name,
					},
				},
			}

			iommufdDsToBeRemoved = &appsv1.DaemonSet{
				ObjectMeta: metav1.ObjectMeta{
					Name:      iommufdName,
					Namespace: namespace,
					Labels: map[string]string{
						hcoutil.AppLabel: expected.hco.Name,
					},
				},
			}
			iommufdSaToBeRemoved = &corev1.ServiceAccount{
				ObjectMeta: metav1.ObjectMeta{
					Name:      iommufdName,
					Namespace: namespace,
					Labels: map[string]string{
						hcoutil.AppLabel: expected.hco.Name,
					},
				},
			}
			iommufdSccToBeRemoved = &securityv1.SecurityContextConstraints{
				ObjectMeta: metav1.ObjectMeta{
					Name: iommufdName,
					Labels: map[string]string{
						hcoutil.AppLabel: expected.hco.Name,
					},
				},
			}

			waspDSToBeRemoved = &appsv1.DaemonSet{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "wasp-agent",
					Namespace: namespace,
					Labels: map[string]string{
						hcoutil.AppLabel: expected.hco.Name,
					},
				},
			}
			waspSCCToBeRemoved = &securityv1.SecurityContextConstraints{
				ObjectMeta: metav1.ObjectMeta{
					Name: "wasp",
					Labels: map[string]string{
						hcoutil.AppLabel: expected.hco.Name,
					},
				},
			}
			waspSAToBeRemoved = &corev1.ServiceAccount{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "wasp",
					Namespace: namespace,
					Labels: map[string]string{
						hcoutil.AppLabel: expected.hco.Name,
					},
				},
			}
			waspClusterRoleToBeRemoved = &rbacv1.ClusterRole{
				ObjectMeta: metav1.ObjectMeta{
					Name: "wasp-cluster",
					Labels: map[string]string{
						hcoutil.AppLabel: expected.hco.Name,
					},
				},
			}
			waspClusterRoleBindingToBeRemoved = &rbacv1.ClusterRoleBinding{
				ObjectMeta: metav1.ObjectMeta{
					Name: "wasp-cluster",
					Labels: map[string]string{
						hcoutil.AppLabel: expected.hco.Name,
					},
				},
			}

			resources = append(expected.toArray(),
				dsToBeRemoved,
				nadToBeRemoved,
				saToBeRemoved,
				sccToBeRemoved,
				dsToNotBeRemoved,
				nadToNotBeRemoved,
				saToNotBeRemoved,
				sccToNotBeRemoved,
				iommufdDsToBeRemoved,
				iommufdSaToBeRemoved,
				iommufdSccToBeRemoved,
				waspDSToBeRemoved,
				waspSCCToBeRemoved,
				waspSAToBeRemoved,
				waspClusterRoleToBeRemoved,
				waspClusterRoleBindingToBeRemoved,
			)
		})
		It("should remove passt objects when upgrading from < 1.19.0", func(ctx context.Context) {
			toBeRemovedRelatedObjects := []corev1.ObjectReference{
				{
					APIVersion:      "apps/v1",
					Kind:            "DaemonSet",
					Name:            dsToBeRemoved.Name,
					Namespace:       dsToBeRemoved.Namespace,
					ResourceVersion: "999",
				},
				{
					APIVersion:      nadToBeRemoved.GetAPIVersion(),
					Kind:            nadToBeRemoved.GetKind(),
					Name:            nadToBeRemoved.GetName(),
					Namespace:       nadToBeRemoved.GetNamespace(),
					ResourceVersion: "999",
				},
				{
					APIVersion:      "v1",
					Kind:            "ServiceAccount",
					Name:            saToBeRemoved.GetName(),
					Namespace:       saToBeRemoved.GetNamespace(),
					ResourceVersion: "999",
				},
				{
					APIVersion:      "security.openshift.io/v1",
					Kind:            "SecurityContextConstraints",
					Name:            sccToBeRemoved.GetName(),
					ResourceVersion: "999",
				},
			}
			otherRelatedObjects := []corev1.ObjectReference{
				{
					APIVersion:      "apps/v1",
					Kind:            "DaemonSet",
					Name:            dsToNotBeRemoved.Name,
					Namespace:       dsToNotBeRemoved.Namespace,
					ResourceVersion: "999",
				},
				{
					APIVersion:      nadToNotBeRemoved.GetAPIVersion(),
					Kind:            nadToNotBeRemoved.GetKind(),
					Name:            nadToNotBeRemoved.GetName(),
					Namespace:       nadToNotBeRemoved.GetNamespace(),
					ResourceVersion: "999",
				},
				{
					APIVersion:      "v1",
					Kind:            "ServiceAccount",
					Name:            saToNotBeRemoved.GetName(),
					Namespace:       saToNotBeRemoved.GetNamespace(),
					ResourceVersion: "999",
				},
				{
					APIVersion:      "security.openshift.io/v1",
					Kind:            "SecurityContextConstraints",
					Name:            sccToNotBeRemoved.GetName(),
					ResourceVersion: "999",
				},
			}

			UpdateVersion(&expected.hco.Status, hcoVersionName, "1.18.99")

			for _, objRef := range toBeRemovedRelatedObjects {
				Expect(objectreferencesv1.SetObjectReference(&expected.hco.Status.RelatedObjects, objRef)).ToNot(HaveOccurred())
			}
			for _, objRef := range otherRelatedObjects {
				Expect(objectreferencesv1.SetObjectReference(&expected.hco.Status.RelatedObjects, objRef)).ToNot(HaveOccurred())
			}

			cl := commontestutils.InitClient(resources)

			foundResource, reconciler, requeue := doReconcile(cl, expected.hco, nil)
			Expect(requeue).To(BeTrue())
			checkAvailability(foundResource, metav1.ConditionTrue)

			foundResource, _, requeue = doReconcile(cl, expected.hco, reconciler)
			Expect(requeue).To(BeFalse())
			checkAvailability(foundResource, metav1.ConditionTrue)

			foundDS := &appsv1.DaemonSet{}
			foundNAD := &unstructured.Unstructured{
				Object: map[string]any{
					"apiVersion": "k8s.cni.cncf.io/v1",
					"kind":       "NetworkAttachmentDefinition",
				},
			}
			foundSA := &corev1.ServiceAccount{}
			foundSCC := &securityv1.SecurityContextConstraints{}

			err := cl.Get(ctx, client.ObjectKeyFromObject(dsToBeRemoved), foundDS)
			Expect(err).To(MatchError(apierrors.IsNotFound, "not found error"))

			err = cl.Get(ctx, client.ObjectKeyFromObject(nadToBeRemoved), foundNAD)
			Expect(err).To(MatchError(apierrors.IsNotFound, "not found error"))

			err = cl.Get(ctx, client.ObjectKeyFromObject(saToBeRemoved), foundSA)
			Expect(err).To(MatchError(apierrors.IsNotFound, "not found error"))

			err = cl.Get(ctx, client.ObjectKeyFromObject(sccToBeRemoved), foundSCC)
			Expect(err).To(MatchError(apierrors.IsNotFound, "not found error"))

			Expect(cl.Get(ctx, client.ObjectKeyFromObject(dsToNotBeRemoved), foundDS)).To(Succeed())
			Expect(cl.Get(ctx, client.ObjectKeyFromObject(nadToNotBeRemoved), foundNAD)).To(Succeed())
			Expect(cl.Get(ctx, client.ObjectKeyFromObject(saToNotBeRemoved), foundSA)).To(Succeed())
			Expect(cl.Get(ctx, client.ObjectKeyFromObject(sccToNotBeRemoved), foundSCC)).To(Succeed())

			for _, objRef := range toBeRemovedRelatedObjects {
				Expect(foundResource.Status.RelatedObjects).ToNot(ContainElement(objRef))
			}
			for _, objRef := range otherRelatedObjects {
				Expect(foundResource.Status.RelatedObjects).To(ContainElement(objRef))
			}

		})

		It("should not remove passt objects when upgrading from >= 1.19.0", func(ctx context.Context) {
			UpdateVersion(&expected.hco.Status, hcoVersionName, "1.19.0")

			cl := commontestutils.InitClient(resources)
			foundResource, _, _ := doReconcile(cl, expected.hco, nil)
			checkAvailability(foundResource, metav1.ConditionTrue)

			foundDS := &appsv1.DaemonSet{}
			foundNAD := &unstructured.Unstructured{
				Object: map[string]any{
					"apiVersion": "k8s.cni.cncf.io/v1",
					"kind":       "NetworkAttachmentDefinition",
				},
			}
			foundSA := &corev1.ServiceAccount{}
			foundSCC := &securityv1.SecurityContextConstraints{}

			Expect(cl.Get(ctx, client.ObjectKeyFromObject(dsToBeRemoved), foundDS)).To(Succeed())
			Expect(cl.Get(ctx, client.ObjectKeyFromObject(nadToBeRemoved), foundNAD)).To(Succeed())
			Expect(cl.Get(ctx, client.ObjectKeyFromObject(saToBeRemoved), foundSA)).To(Succeed())
			Expect(cl.Get(ctx, client.ObjectKeyFromObject(sccToBeRemoved), foundSCC)).To(Succeed())

			Expect(cl.Get(ctx, client.ObjectKeyFromObject(dsToNotBeRemoved), foundDS)).To(Succeed())
			Expect(cl.Get(ctx, client.ObjectKeyFromObject(nadToNotBeRemoved), foundNAD)).To(Succeed())
			Expect(cl.Get(ctx, client.ObjectKeyFromObject(saToNotBeRemoved), foundSA)).To(Succeed())
			Expect(cl.Get(ctx, client.ObjectKeyFromObject(sccToNotBeRemoved), foundSCC)).To(Succeed())
		})

		DescribeTable("removes retired AIE resources and their status references on upgrades before 1.20.0", func(ctx context.Context, enabled bool, sourceVersion string, removed bool) {
			UpdateVersion(&expected.hco.Status, hcoVersionName, sourceVersion)
			if enabled {
				expected.hco.Spec.FeatureGates.Enable(featuregates.NVIDIAAIE)
			}
			metadata := metav1.ObjectMeta{Name: "kubevirt-aie-webhook", Namespace: expected.hco.Namespace}
			clusterMetadata := metav1.ObjectMeta{Name: metadata.Name}
			legacy := []client.Object{
				&admissionv1.MutatingWebhookConfiguration{ObjectMeta: clusterMetadata},
				&appsv1.Deployment{ObjectMeta: metadata},
				&corev1.Service{ObjectMeta: metadata},
				&corev1.ServiceAccount{ObjectMeta: metadata},
				&rbacv1.ClusterRoleBinding{ObjectMeta: clusterMetadata},
				&rbacv1.ClusterRole{ObjectMeta: clusterMetadata},
				&v1.NetworkPolicy{ObjectMeta: metadata},
				&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: metadata.Name + "-tls", Namespace: metadata.Namespace}},
				&corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "kubevirt-aie-launcher-config", Namespace: metadata.Namespace}},
			}
			var refs []corev1.ObjectReference
			for _, object := range legacy {
				ref, err := reference.GetReference(commontestutils.GetScheme(), object)
				Expect(err).NotTo(HaveOccurred())
				refs = append(refs, *ref)
				Expect(objectreferencesv1.SetObjectReference(&expected.hco.Status.RelatedObjects, *ref)).To(Succeed())
			}
			apimetav1.SetStatusCondition(&expected.hco.Status.Conditions, metav1.Condition{Type: "KubevirtAieWebhookReady", Status: metav1.ConditionTrue, Reason: "OldDeploymentReady"})
			keep := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "keep-user-config", Namespace: metadata.Namespace}, Data: map[string]string{"keep": "yes"}}
			cl := commontestutils.InitClient(append(append(resources, legacy...), keep))
			found, reconciler, _ := doReconcile(cl, expected.hco, nil)
			found, _, _ = doReconcile(cl, found, reconciler)
			for _, object := range legacy {
				err := cl.Get(ctx, client.ObjectKeyFromObject(object), object)
				if removed {
					Expect(err).To(MatchError(apierrors.IsNotFound, "not found"))
				} else {
					Expect(err).NotTo(HaveOccurred())
				}
			}
			if removed {
				for _, ref := range refs {
					Expect(found.Status.RelatedObjects).NotTo(ContainElement(ref))
				}
				Expect(apimetav1.FindStatusCondition(found.Status.Conditions, "KubevirtAieWebhookReady")).To(BeNil())
			}
			Expect(cl.Get(ctx, client.ObjectKeyFromObject(keep), &corev1.ConfigMap{})).To(Succeed())
		}, Entry("AIE disabled", false, "1.19.99", true), Entry("AIE enabled", true, "1.19.99", true), Entry("source version is already 1.20.0", false, "1.20.0", false))

		It("should remove iommufd-device-plugin objects when upgrading from < 1.19.0", func(ctx context.Context) {
			iommufdRelatedObjects := []corev1.ObjectReference{
				{
					APIVersion:      "apps/v1",
					Kind:            "DaemonSet",
					Name:            iommufdDsToBeRemoved.Name,
					Namespace:       iommufdDsToBeRemoved.Namespace,
					ResourceVersion: "999",
				},
				{
					APIVersion:      "v1",
					Kind:            "ServiceAccount",
					Name:            iommufdSaToBeRemoved.GetName(),
					Namespace:       iommufdSaToBeRemoved.GetNamespace(),
					ResourceVersion: "999",
				},
				{
					APIVersion:      "security.openshift.io/v1",
					Kind:            "SecurityContextConstraints",
					Name:            iommufdSccToBeRemoved.GetName(),
					ResourceVersion: "999",
				},
			}

			UpdateVersion(&expected.hco.Status, hcoVersionName, "1.18.99")

			for _, objRef := range iommufdRelatedObjects {
				Expect(objectreferencesv1.SetObjectReference(&expected.hco.Status.RelatedObjects, objRef)).ToNot(HaveOccurred())
			}

			cl := commontestutils.InitClient(resources)

			foundResource, reconciler, requeue := doReconcile(cl, expected.hco, nil)
			Expect(requeue).To(BeTrue())
			checkAvailability(foundResource, metav1.ConditionTrue)

			foundResource, _, requeue = doReconcile(cl, expected.hco, reconciler)
			Expect(requeue).To(BeFalse())
			checkAvailability(foundResource, metav1.ConditionTrue)

			foundDS := &appsv1.DaemonSet{}
			foundSA := &corev1.ServiceAccount{}
			foundSCC := &securityv1.SecurityContextConstraints{}

			err := cl.Get(ctx, client.ObjectKeyFromObject(iommufdDsToBeRemoved), foundDS)
			Expect(err).To(MatchError(apierrors.IsNotFound, "not found error"))

			err = cl.Get(ctx, client.ObjectKeyFromObject(iommufdSaToBeRemoved), foundSA)
			Expect(err).To(MatchError(apierrors.IsNotFound, "not found error"))

			err = cl.Get(ctx, client.ObjectKeyFromObject(iommufdSccToBeRemoved), foundSCC)
			Expect(err).To(MatchError(apierrors.IsNotFound, "not found error"))

			for _, objRef := range iommufdRelatedObjects {
				Expect(foundResource.Status.RelatedObjects).ToNot(ContainElement(objRef))
			}
		})

		It("should not remove iommufd-device-plugin objects when upgrading from >= 1.19.0", func(ctx context.Context) {
			UpdateVersion(&expected.hco.Status, hcoVersionName, "1.19.0")

			cl := commontestutils.InitClient(resources)
			foundResource, _, _ := doReconcile(cl, expected.hco, nil)
			checkAvailability(foundResource, metav1.ConditionTrue)

			foundDS := &appsv1.DaemonSet{}
			foundSA := &corev1.ServiceAccount{}
			foundSCC := &securityv1.SecurityContextConstraints{}

			Expect(cl.Get(ctx, client.ObjectKeyFromObject(iommufdDsToBeRemoved), foundDS)).To(Succeed())
			Expect(cl.Get(ctx, client.ObjectKeyFromObject(iommufdSaToBeRemoved), foundSA)).To(Succeed())
			Expect(cl.Get(ctx, client.ObjectKeyFromObject(iommufdSccToBeRemoved), foundSCC)).To(Succeed())
		})

		It("should remove wasp agent objects when upgrading from < 1.19.0", func(ctx context.Context) {
			waspRelatedObjects := getWaspRelatedObjects()

			UpdateVersion(&expected.hco.Status, hcoVersionName, "1.18.99")

			for _, objRef := range waspRelatedObjects {
				Expect(objectreferencesv1.SetObjectReference(&expected.hco.Status.RelatedObjects, objRef)).ToNot(HaveOccurred())
			}

			cl := commontestutils.InitClient(resources)

			foundResource, reconciler, requeue := doReconcile(cl, expected.hco, nil)
			Expect(requeue).To(BeTrue())
			checkAvailability(foundResource, metav1.ConditionTrue)

			foundResource, _, requeue = doReconcile(cl, expected.hco, reconciler)
			Expect(requeue).To(BeFalse())
			checkAvailability(foundResource, metav1.ConditionTrue)

			foundDS := &appsv1.DaemonSet{}
			foundSA := &corev1.ServiceAccount{}
			foundSCC := &securityv1.SecurityContextConstraints{}
			foundClusterRole := &rbacv1.ClusterRole{}
			foundClusterRoleBinding := &rbacv1.ClusterRoleBinding{}

			err := cl.Get(ctx, client.ObjectKeyFromObject(waspDSToBeRemoved), foundDS)
			Expect(err).To(MatchError(apierrors.IsNotFound, "not found error"))

			err = cl.Get(ctx, client.ObjectKeyFromObject(waspSAToBeRemoved), foundSA)
			Expect(err).To(MatchError(apierrors.IsNotFound, "not found error"))

			err = cl.Get(ctx, client.ObjectKeyFromObject(waspSCCToBeRemoved), foundSCC)
			Expect(err).To(MatchError(apierrors.IsNotFound, "not found error"))

			err = cl.Get(ctx, client.ObjectKeyFromObject(waspClusterRoleToBeRemoved), foundClusterRole)
			Expect(err).To(MatchError(apierrors.IsNotFound, "not found error"))

			err = cl.Get(ctx, client.ObjectKeyFromObject(waspClusterRoleBindingToBeRemoved), foundClusterRoleBinding)
			Expect(err).To(MatchError(apierrors.IsNotFound, "not found error"))

			for _, objRef := range waspRelatedObjects {
				Expect(foundResource.Status.RelatedObjects).ToNot(ContainElement(objRef))
			}
		})

		It("should not remove wasp agent objects when upgrading from >= 1.19.0", func(ctx context.Context) {
			UpdateVersion(&expected.hco.Status, hcoVersionName, "1.19.0")

			cl := commontestutils.InitClient(resources)
			foundResource, _, _ := doReconcile(cl, expected.hco, nil)
			checkAvailability(foundResource, metav1.ConditionTrue)

			foundDS := &appsv1.DaemonSet{}
			foundSA := &corev1.ServiceAccount{}
			foundSCC := &securityv1.SecurityContextConstraints{}
			foundClusterRole := &rbacv1.ClusterRole{}
			foundClusterRoleBinding := &rbacv1.ClusterRoleBinding{}

			Expect(cl.Get(ctx, client.ObjectKeyFromObject(waspDSToBeRemoved), foundDS)).To(Succeed())
			Expect(cl.Get(ctx, client.ObjectKeyFromObject(waspSAToBeRemoved), foundSA)).To(Succeed())
			Expect(cl.Get(ctx, client.ObjectKeyFromObject(waspSCCToBeRemoved), foundSCC)).To(Succeed())
			Expect(cl.Get(ctx, client.ObjectKeyFromObject(waspClusterRoleToBeRemoved), foundClusterRole)).To(Succeed())
			Expect(cl.Get(ctx, client.ObjectKeyFromObject(waspClusterRoleBindingToBeRemoved), foundClusterRoleBinding)).To(Succeed())
		})

		Context("error handling", func() {
			It("should return error when removing object returns error", func(ctx context.Context) {
				UpdateVersion(&expected.hco.Status, hcoVersionName, "1.18.99")

				cl := commontestutils.InitClient(resources)
				cl.InitiateDeleteErrors(func(obj client.Object) error {
					if obj.GetObjectKind().GroupVersionKind().Kind == "ServiceAccount" &&
						obj.GetName() == waspSAToBeRemoved.GetName() {
						return fmt.Errorf("a fake error")
					}
					return nil
				})

				r := initReconciler(cl, nil)
				Expect(r.Reconcile(ctx, request)).Error().To(HaveOccurred())

				foundDS := &appsv1.DaemonSet{}
				foundSA := &corev1.ServiceAccount{}
				foundSCC := &securityv1.SecurityContextConstraints{}
				foundClusterRole := &rbacv1.ClusterRole{}
				foundClusterRoleBinding := &rbacv1.ClusterRoleBinding{}

				By("should not find the first few objects, that were removed before the error occurred")
				Expect(cl.Get(ctx, client.ObjectKeyFromObject(waspDSToBeRemoved), foundDS)).To(MatchError(apierrors.IsNotFound, "not found error"))
				Expect(cl.Get(ctx, client.ObjectKeyFromObject(waspSCCToBeRemoved), foundSCC)).To(MatchError(apierrors.IsNotFound, "not found error"))

				By("should find the last few objects, that were not removed after the error occurred")
				Expect(cl.Get(ctx, client.ObjectKeyFromObject(waspSAToBeRemoved), foundSA)).To(Succeed())
				Expect(cl.Get(ctx, client.ObjectKeyFromObject(waspClusterRoleToBeRemoved), foundClusterRole)).To(Succeed())
				Expect(cl.Get(ctx, client.ObjectKeyFromObject(waspClusterRoleBindingToBeRemoved), foundClusterRoleBinding)).To(Succeed())
			})

			It("should ignore not found error when removing object returns error", func(ctx context.Context) {
				resources = slices.DeleteFunc(resources, func(obj client.Object) bool {
					sa, isAS := obj.(*corev1.ServiceAccount)
					return isAS && sa.Name == waspSAToBeRemoved.GetName()
				})

				UpdateVersion(&expected.hco.Status, hcoVersionName, "1.18.99")

				cl := commontestutils.InitClient(resources)

				r := initReconciler(cl, nil)
				_, err := r.Reconcile(ctx, request)
				Expect(err).ToNot(HaveOccurred())

				foundDS := &appsv1.DaemonSet{}
				foundSA := &corev1.ServiceAccount{}
				foundSCC := &securityv1.SecurityContextConstraints{}
				foundClusterRole := &rbacv1.ClusterRole{}
				foundClusterRoleBinding := &rbacv1.ClusterRoleBinding{}

				By("should not find any object, as the error was ignored")
				Expect(cl.Get(ctx, client.ObjectKeyFromObject(waspDSToBeRemoved), foundDS)).To(MatchError(apierrors.IsNotFound, "not found error"))
				Expect(cl.Get(ctx, client.ObjectKeyFromObject(waspSCCToBeRemoved), foundSCC)).To(MatchError(apierrors.IsNotFound, "not found error"))
				Expect(cl.Get(ctx, client.ObjectKeyFromObject(waspSAToBeRemoved), foundSA)).To(MatchError(apierrors.IsNotFound, "not found error"))
				Expect(cl.Get(ctx, client.ObjectKeyFromObject(waspClusterRoleToBeRemoved), foundClusterRole)).To(MatchError(apierrors.IsNotFound, "not found error"))
				Expect(cl.Get(ctx, client.ObjectKeyFromObject(waspClusterRoleBindingToBeRemoved), foundClusterRoleBinding)).To(MatchError(apierrors.IsNotFound, "not found error"))
			})

			It("should ignore not match error when removing object returns error", func(ctx context.Context) {
				waspRelatedObjects := getWaspRelatedObjects()

				UpdateVersion(&expected.hco.Status, hcoVersionName, "1.18.99")

				for _, objRef := range waspRelatedObjects {
					Expect(objectreferencesv1.SetObjectReference(&expected.hco.Status.RelatedObjects, objRef)).ToNot(HaveOccurred())
				}

				cl := commontestutils.InitClient(resources)

				cl.InitiateDeleteErrors(func(obj client.Object) error {
					if obj.GetObjectKind().GroupVersionKind().Kind == "ServiceAccount" &&
						obj.GetName() == waspSAToBeRemoved.GetName() {
						return &apimetav1.NoKindMatchError{
							GroupKind: obj.GetObjectKind().GroupVersionKind().GroupKind(),
						}
					}
					return nil
				})

				cl.InitiateGetErrors(func(objKey client.ObjectKey) error {
					if objKey.Name == waspSAToBeRemoved.GetName() && objKey.Namespace == waspSAToBeRemoved.GetNamespace() {
						return &apimetav1.NoKindMatchError{
							GroupKind: schema.GroupKind{Kind: "ServiceAccount", Group: corev1.SchemeGroupVersion.Group},
						}
					}
					return nil
				})

				r := initReconciler(cl, nil)
				Expect(r.Reconcile(ctx, request)).Error().To(Succeed())

				foundDS := &appsv1.DaemonSet{}
				foundSA := &corev1.ServiceAccount{}
				foundSCC := &securityv1.SecurityContextConstraints{}
				foundClusterRole := &rbacv1.ClusterRole{}
				foundClusterRoleBinding := &rbacv1.ClusterRoleBinding{}

				By("should not delete the errored object") // this is only to validate. in the real world, if the type is not known, it can't be even created.
				cl.InitiateGetErrors(nil)
				Expect(cl.Get(ctx, client.ObjectKeyFromObject(waspSAToBeRemoved), foundSA)).To(Succeed()) // Just to prove it was skipped with no error

				By("should delete all the other objects")
				Expect(cl.Get(ctx, client.ObjectKeyFromObject(waspDSToBeRemoved), foundDS)).To(MatchError(apierrors.IsNotFound, "not found error"))
				Expect(cl.Get(ctx, client.ObjectKeyFromObject(waspSCCToBeRemoved), foundSCC)).To(MatchError(apierrors.IsNotFound, "not found error"))
				Expect(cl.Get(ctx, client.ObjectKeyFromObject(waspClusterRoleToBeRemoved), foundClusterRole)).To(MatchError(apierrors.IsNotFound, "not found error"))
				Expect(cl.Get(ctx, client.ObjectKeyFromObject(waspClusterRoleBindingToBeRemoved), foundClusterRoleBinding)).To(MatchError(apierrors.IsNotFound, "not found error"))

				hc := new(hcov1.HyperConverged)
				Expect(cl.Get(ctx, client.ObjectKey{Name: name, Namespace: waspDSToBeRemoved.Namespace}, hc)).To(Succeed())

				for _, objRef := range waspRelatedObjects {
					obj, err := objectreferencesv1.FindObjectReference(hc.Status.RelatedObjects, objRef)
					Expect(err).ToNot(HaveOccurred())
					Expect(obj).To(BeNil())
				}
			})
		})
	})

	Context("remove old NetworkPolicies", func() {
		It("should drop old NetworkPolicies guide", func(ctx context.Context) {
			upToDateNP1 := &v1.NetworkPolicy{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "up-to-date-1",
					Namespace: namespace,
					Labels: map[string]string{
						npVersionLabel: version.Version,
					},
				},
			}

			upToDateNP2 := &v1.NetworkPolicy{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "up-to-date-2",
					Namespace: namespace,
					Labels: map[string]string{
						npVersionLabel: version.Version,
					},
				},
			}

			nonOLMNP := &v1.NetworkPolicy{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "non-olm-np",
					Namespace: namespace,
				},
			}

			oldNP := &v1.NetworkPolicy{ // only this one should be removed
				ObjectMeta: metav1.ObjectMeta{
					Name:      "old-should-be-removed",
					Namespace: namespace,
					Labels: map[string]string{
						npVersionLabel: oldVersion,
					},
				},
			}

			oldNPOtherNamespace := &v1.NetworkPolicy{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "old-other-ns-should-not-be-removed",
					Namespace: "other-ns",
					Labels: map[string]string{
						npVersionLabel: version.Version,
					},
				},
			}

			UpdateVersion(&expected.hco.Status, hcoVersionName, oldVersion)

			resources := append(expected.toArray(), upToDateNP1, upToDateNP2, nonOLMNP, oldNP, oldNPOtherNamespace)

			cl := commontestutils.InitClient(resources)
			doReconcile(cl, expected.hco, nil)

			foundNPs := &v1.NetworkPolicyList{}
			Expect(cl.List(ctx, foundNPs)).To(Succeed())

			Expect(foundNPs.Items).To(HaveLen(7))
			Expect(foundNPs.Items).To(ContainElements(*upToDateNP1, *upToDateNP2, *nonOLMNP, *oldNPOtherNamespace))
			Expect(foundNPs.Items).ToNot(ContainElements(*oldNP))
		})
	})

	Context("remove wrong jsonpatch annotations", func() {
		const (
			wrongFGOp         = `add`
			wrongFGPath       = "/spec/configuration/developerConfiguration/featureGates/-"
			wrongFGName       = "Template"
			patchTemplate     = `{"op": %q, "path": %q, "value": %q}`
			exampleValidPatch = `{"op":"add","path":"something", "value":"something"}`
		)
		var (
			wrongFGPatch    = fmt.Sprintf(patchTemplate, wrongFGOp, wrongFGPath, wrongFGName)
			wrongFGPatchAnn = "[" + wrongFGPatch + "]"
		)

		It("sanity (not upgrade): ensure that the jsonpatch annotation adds the FG, to make sure the actual test below is valid", func(ctx context.Context) {
			if expected.hco.Annotations == nil {
				expected.hco.Annotations = map[string]string{}
			}
			expected.hco.Annotations[common.JSONPatchKVAnnotationName] = wrongFGPatchAnn

			expected.kv.Spec.Configuration.DeveloperConfiguration.FeatureGates = slices.DeleteFunc(
				expected.kv.Spec.Configuration.DeveloperConfiguration.FeatureGates,
				func(fg string) bool {
					return fg == wrongFGName
				},
			)

			cl := commontestutils.InitClient(expected.toArray())
			doReconcile(cl, expected.hco, nil)

			kv := &kubevirtv1.KubeVirt{}
			hco := &hcov1.HyperConverged{}

			Expect(cl.Get(ctx, client.ObjectKeyFromObject(expected.hco), hco)).To(Succeed())
			Expect(cl.Get(ctx, client.ObjectKeyFromObject(expected.kv), kv)).To(Succeed())

			Expect(hco.Annotations).To(HaveKeyWithValue(common.JSONPatchKVAnnotationName, wrongFGPatchAnn))
			Expect(kv.Spec.Configuration.DeveloperConfiguration.FeatureGates).To(ContainElement(wrongFGName)) // it came from the annotation or HCO default
		})

		It("sanity (not upgrade): ensure that the jsonpatch annotation adds the FG, when HCO FG is disabling it, to make sure the actual test below is valid", func(ctx context.Context) {
			expected.hco.Spec.FeatureGates.Disable(wrongFGName)

			if expected.hco.Annotations == nil {
				expected.hco.Annotations = map[string]string{}
			}
			expected.hco.Annotations[common.JSONPatchKVAnnotationName] = wrongFGPatchAnn

			expected.kv.Spec.Configuration.DeveloperConfiguration.FeatureGates = slices.DeleteFunc(
				expected.kv.Spec.Configuration.DeveloperConfiguration.FeatureGates,
				func(fg string) bool {
					return fg == wrongFGName
				},
			)

			cl := commontestutils.InitClient(expected.toArray())
			doReconcile(cl, expected.hco, nil)

			kv := &kubevirtv1.KubeVirt{}
			hco := &hcov1.HyperConverged{}

			Expect(cl.Get(ctx, client.ObjectKeyFromObject(expected.hco), hco)).To(Succeed())
			Expect(cl.Get(ctx, client.ObjectKeyFromObject(expected.kv), kv)).To(Succeed())

			Expect(hco.Annotations).To(HaveKeyWithValue(common.JSONPatchKVAnnotationName, wrongFGPatchAnn))
			Expect(kv.Spec.Configuration.DeveloperConfiguration.FeatureGates).To(ContainElement("Template")) // it came from the annotation
		})

		It("should drop the wrong jsonPatch annotation. check when the FG itself is disabled", func(ctx context.Context) {
			UpdateVersion(&expected.hco.Status, hcoVersionName, oldVersion)

			expected.hco.Spec.FeatureGates.Disable(wrongFGName)

			if expected.hco.Annotations == nil {
				expected.hco.Annotations = map[string]string{}
			}
			expected.hco.Annotations[common.JSONPatchKVAnnotationName] = wrongFGPatchAnn

			expected.kv.Spec.Configuration.DeveloperConfiguration.FeatureGates = slices.DeleteFunc(
				expected.kv.Spec.Configuration.DeveloperConfiguration.FeatureGates,
				func(fg string) bool {
					return fg == wrongFGName
				},
			)

			cl := commontestutils.InitClient(expected.toArray())
			doReconcile(cl, expected.hco, nil)

			kv := &kubevirtv1.KubeVirt{}
			hco := &hcov1.HyperConverged{}

			Expect(cl.Get(ctx, client.ObjectKeyFromObject(expected.hco), hco)).To(Succeed())
			Expect(cl.Get(ctx, client.ObjectKeyFromObject(expected.kv), kv)).To(Succeed())
			Expect(hco.Annotations).ToNot(HaveKey(common.JSONPatchKVAnnotationName))
			Expect(kv.Spec.Configuration.DeveloperConfiguration.FeatureGates).ToNot(ContainElement(wrongFGName))
		})

		It("should drop the wrong jsonPatch annotation. check when the FG itself is enabled (default)", func(ctx context.Context) {
			UpdateVersion(&expected.hco.Status, hcoVersionName, oldVersion)
			if expected.hco.Annotations == nil {
				expected.hco.Annotations = map[string]string{}
			}
			expected.hco.Annotations[common.JSONPatchKVAnnotationName] = wrongFGPatchAnn

			expected.kv.Spec.Configuration.DeveloperConfiguration.FeatureGates = slices.DeleteFunc(
				expected.kv.Spec.Configuration.DeveloperConfiguration.FeatureGates,
				func(fg string) bool {
					return fg == wrongFGName
				},
			)

			cl := commontestutils.InitClient(expected.toArray())
			doReconcile(cl, expected.hco, nil)

			kv := &kubevirtv1.KubeVirt{}
			hco := &hcov1.HyperConverged{}

			Expect(cl.Get(ctx, client.ObjectKeyFromObject(expected.hco), hco)).To(Succeed())
			Expect(cl.Get(ctx, client.ObjectKeyFromObject(expected.kv), kv)).To(Succeed())
			Expect(hco.Annotations).ToNot(HaveKey(common.JSONPatchKVAnnotationName))
			Expect(kv.Spec.Configuration.DeveloperConfiguration.FeatureGates).To(ContainElement(wrongFGName))
		})

		DescribeTable("check the function result", func(modify func(hc *hcov1.HyperConverged), wasChange, annotationFound bool, expected string) {
			hc := commontestutils.NewHco()
			modify(hc)

			changed, err := removeWrongJsonPatch(hc)
			Expect(err).ToNot(HaveOccurred())
			Expect(changed).To(Equal(wasChange))

			annotation, found := hc.Annotations[common.JSONPatchKVAnnotationName]
			Expect(found).To(Equal(annotationFound))
			if found {
				Expect(annotation).To(MatchJSON(expected))
			}
		},
			Entry("when only the wrong patch is in the annotation, should drop the annotation",
				func(hc *hcov1.HyperConverged) {
					hc.Annotations = map[string]string{
						common.JSONPatchKVAnnotationName: wrongFGPatchAnn,
					}
				}, true, false, ""),
			Entry("when only the wrong patch is the first patch, should remove it from the annotation",
				func(hc *hcov1.HyperConverged) {
					hc.Annotations = map[string]string{
						common.JSONPatchKVAnnotationName: `[` + wrongFGPatch + `,` + exampleValidPatch + `,` + exampleValidPatch + `]`,
					}
				}, true, true, `[`+exampleValidPatch+`,`+exampleValidPatch+`]`),
			Entry("when only the wrong patch is not the first patch, should remove it from the annotation",
				func(hc *hcov1.HyperConverged) {
					hc.Annotations = map[string]string{
						common.JSONPatchKVAnnotationName: `[` + exampleValidPatch + `,` + wrongFGPatch + `,` + exampleValidPatch + `]`,
					}
				}, true, true, `[`+exampleValidPatch+`,`+exampleValidPatch+`]`),
			Entry("when only the wrong patch is the last patch, should remove it from the annotation",
				func(hc *hcov1.HyperConverged) {
					hc.Annotations = map[string]string{
						common.JSONPatchKVAnnotationName: `[` + exampleValidPatch + `,` + exampleValidPatch + `,` + wrongFGPatch + `]`,
					}
				}, true, true, `[`+exampleValidPatch+`,`+exampleValidPatch+`]`),
			Entry("when the FG is not Template, should not change",
				func(hc *hcov1.HyperConverged) {
					hc.Annotations = map[string]string{
						common.JSONPatchKVAnnotationName: `[{"op":"` + wrongFGOp + `", "path":"` + wrongFGPath + `", "value": "SomeOtherFG"}]`,
					}
				}, false, true, `[{"op":"`+wrongFGOp+`", "path":"`+wrongFGPath+`", "value": "SomeOtherFG"}]`),
			Entry("when only the the patch is not the wrong one, don't change",
				func(hc *hcov1.HyperConverged) {
					hc.Annotations = map[string]string{
						common.JSONPatchKVAnnotationName: `[{"op":"` + wrongFGOp + `", "path":"/something/else", "value": "` + wrongFGName + `"}]`,
					}
				}, false, true, `[{"op":"`+wrongFGOp+`", "path":"/something/else", "value": "`+wrongFGName+`"}]`),
			Entry("when the op is not the wrong one, don't change",
				func(hc *hcov1.HyperConverged) {
					hc.Annotations = map[string]string{
						common.JSONPatchKVAnnotationName: `[{"op":"replace", "path":"` + wrongFGPath + `", "value": "` + wrongFGName + `"}]`,
					}
				}, false, true, `[{"op":"replace", "path":"`+wrongFGPath+`", "value": "`+wrongFGName+`"}]`),
			Entry("when the json syntax is wrong, don't change", // not an array of patches
				func(hc *hcov1.HyperConverged) {
					hc.Annotations = map[string]string{
						common.JSONPatchKVAnnotationName: wrongFGPatch,
					}
				}, false, true, wrongFGPatch),
		)
	})

	Context("Bearer token secrets", func() {
		const nonRelatedSecName = "non-related-secret"

		var (
			cl         client.Client
			reconciler *ReconcileHyperConverged
		)

		BeforeEach(func() {
			origFunc := hcoutil.GetClusterInfo

			hc := commontestutils.NewHco()
			hc.Status.Conditions = []metav1.Condition{
				{
					Type:    hcov1.ConditionReconcileComplete,
					Status:  metav1.ConditionTrue,
					Reason:  common.ReconcileCompleted,
					Message: common.ReconcileCompletedMessage,
				},
			}

			UpdateVersion(&hc.Status, hcoVersionName, oldVersion)

			resources := []client.Object{hc,
				&corev1.Secret{
					ObjectMeta: metav1.ObjectMeta{
						Name:      hcoutil.OperatorTokenSecretName,
						Namespace: namespace,
					},
				},
				&corev1.Secret{
					ObjectMeta: metav1.ObjectMeta{
						Name:      hcoutil.WebhookTokenSecretName,
						Namespace: namespace,
					},
				},
				&corev1.Secret{
					ObjectMeta: metav1.ObjectMeta{
						Name:      nonRelatedSecName,
						Namespace: namespace,
					},
				},
			}

			hc.Status.RelatedObjects = []corev1.ObjectReference{
				{
					Kind:      "ConfigMap",
					Name:      "cm-name",
					Namespace: namespace,
				},
			}

			for _, resource := range resources {
				hc.Status.RelatedObjects = append(hc.Status.RelatedObjects, corev1.ObjectReference{
					Kind:      "Secret",
					Name:      resource.GetName(),
					Namespace: namespace,
				})
			}

			cl = commontestutils.InitClient(resources)

			DeferCleanup(func() {
				hcoutil.GetClusterInfo = origFunc
			})
		})

		When("Running on OpnShift", func() {
			BeforeEach(func() {
				hcoutil.GetClusterInfo = fakeclusterinfo.NewGetClusterInfo(fakeclusterinfo.WithIsOpenshift(true))
				reconciler = initReconciler(cl, nil)
				reconciler.operandHandler = operandhandler.NewOperandHandler(cl, reconciler.scheme, hcoutil.GetClusterInfo(), reconciler.eventEmitter)
				reconciler.firstLoop = false
			})

			It("should drop the bearer token secrets", func(ctx context.Context) {
				_, err := reconciler.Reconcile(ctx, request)
				Expect(err).ToNot(HaveOccurred())

				foundSecrets := &corev1.SecretList{}
				Expect(cl.List(ctx, foundSecrets)).To(Succeed())

				Expect(foundSecrets.Items).To(HaveLen(1))
				Expect(foundSecrets.Items[0].Name).To(Equal(nonRelatedSecName))

				foundHC := &hcov1.HyperConverged{}
				Expect(cl.Get(ctx, client.ObjectKey{Name: hcov1.HyperConvergedName, Namespace: namespace}, foundHC)).To(Succeed())
				Expect(foundHC.Status.RelatedObjects).ToNot(BeEmpty())
				Expect(foundHC.Status.RelatedObjects).To(ContainElement(corev1.ObjectReference{Kind: "ConfigMap", Name: "cm-name", Namespace: namespace}))
				Expect(foundHC.Status.RelatedObjects).To(ContainElement(corev1.ObjectReference{Kind: "Secret", Name: nonRelatedSecName, Namespace: namespace}))
				Expect(foundHC.Status.RelatedObjects).ToNot(ContainElement(corev1.ObjectReference{Kind: "Secret", Name: hcoutil.OperatorTokenSecretName, Namespace: namespace}))
				Expect(foundHC.Status.RelatedObjects).ToNot(ContainElement(corev1.ObjectReference{Kind: "Secret", Name: hcoutil.WebhookTokenSecretName, Namespace: namespace}))
			})
		})

		When("Running on Plain K8s", func() {
			BeforeEach(func() {
				hcoutil.GetClusterInfo = fakeclusterinfo.NewGetClusterInfo(fakeclusterinfo.WithIsOpenshift(false))
				reconciler = initReconciler(cl, nil)
				reconciler.operandHandler = operandhandler.NewOperandHandler(cl, reconciler.scheme, hcoutil.GetClusterInfo(), reconciler.eventEmitter)
				reconciler.firstLoop = false
			})

			It("should not drop the bearer token secrets", func(ctx context.Context) {
				_, err := reconciler.Reconcile(ctx, request)
				Expect(err).ToNot(HaveOccurred())

				foundSecrets := &corev1.SecretList{}
				Expect(cl.List(ctx, foundSecrets)).To(Succeed())

				Expect(foundSecrets.Items).To(HaveLen(3))
				Expect(foundSecrets.Items).To(ContainElements(
					HaveField("Name", nonRelatedSecName),
					HaveField("Name", hcoutil.OperatorTokenSecretName),
					HaveField("Name", hcoutil.WebhookTokenSecretName),
				))

				foundHC := &hcov1.HyperConverged{}
				Expect(cl.Get(ctx, client.ObjectKey{Name: hcov1.HyperConvergedName, Namespace: namespace}, foundHC)).To(Succeed())
				Expect(foundHC.Status.RelatedObjects).ToNot(BeEmpty())
				Expect(foundHC.Status.RelatedObjects).To(ContainElements(
					corev1.ObjectReference{Kind: "ConfigMap", Name: "cm-name", Namespace: namespace},
					corev1.ObjectReference{Kind: "Secret", Name: nonRelatedSecName, Namespace: namespace},
					corev1.ObjectReference{Kind: "Secret", Name: hcoutil.OperatorTokenSecretName, Namespace: namespace},
					corev1.ObjectReference{Kind: "Secret", Name: hcoutil.WebhookTokenSecretName, Namespace: namespace},
				))
			})
		})
	})

	const containerPathVolumesFG = "ContainerPathVolumes"
	DescribeTable("modify feature gate defaults", func(modify func(hc *hcov1.HyperConverged), wasChanged bool) {
		resources := expected.toArray()
		UpdateVersion(&expected.hco.Status, hcoVersionName, "1.18.99")
		modify(expected.hco)

		cl := commontestutils.InitClient(resources)

		foundHC, r, requeue := doReconcile(cl, expected.hco, nil)
		Expect(requeue).To(BeTrue())
		Expect(foundHC.Spec.FeatureGates.IsEnabled(containerPathVolumesFG)).To(BeTrue())

		foundHC, _, requeue = doReconcile(cl, expected.hco, r)
		Expect(requeue).To(Equal(wasChanged))

		Expect(foundHC.Spec.FeatureGates.IsEnabled(containerPathVolumesFG)).To(BeTrue())
	},
		Entry("when the FG is not set (default, already enabled), should not change",
			func(_ *hcov1.HyperConverged) {}, false),
		Entry("when the FG is explicitly enabled, should not change",
			func(hc *hcov1.HyperConverged) {
				hc.Spec.FeatureGates.Enable(containerPathVolumesFG)
			}, false),
		Entry("when the FG is explicitly disabled, should enable it",
			func(hc *hcov1.HyperConverged) {
				hc.Spec.FeatureGates.Disable(containerPathVolumesFG)
			}, true),
	)

	const incrementalBackupFG = "incrementalBackup"
	DescribeTable("modify the incrementalBackup feature gate default", func(modify func(hc *hcov1.HyperConverged), wasChanged bool) {
		resources := expected.toArray()
		UpdateVersion(&expected.hco.Status, hcoVersionName, "1.19.5")
		modify(expected.hco)

		cl := commontestutils.InitClient(resources)

		foundHC, r, requeue := doReconcile(cl, expected.hco, nil)
		Expect(requeue).To(BeTrue())
		Expect(foundHC.Spec.FeatureGates.IsEnabled(incrementalBackupFG)).To(BeTrue())

		foundHC, _, requeue = doReconcile(cl, expected.hco, r)
		Expect(requeue).To(Equal(wasChanged))

		Expect(foundHC.Spec.FeatureGates.IsEnabled(incrementalBackupFG)).To(BeTrue())
	},
		Entry("when the FG is not set (default, already enabled), should not change",
			func(_ *hcov1.HyperConverged) {}, false),
		Entry("when the FG is explicitly enabled, should not change",
			func(hc *hcov1.HyperConverged) {
				hc.Spec.FeatureGates.Enable(incrementalBackupFG)
			}, false),
		Entry("when the FG is explicitly disabled, should enable it",
			func(hc *hcov1.HyperConverged) {
				hc.Spec.FeatureGates.Disable(incrementalBackupFG)
			}, true),
	)
})
