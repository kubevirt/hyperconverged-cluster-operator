package validator_test

import (
	"context"
	"errors"
	"os"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	admissionv1 "k8s.io/api/admission/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/serializer"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	hcov1 "github.com/kubevirt/hyperconverged-cluster-operator/api/v1"
	"github.com/kubevirt/hyperconverged-cluster-operator/controllers/commontestutils"
	"github.com/kubevirt/hyperconverged-cluster-operator/pkg/util"
	"github.com/kubevirt/hyperconverged-cluster-operator/pkg/webhooks/validator"
)

const (
	ResourceInvalidNamespace = "an-arbitrary-hcoNamespace"
	HcoValidNamespace        = "kubevirt-hyperconverged"
)

var (
	ErrFakeHcoError = errors.New("fake HyperConverged error")
)

var _ = Describe("webhooks namespace validator", func() {
	var (
		nsValidatorScheme *runtime.Scheme
		testCodec         runtime.Codec
	)

	BeforeEach(func() {
		nsValidatorScheme = runtime.NewScheme()
		Expect(corev1.AddToScheme(nsValidatorScheme)).To(Succeed())
		testCodec = serializer.NewCodecFactory(nsValidatorScheme).LegacyCodec(corev1.SchemeGroupVersion)
	})

	Context("Check validating webhook for hcoNamespace deletion", func() {
		BeforeEach(func() {
			Expect(os.Setenv("OPERATOR_NAMESPACE", HcoValidNamespace)).To(Succeed())
		})

		cr := &hcov1.HyperConverged{
			Name:      util.HyperConvergedName,
			Namespace: HcoValidNamespace,
			Spec:      hcov1.HyperConvergedSpec{},
		}

		var ns runtime.Object = &corev1.Namespace{
			TypeMeta: metav1.TypeMeta{},
			Name:     HcoValidNamespace,
		}

		It("should allow the delete of the hcoNamespace if Hyperconverged CR doesn't exist", func() {
			cli := commontestutils.InitClient(nil)
			nsValidator := initNSValidator(nsValidatorScheme, cli)
			req := admission.Request{AdmissionRequest: newRequest(admissionv1.Delete, ns, testCodec)}

			res := nsValidator.Handle(context.TODO(), req)
			Expect(res.Allowed).To(BeTrue())
		})

		It("should not allow the delete of the hcoNamespace if Hyperconverged CR exists", func() {
			cli := commontestutils.InitClient([]client.Object{cr})
			nsValidator := initNSValidator(nsValidatorScheme, cli)
			req := admission.Request{AdmissionRequest: newRequest(admissionv1.Delete, ns, testCodec)}

			res := nsValidator.Handle(context.TODO(), req)
			Expect(res.Allowed).To(BeFalse())
		})

		It("should not allow when the request is not valid", func() {
			cli := commontestutils.InitClient([]client.Object{cr})
			nsValidator := initNSValidator(nsValidatorScheme, cli)
			req := admission.Request{Operation: admissionv1.Delete}

			res := nsValidator.Handle(context.TODO(), req)
			Expect(res.Allowed).To(BeFalse())
		})

		It("should not allow the delete of the hcoNamespace if failed to get Hyperconverged CR", func() {
			cli := commontestutils.InitClient([]client.Object{cr})

			cli.InitiateGetErrors(func(key client.ObjectKey) error {
				if key.Name == util.HyperConvergedName {
					return ErrFakeHcoError
				}
				return nil
			})

			nsValidator := initNSValidator(nsValidatorScheme, cli)
			req := admission.Request{AdmissionRequest: newRequest(admissionv1.Delete, ns, testCodec)}

			res := nsValidator.Handle(context.TODO(), req)
			Expect(res.Allowed).To(BeFalse())
		})

		It("should ignore other namespaces even if Hyperconverged CR exists", func() {
			cli := commontestutils.InitClient([]client.Object{cr})
			otherNs := &corev1.Namespace{
				Name: ResourceInvalidNamespace,
			}

			nsValidator := initNSValidator(nsValidatorScheme, cli)
			req := admission.Request{AdmissionRequest: newRequest(admissionv1.Delete, otherNs, testCodec)}

			res := nsValidator.Handle(context.TODO(), req)
			Expect(res.Allowed).To(BeTrue())
		})

		It("should allow other operations", func() {
			cli := commontestutils.InitClient([]client.Object{cr})
			nsValidator := initNSValidator(nsValidatorScheme, cli)
			req := admission.Request{AdmissionRequest: newRequest(admissionv1.Update, ns, testCodec)}

			res := nsValidator.Handle(context.TODO(), req)
			Expect(res.Allowed).To(BeTrue())
		})
	})

})

func initNSValidator(s *runtime.Scheme, testClient client.Client) *validator.NsValidator {
	decoder := admission.NewDecoder(s)
	nsValidator := validator.NewNSValidator(testClient, decoder, HcoValidNamespace)

	return nsValidator
}

func newRequest(operation admissionv1.Operation, object runtime.Object, encoder runtime.Encoder) admissionv1.AdmissionRequest {
	return admissionv1.AdmissionRequest{
		Operation: operation,
		OldObject: runtime.RawExtension{
			Raw:    []byte(runtime.EncodeOrDie(encoder, object)),
			Object: object,
		},
	}
}
