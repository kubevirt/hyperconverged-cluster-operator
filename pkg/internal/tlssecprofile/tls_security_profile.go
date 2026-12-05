package tlssecprofile

import (
	"cmp"
	"context"
	"crypto/tls"
	"slices"
	"strconv"
	"strings"

	"github.com/go-logr/logr"
	openshiftconfigv1 "github.com/openshift/api/config/v1"
	"github.com/openshift/library-go/pkg/crypto"
	"k8s.io/apimachinery/pkg/util/sets"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
)

const (
	APIServerCRName = "cluster"
)

// GetTLSSecurityProfile returns the most prioritized profile - first from HCO CR, then from the APIServer, the default
// It assumes fromHC is a result of ValidateAPIServerTLSSecurityProfile(hco.spec.TLSSecurityProfile)
func GetTLSSecurityProfile(fromHC *openshiftconfigv1.TLSSecurityProfile) *openshiftconfigv1.TLSSecurityProfile {
	profile := cmp.Or(
		fromHC.DeepCopy(),
		getAPIServerProfile(),
		defaultTLSSecurityProfile(),
	)

	// this should never happen, because it is validated in the webhook for HCO, and set in Refresh() for the APIServer CR
	if profile.Type == openshiftconfigv1.TLSProfileCustomType && profile.Custom == nil {
		logf.Log.WithName("tls-security-profile-logger").Info(`WARNING: The provided TLS Security Profile is  wrong: the type is "Custom", but the custom field is not set`)
		intermediateProfile := openshiftconfigv1.TLSProfiles[openshiftconfigv1.TLSProfileIntermediateType]
		profile.Custom = &openshiftconfigv1.CustomTLSProfile{
			TLSProfileSpec: openshiftconfigv1.TLSProfileSpec{
				Ciphers:       slices.Clone(intermediateProfile.Ciphers),
				Groups:        slices.Clone(intermediateProfile.Groups),
				MinTLSVersion: intermediateProfile.MinTLSVersion,
			},
		}
	}

	return profile
}

func GetCipherSuitesAndMinTLSVersion(fromHC *openshiftconfigv1.TLSSecurityProfile) ([]string, openshiftconfigv1.TLSProtocolVersion) {
	profile := GetTLSSecurityProfile(fromHC)

	if profile.Type == openshiftconfigv1.TLSProfileCustomType {
		return profile.Custom.Ciphers, profile.Custom.MinTLSVersion
	}

	return slices.Clone(openshiftconfigv1.TLSProfiles[profile.Type].Ciphers), openshiftconfigv1.TLSProfiles[profile.Type].MinTLSVersion
}

func GetCipherSuitesAndMinTLSVersionInGolangFormat(fromHC *openshiftconfigv1.TLSSecurityProfile) (ciphers []uint16, minTLSVersion uint16) {
	cipherNames, minTypedTLSVersion := GetCipherSuitesAndMinTLSVersion(fromHC)

	goCiphers := crypto.CipherSuitesOrDie(crypto.OpenSSLToIANACipherSuites(cipherNames))
	goMinTLSVersion := crypto.TLSVersionOrDie(string(minTypedTLSVersion))

	return goCiphers, goMinTLSVersion
}

// insecureIANACipherSuites is the set of IANA cipher suite names that Go
// classifies as insecure (e.g. CBC-SHA256 and 3DES suites, part of the Old
// TLS profile).
var insecureIANACipherSuites = func() sets.Set[string] {
	insecure := sets.New[string]()
	for _, suite := range tls.InsecureCipherSuites() {
		insecure.Insert(suite.Name)
	}
	return insecure
}()

// GetSecureCipherSuitesAndMinTLSVersion returns the effective profile's
// cipher suites as IANA names, with the suites Go classifies as insecure
// removed, and the minimum TLS version clamped to VersionTLS12.
// Operand webhook binaries built on Kubernetes TLS flag parsing (e.g.
// virt-network-resources-injector) fatally reject insecure suites and
// pre-TLS1.2 minimum versions at startup. Nothing is lost in practice:
// the only client of these webhooks is the kube-apiserver, which
// negotiates TLS 1.2+ with secure suites only.
func GetSecureCipherSuitesAndMinTLSVersion(fromHC *openshiftconfigv1.TLSSecurityProfile) ([]string, openshiftconfigv1.TLSProtocolVersion) {
	cipherNames, minTLSVersion := GetCipherSuitesAndMinTLSVersion(fromHC)
	if minTLSVersion < openshiftconfigv1.VersionTLS12 {
		minTLSVersion = openshiftconfigv1.VersionTLS12
	}

	ianaCiphers := crypto.OpenSSLToIANACipherSuites(cipherNames)
	return slices.DeleteFunc(ianaCiphers, insecureIANACipherSuites.Has), minTLSVersion
}

