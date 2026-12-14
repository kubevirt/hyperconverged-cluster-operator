package clusterinfo

import (
	"context"

	"github.com/go-logr/logr"
	openshiftconfigv1 "github.com/openshift/api/config/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	hcoutil "github.com/kubevirt/hyperconverged-cluster-operator/pkg/util"
)

type ClusterInfoMock struct {
	platformType        openshiftconfigv1.PlatformType
	isOpenshift         bool
	runningLocally      bool
	isManagedByOLM      bool
	monitoringAvailable bool
}

// make sure ClusterInfoMock implements hcoutil.ClusterInfo
var _ hcoutil.ClusterInfo = &ClusterInfoMock{}

func New(opts ...MockOption) *ClusterInfoMock {
	mock := &ClusterInfoMock{}

	for _, op := range opts {
		op(mock)
	}

	return mock
}

func NewGetClusterInfo(opts ...MockOption) func() hcoutil.ClusterInfo {
	ci := New(opts...)

	return func() hcoutil.ClusterInfo {
		return ci
	}
}

func (ClusterInfoMock) Init(_ context.Context, _ client.Client, _ logr.Logger) error {
	return nil
}

func (c ClusterInfoMock) IsOpenshift() bool {
	return c.isOpenshift
}

func (c ClusterInfoMock) IsHyperShiftManaged() bool {
	return false
}

func (c ClusterInfoMock) IsRunningLocally() bool {
	return c.runningLocally
}

func (c ClusterInfoMock) IsManagedByOLM() bool {
	return c.isManagedByOLM
}

func (ClusterInfoMock) IsConsolePluginImageProvided() bool {
	return true
}

func (c ClusterInfoMock) IsMonitoringAvailable() bool {
	return c.monitoringAvailable
}

func (ClusterInfoMock) IsDeschedulerAvailable() bool {
	return true
}

func (ClusterInfoMock) IsDeschedulerCRDDeployed(ctx context.Context, cl client.Client) bool {
	return true
}

func (ClusterInfoMock) IsSingleStackIPv6() bool {
	return true
}

func (c ClusterInfoMock) PlatformType() openshiftconfigv1.PlatformType { return c.platformType }

func WithPlatformType(platform openshiftconfigv1.PlatformType) MockOption {
	return func(mock *ClusterInfoMock) { mock.platformType = platform }
}
