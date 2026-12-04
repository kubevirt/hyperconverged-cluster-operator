package operands

import (
	"errors"
	"maps"
	"reflect"
	"slices"
	"sync"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	hcov1 "github.com/kubevirt/hyperconverged-cluster-operator/api/v1"
	"github.com/kubevirt/hyperconverged-cluster-operator/controllers/common"
	"github.com/kubevirt/hyperconverged-cluster-operator/pkg/util"
)

func NewCmHandler(Client client.Client, Scheme *runtime.Scheme, required *corev1.ConfigMap) *GenericOperand {
	return NewGenericOperand(Client, Scheme, "ConfigMap", &cmHooks{required: required}, false)
}

func NewEditableCmHandler(Client client.Client, Scheme *runtime.Scheme, required *corev1.ConfigMap, managedKeys ...string) *GenericOperand {
	return NewGenericOperand(Client, Scheme, "ConfigMap", &cmHooks{required: required, editable: true, managedKeys: managedKeys}, false)
}

// NewDynamicEditableCmHandler computes desired data from the current HC while
// retaining the same managed-key semantics as NewEditableCmHandler.
func NewDynamicEditableCmHandler(cli client.Client, scheme *runtime.Scheme, makeCM newDynamicConfigMapFunc, managedKeys ...string) *GenericOperand {
	return NewGenericOperand(cli, scheme, "ConfigMap", &cmHooks{makeCM: makeCM, editable: true, managedKeys: managedKeys}, false)
}

type newDynamicConfigMapFunc func(*hcov1.HyperConverged) (*corev1.ConfigMap, error)

func NewDynamicCmHandler(Client client.Client, Scheme *runtime.Scheme, makeCM newDynamicConfigMapFunc) *GenericOperand {
	return NewGenericOperand(Client, Scheme, "ConfigMap", &dynamicCmHooks{makeCM: makeCM}, false)
}

type cmHooks struct {
	makeCM      newDynamicConfigMapFunc
	required    *corev1.ConfigMap
	editable    bool
	managedKeys []string
}

func (h cmHooks) GetFullCr(hc *hcov1.HyperConverged) (client.Object, error) {
	if h.makeCM != nil {
		return h.makeCM(hc)
	}
	return h.required.DeepCopy(), nil
}

func (h cmHooks) GetEmptyCr() client.Object {
	return &corev1.ConfigMap{}
}

func (h cmHooks) UpdateCR(req *common.HcoRequest, Client client.Client, exists runtime.Object, desired runtime.Object) (bool, bool, error) {
	found, ok := exists.(*corev1.ConfigMap)

	if !ok {
		return false, false, errors.New("can't convert to Configmap")
	}

	required, ok := desired.(*corev1.ConfigMap)
	if !ok {
		return false, false, errors.New("cannot convert desired object to ConfigMap")
	}
	labelChanged := !util.CompareLabels(required, found)
	if labelChanged {
		util.MergeLabels(&required.ObjectMeta, &found.ObjectMeta)
	}

	if h.editable {
		return h.reconcileUserEditableCM(req, Client, found, required, labelChanged)
	}

	return updateManagedConfigMap(req, Client, found, required, labelChanged)
}

func updateManagedConfigMap(req *common.HcoRequest, Client client.Client, found, required *corev1.ConfigMap, labelChanged bool) (bool, bool, error) {
	if !reflect.DeepEqual(found.Data, required.Data) || labelChanged {
		if req.HCOTriggered {
			req.Logger.Info("Updating existing ConfigMap to new opinionated values", "name", required.Name)
		} else {
			req.Logger.Info("Reconciling an externally updated ConfigMap to its opinionated values", "name", required.Name)
		}
		found.Data = maps.Clone(required.Data)
		err := Client.Update(req.Ctx, found)
		if err != nil {
			return false, false, err
		}
		return true, !req.HCOTriggered, nil
	}

	return labelChanged, false, nil
}

// reconcileUserEditableCM seeds any missing keys from the required data and
// always reconciles keys explicitly listed as operator-managed, without
// overwriting other user-modified values.
func (h cmHooks) reconcileUserEditableCM(req *common.HcoRequest, Client client.Client, found, required *corev1.ConfigMap, labelChanged bool) (bool, bool, error) {
	dataChanged := false
	if found.Data == nil {
		found.Data = make(map[string]string)
	}
	for k, v := range required.Data {
		if foundVal, exists := found.Data[k]; !exists || (slices.Contains(h.managedKeys, k) && foundVal != v) {
			found.Data[k] = v
			dataChanged = true
		}
	}
	if labelChanged || dataChanged {
		err := Client.Update(req.Ctx, found)
		if err != nil {
			return false, false, err
		}
	}
	return labelChanged || dataChanged, false, nil
}

type dynamicCmHooks struct {
	sync.Mutex
	makeCM newDynamicConfigMapFunc
	cache  *corev1.ConfigMap
}

func (h *dynamicCmHooks) Reset() {
	h.Lock()
	defer h.Unlock()

	h.cache = nil
}

func (h *dynamicCmHooks) GetFullCr(hc *hcov1.HyperConverged) (client.Object, error) {
	h.Lock()
	defer h.Unlock()

	if h.cache == nil {
		cm, err := h.makeCM(hc)
		if err != nil {
			return nil, err
		}
		h.cache = cm
	}

	return h.cache.DeepCopy(), nil
}

func (*dynamicCmHooks) GetEmptyCr() client.Object {
	return &corev1.ConfigMap{}
}

func (*dynamicCmHooks) UpdateCR(req *common.HcoRequest, Client client.Client, exists runtime.Object, desired runtime.Object) (bool, bool, error) {
	found, ok := exists.(*corev1.ConfigMap)
	if !ok {
		return false, false, errors.New("can't convert to ConfigMap")
	}
	required, ok := desired.(*corev1.ConfigMap)
	if !ok {
		return false, false, errors.New("can't convert desired to ConfigMap")
	}

	labelChanged := !util.CompareLabels(required, found)
	if labelChanged {
		util.MergeLabels(&required.ObjectMeta, &found.ObjectMeta)
	}

	return updateManagedConfigMap(req, Client, found, required, labelChanged)
}