// GetGroups returns the TLS groups from the effective profile.
// For Custom profiles, returns the custom groups (which may be nil/empty).
// For named profiles (Old/Intermediate/Modern), returns groups from TLSProfiles.
func GetGroups(fromHC *openshiftconfigv1.TLSSecurityProfile) []openshiftconfigv1.TLSGroup {
	profile := GetTLSSecurityProfile(fromHC)

	if profile.Type == openshiftconfigv1.TLSProfileCustomType {
		return profile.Custom.Groups
	}

	return slices.Clone(openshiftconfigv1.TLSProfiles[profile.Type].Groups)
}

// GetFIPSCompliantGroups returns the TLS groups from the effective profile, only if they are supported in non-FIPS applications.
// For Custom profiles, returns the custom groups (which may be nil/empty).
// For named profiles (Old/Intermediate/Modern), returns groups from TLSProfiles.
func GetFIPSCompliantGroups(fromHC *openshiftconfigv1.TLSSecurityProfile) []openshiftconfigv1.TLSGroup {
	profile := GetTLSSecurityProfile(fromHC)

	var groups []openshiftconfigv1.TLSGroup
	if profile.Type == openshiftconfigv1.TLSProfileCustomType {
		groups = slices.Clone(profile.Custom.Groups)
	} else {
		groups = slices.Clone(openshiftconfigv1.TLSProfiles[profile.Type].Groups)
	}

	groups = slices.DeleteFunc(groups, nonFIPSGroups.Has)

	return groups
}

// GetGroupsInGolangFormat returns the TLS groups as Go tls.CurveID values.
func GetGroupsInGolangFormat(fromHC *openshiftconfigv1.TLSSecurityProfile) []tls.CurveID {
	groups := GetGroups(fromHC)
	if len(groups) == 0 {
		return nil
	}

	curveIDs, unsupported := crypto.TLSGroupsToCurveIDs(groups)
	if len(unsupported) > 0 {
		logf.Log.WithName("tls-security-profile-logger").Info("unsupported TLS groups ignored", "groups", unsupported)
	}

	return curveIDs
}

// GetGroupsInStringFormat returns the TLS groups as a comma delimited list of numeric
// Go tls.CurveID values, e.g. "4588,29,23,24". Operands expecting group names rather than
// numeric values should use GetGroups instead.
func GetGroupsInStringFormat(fromHC *openshiftconfigv1.TLSSecurityProfile) string {
	groups := GetGroupsInGolangFormat(fromHC)
	s := make([]string, len(groups))
	for i, value := range groups {
		s[i] = strconv.Itoa(int(value))
	}
	return strings.Join(s, ",")
}

func SetHyperConvergedTLSSecurityProfile(fromHC *openshiftconfigv1.TLSSecurityProfile) {
	setHyperConvergedProfile(fromHC)
}

func MutateTLSConfig(isCertBasedAuth bool) func(cfg *tls.Config) {
	return func(cfg *tls.Config) {
		// This callback executes on each client call returning a new config to be used
		// please be aware that the APIServer is using http keepalive so this is going to
		// be executed only after a while for fresh connections and not on existing ones
		cfg.GetConfigForClient = func(_ *tls.ClientHelloInfo) (*tls.Config, error) {
			hcProfile := getHyperConvergedProfile()
			cipherSuites, minVersion := GetCipherSuitesAndMinTLSVersionInGolangFormat(hcProfile)
			config := cfg.Clone()

			config.MinVersion = minVersion
			if minVersion < tls.VersionTLS13 {
				config.CipherSuites = cipherSuites
			}

			if curvePrefs := GetGroupsInGolangFormat(hcProfile); len(curvePrefs) > 0 {
				config.CurvePreferences = curvePrefs
			}

			if isCertBasedAuth {
				config.InsecureSkipVerify = false
				config.ClientCAs = metricsEndpointCAPool.get()
				config.ClientAuth = tls.RequireAndVerifyClientCert
			}

			return config, nil
		}
	}
}

var validTLSAdherence = []openshiftconfigv1.TLSAdherencePolicy{
	openshiftconfigv1.TLSAdherencePolicyNoOpinion,
	openshiftconfigv1.TLSAdherencePolicyLegacyAdheringComponentsOnly,
	openshiftconfigv1.TLSAdherencePolicyStrictAllComponents,
}

