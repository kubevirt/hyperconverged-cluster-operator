package tlssecprofile

import (
	openshiftconfigv1 "github.com/openshift/api/config/v1"
	"k8s.io/apimachinery/pkg/util/sets"
)

var (
	validCipherNames = sets.New[string]()
	validGroupNames  = sets.New[openshiftconfigv1.TLSGroup](
		openshiftconfigv1.TLSGroupX25519,
		openshiftconfigv1.TLSGroupSecP256r1,
		openshiftconfigv1.TLSGroupSecP384r1,
		openshiftconfigv1.TLSGroupSecP521r1,
		openshiftconfigv1.TLSGroupX25519MLKEM768,
		openshiftconfigv1.TLSGroupSecP256r1MLKEM768,
		openshiftconfigv1.TLSGroupSecP384r1MLKEM1024,
	)
)

// source: golang 1.27's crypto/tls/defaults_fips140.go
var fipsAllowedGroup = sets.New[openshiftconfigv1.TLSGroup](
	openshiftconfigv1.TLSGroupX25519MLKEM768,
	openshiftconfigv1.TLSGroupSecP256r1MLKEM768,
	openshiftconfigv1.TLSGroupSecP384r1MLKEM1024,
	// tls.MLKEM1024: not suppoerted in openshiftconfigv1
	openshiftconfigv1.TLSGroupSecP256r1,
	openshiftconfigv1.TLSGroupSecP384r1,
	openshiftconfigv1.TLSGroupSecP521r1,
)

func init() {
	for _, profile := range openshiftconfigv1.TLSProfiles {
		validCipherNames.Insert(profile.Ciphers...)
	}
}

func isValidCipherName(cipher string) bool {
	return validCipherNames.Has(cipher)
}

func isValidGroupName(group openshiftconfigv1.TLSGroup) bool {
	return validGroupNames.Has(group)
}
