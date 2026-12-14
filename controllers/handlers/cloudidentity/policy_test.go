package cloudidentity

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	hcov1 "github.com/kubevirt/hyperconverged-cluster-operator/api/v1"
	fg "github.com/kubevirt/hyperconverged-cluster-operator/api/v1/featuregates"
	"github.com/kubevirt/hyperconverged-cluster-operator/controllers/commontestutils"
	"github.com/kubevirt/hyperconverged-cluster-operator/controllers/operands"
	identity "github.com/kubevirt/hyperconverged-cluster-operator/pkg/cloudidentity"
)

func TestCloudIdentity(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Cloud identity operand suite")
}

var _ = BeforeSuite(commontestutils.CommonBeforeSuite)
var _ = Describe("Cloud identity resources", func() {
	var hc *hcov1.HyperConverged
	BeforeEach(func() {
		hc = commontestutils.NewHco()
	})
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
		hc.Spec.FeatureGates = fg.HyperConvergedFeatureGates{{Name: identity.ContainerPathVolumes, State: new(fg.Disabled)}}
		r = h.Ensure(req)
		Expect(r.Err).NotTo(HaveOccurred())
		Expect(r.Deleted).To(BeTrue())
	}, Entry("policy", NewPolicyHandler),
		Entry("binding", NewBindingHandler))
})