func Refresh(ctx context.Context, cl client.Client) (modified bool, err error) {
	apiServer := &openshiftconfigv1.APIServer{}

	logger := logr.FromContextOrDiscard(ctx)

	key := client.ObjectKey{Name: APIServerCRName}
	err = cl.Get(ctx, key, apiServer)
	if err != nil {
		return false, err
	}

	// HCO is already in StrictAllComponents mode, so we don't really care about the spec.tlsAdherence field
	// We just log for unknown value. But no behavior changes are needed.
	if !slices.Contains(validTLSAdherence, apiServer.Spec.TLSAdherence) {
		logger.Info("Unknown value for the APIServer's spec.tlsAdherence", "value", string(apiServer.Spec.TLSAdherence))
	}

	return setAPIServerProfile(validateAPIServerTLSSecurityProfile(apiServer.Spec.TLSSecurityProfile, logger)), nil
}

func defaultTLSSecurityProfile() *openshiftconfigv1.TLSSecurityProfile {
	return &openshiftconfigv1.TLSSecurityProfile{
		Type:         openshiftconfigv1.TLSProfileIntermediateType,
		Intermediate: &openshiftconfigv1.IntermediateTLSProfile{},
	}
}

func validateAPIServerTLSSecurityProfile(apiServerTLSSecurityProfile *openshiftconfigv1.TLSSecurityProfile, logger logr.Logger) *openshiftconfigv1.TLSSecurityProfile {
	if apiServerTLSSecurityProfile == nil || apiServerTLSSecurityProfile.Type != openshiftconfigv1.TLSProfileCustomType {
		return apiServerTLSSecurityProfile
	}

	intermediateProfile := openshiftconfigv1.TLSProfiles[openshiftconfigv1.TLSProfileIntermediateType]
	validatedAPIServerTLSSecurityProfile := &openshiftconfigv1.TLSSecurityProfile{
		Type: openshiftconfigv1.TLSProfileCustomType,
		Custom: &openshiftconfigv1.CustomTLSProfile{
			TLSProfileSpec: openshiftconfigv1.TLSProfileSpec{
				Ciphers:       slices.Clone(intermediateProfile.Ciphers),
				Groups:        slices.Clone(intermediateProfile.Groups),
				MinTLSVersion: intermediateProfile.MinTLSVersion,
			},
		},
	}

	if apiServerTLSSecurityProfile.Custom == nil {
		logger.Error(nil, "invalid custom configuration for TLSSecurityProfile on the APIServer CR, taking default values", "apiServerTLSSecurityProfile", apiServerTLSSecurityProfile)
		return validatedAPIServerTLSSecurityProfile
	}

	validatedAPIServerTLSSecurityProfile.Custom = &openshiftconfigv1.CustomTLSProfile{
		TLSProfileSpec: openshiftconfigv1.TLSProfileSpec{
			MinTLSVersion: apiServerTLSSecurityProfile.Custom.MinTLSVersion,
			Ciphers:       filterAndValidateCiphers(apiServerTLSSecurityProfile.Custom.Ciphers, logger),
			Groups:        filterAndValidateGroups(apiServerTLSSecurityProfile.Custom.Groups, logger),
		},
	}

	return validatedAPIServerTLSSecurityProfile
}

func filterAndValidateCiphers(ciphers []string, logger logr.Logger) []string {
	var filtered []string
	for _, cipher := range ciphers {
		if isValidCipherName(cipher) {
			filtered = append(filtered, cipher)
		} else {
			logger.Error(nil, "invalid cipher name on the APIServer CR, ignoring it", "cipher", cipher)
		}
	}

	return filtered
}

func filterAndValidateGroups(groups []openshiftconfigv1.TLSGroup, logger logr.Logger) []openshiftconfigv1.TLSGroup {
	var filtered []openshiftconfigv1.TLSGroup
	for _, group := range groups {
		if isValidGroupName(group) {
			filtered = append(filtered, group)
		} else {
			logger.Error(nil, "invalid group name on the APIServer CR, ignoring it", "group", group)
		}
	}

	return filtered
}

// nonFIPSGroups is the set of TLS groups that are NOT approved for use
// under FIPS 140-3 / NIST SP 800-56Ar3. X25519 and X25519MLKEM768 rely
// on Curve25519 arithmetic which is excluded from the FIPS-approved list
// (see TRT-2597 and NIST SP 800-56Ar3 Appendix D).
var nonFIPSGroups = sets.New[openshiftconfigv1.TLSGroup](
	openshiftconfigv1.TLSGroupX25519,
	openshiftconfigv1.TLSGroupX25519MLKEM768,
)
