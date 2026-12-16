package validator

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	admissionv1 "k8s.io/api/admission/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/serializer"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	hcov1 "github.com/kubevirt/hyperconverged-cluster-operator/api/v1"
	hcofg "github.com/kubevirt/hyperconverged-cluster-operator/api/v1/featuregates"
	hcov1beta1 "github.com/kubevirt/hyperconverged-cluster-operator/api/v1beta1"
	"github.com/kubevirt/hyperconverged-cluster-operator/controllers/commontestutils"
)

var _ = Describe("utilityVolumes dependents admission", func() {
	for _, apiVersion := range []string{"v1", "v1beta1"} {
		for _, operation := range []admissionv1.Operation{admissionv1.Create, admissionv1.Update} {
			Context(apiVersion+" "+string(operation), func() {
				DescribeTable("requires the feature gates that an enabled feature gate depends on", func(ctx context.Context, gates hcofg.HyperConvergedFeatureGates, expectedErr string) {
					requested := commontestutils.NewHco()
					previous := requested.DeepCopy()
					requested.Annotations = map[string]string{"test.example/update": "true"}
					requested.Spec.FeatureGates = gates

					cli := commontestutils.InitClient(nil)
					scheme := cli.Scheme()
					codec := serializer.NewCodecFactory(scheme).LegacyCodec(hcov1.SchemeGroupVersion, hcov1beta1.SchemeGroupVersion)
					var object, oldObject runtime.Object = requested, previous
					var handler admission.Handler = NewWebhookHandler(GinkgoLogr, cli, admission.NewDecoder(scheme), requested.Namespace, false)
					if apiVersion == "v1beta1" {
						converted := &hcov1beta1.HyperConverged{}
						oldConverted := &hcov1beta1.HyperConverged{}
						Expect(converted.ConvertFrom(requested)).To(Succeed())
						Expect(oldConverted.ConvertFrom(previous)).To(Succeed())
						object, oldObject = converted, oldConverted
						handler = NewWebhookV1Beta1Handler(GinkgoLogr, cli, admission.NewDecoder(scheme), requested.Namespace, false)
					}

					req := newRequest(operation, object, codec, true)
					if operation == admissionv1.Update {
						encoded, err := runtime.Encode(codec, oldObject)
						Expect(err).NotTo(HaveOccurred())
						req.OldObject = runtime.RawExtension{Raw: encoded}
					}

					response := handler.Handle(ctx, req)
					Expect(response.Allowed).To(Equal(expectedErr == ""), "%+v", response.Result)
					if expectedErr != "" {
						Expect(response.Result.Message).To(ContainSubstring(expectedErr))
					}
				},
					Entry("allows the defaults", nil, ""),
					Entry("rejects disabling utilityVolumes alone", hcofg.HyperConvergedFeatureGates{
						{Name: "utilityVolumes", State: new(hcofg.Disabled)},
					}, "the incrementalBackup feature gate requires the utilityVolumes feature gate"),
					Entry("rejects explicitly enabling incrementalBackup without utilityVolumes", hcofg.HyperConvergedFeatureGates{
						{Name: "utilityVolumes", State: new(hcofg.Disabled)},
						{Name: "incrementalBackup", State: new(hcofg.Enabled)},
					}, "the incrementalBackup feature gate requires the utilityVolumes feature gate"),
					Entry("allows disabling both utilityVolumes and incrementalBackup", hcofg.HyperConvergedFeatureGates{
						{Name: "utilityVolumes", State: new(hcofg.Disabled)},
						{Name: "incrementalBackup", State: new(hcofg.Disabled)},
					}, ""),
					Entry("allows disabling incrementalBackup alone", hcofg.HyperConvergedFeatureGates{
						{Name: "incrementalBackup", State: new(hcofg.Disabled)},
					}, ""),
					Entry("allows enabling externalVMSnapshot with the default utilityVolumes", hcofg.HyperConvergedFeatureGates{
						{Name: "externalVMSnapshot", State: new(hcofg.Enabled)},
					}, ""),
					Entry("rejects enabling externalVMSnapshot without utilityVolumes", hcofg.HyperConvergedFeatureGates{
						{Name: "utilityVolumes", State: new(hcofg.Disabled)},
						{Name: "incrementalBackup", State: new(hcofg.Disabled)},
						{Name: "externalVMSnapshot", State: new(hcofg.Enabled)},
					}, "the externalVMSnapshot feature gate requires the utilityVolumes feature gate"),
					Entry("rejects externalVMSnapshot and incrementalBackup without utilityVolumes", hcofg.HyperConvergedFeatureGates{
						{Name: "utilityVolumes", State: new(hcofg.Disabled)},
						{Name: "externalVMSnapshot", State: new(hcofg.Enabled)},
					}, "the incrementalBackup feature gate requires the utilityVolumes feature gate"),
					Entry("allows enabling offlineIncrementalBackup with the default incrementalBackup", hcofg.HyperConvergedFeatureGates{
						{Name: "offlineIncrementalBackup", State: new(hcofg.Enabled)},
					}, ""),
					Entry("allows disabling both incrementalBackup and offlineIncrementalBackup", hcofg.HyperConvergedFeatureGates{
						{Name: "incrementalBackup", State: new(hcofg.Disabled)},
						{Name: "offlineIncrementalBackup", State: new(hcofg.Disabled)},
					}, ""),
					Entry("rejects enabling offlineIncrementalBackup without incrementalBackup", hcofg.HyperConvergedFeatureGates{
						{Name: "incrementalBackup", State: new(hcofg.Disabled)},
						{Name: "offlineIncrementalBackup", State: new(hcofg.Enabled)},
					}, "the offlineIncrementalBackup feature gate requires the incrementalBackup feature gate"),
				)
			})
		}
	}
})
