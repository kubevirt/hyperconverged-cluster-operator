package cloudidentity

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	configv1 "github.com/openshift/api/config/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	hcov1 "github.com/kubevirt/hyperconverged-cluster-operator/api/v1"
	fg "github.com/kubevirt/hyperconverged-cluster-operator/api/v1/featuregates"
	"github.com/kubevirt/hyperconverged-cluster-operator/controllers/commontestutils"
	"github.com/kubevirt/hyperconverged-cluster-operator/controllers/operands"
	"github.com/kubevirt/hyperconverged-cluster-operator/pkg/util"
	"github.com/kubevirt/hyperconverged-cluster-operator/pkg/util/fake/clusterinfo"
)

func TestCloudIdentity(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Cloud identity operand suite")
}

var _ = BeforeSuite(commontestutils.CommonBeforeSuite)
var _ = Describe("Cloud identity resources", func() {
	var hc *hcov1.HyperConverged
	BeforeEach(func() {
		old := util.GetClusterInfo
		DeferCleanup(func() { util.GetClusterInfo = old })
		util.GetClusterInfo = clusterinfo.NewGetClusterInfo(clusterinfo.WithIsOpenshift(true), clusterinfo.WithPlatformType(configv1.AWSPlatformType))
		hc = commontestutils.NewHco()
	})
	DescribeTable("gates deployment", func(openshift bool, platform configv1.PlatformType, enabled *bool, gate fg.State, want bool) {
		util.GetClusterInfo = clusterinfo.NewGetClusterInfo(clusterinfo.WithIsOpenshift(openshift), clusterinfo.WithPlatformType(platform))
		hc.Spec.Deployment.DeployCloudIdentityPolicy = enabled
		if gate != "" {
			hc.Spec.FeatureGates = fg.HyperConvergedFeatureGates{{Name: ContainerPathVolumes, State: &gate}}
		}
		Expect(Enabled(hc)).To(Equal(want))
	},
		Entry("AWS by default", true, configv1.AWSPlatformType, (*bool)(nil), fg.State(""), true),
		Entry("explicit opt-in", true, configv1.AWSPlatformType, new(true), fg.Enabled, true),
		Entry("opt-out", true, configv1.AWSPlatformType, new(false), fg.Enabled, false),
		Entry("upstream Kubernetes", false, configv1.AWSPlatformType, new(true), fg.Enabled, false),
		Entry("another cloud", true, configv1.AzurePlatformType, new(true), fg.Enabled, false),
		Entry("feature gate off", true, configv1.AWSPlatformType, new(true), fg.Disabled, false),
	)
	DescribeTable("creates and cleans up each resource", func(build func(client.Client, *runtime.Scheme) operands.Operand) {
		cl := commontestutils.InitClient([]client.Object{hc})
		h := build(cl, commontestutils.GetScheme())
		req := commontestutils.NewReq(hc)
		r := h.Ensure(req)
		Expect(r.Err).NotTo(HaveOccurred())
		Expect(r.Created).To(BeTrue())
		r = h.Ensure(req)
		Expect(r.Err).NotTo(HaveOccurred())
		Expect(r.Updated).To(BeFalse())
		hc.Spec.Deployment.DeployCloudIdentityPolicy = new(false)
		r = h.Ensure(req)
		Expect(r.Err).NotTo(HaveOccurred())
		Expect(r.Deleted).To(BeTrue())
	}, Entry("policy", NewPolicyHandler),
		Entry("binding", NewBindingHandler))
})
