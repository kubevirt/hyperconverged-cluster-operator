// Package cloudidentity exposes cloud workload identity tokens to opted-in guests.
package cloudidentity

const (
	ContainerPathVolumes = "ContainerPathVolumes"
	InjectLabel          = "cloud-identity.kubevirt.io/inject"
	VolumeName           = "cloud-identity-token"
	AWS                  = "aws"
	RoleAnnotation       = "eks.amazonaws.com/role-arn"
	TokenDirectory       = "/var/run/secrets/eks.amazonaws.com/serviceaccount"
)
