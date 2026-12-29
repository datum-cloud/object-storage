// SPDX-License-Identifier: AGPL-3.0-only

// Package projects connects the operator to the control planes that hold
// project resources, such as ObjectStores. Everything else, such as
// ObjectStorageClasses, lives in the platform control plane.
package projects

import (
	"fmt"

	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/cluster"
	"sigs.k8s.io/controller-runtime/pkg/manager"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	"sigs.k8s.io/multicluster-runtime/pkg/multicluster"
	"sigs.k8s.io/multicluster-runtime/providers/single"

	miloprovider "go.miloapis.com/milo/pkg/multicluster-runtime/milo"

	objectstoragev1alpha1 "go.datum.net/object-storage/api/objectstorage/v1alpha1"
	"go.datum.net/object-storage/internal/config"
)

const (
	// singleClusterName names the only cluster in single mode.
	singleClusterName = "single"

	// projectConnections is how many projects are connected at once, so a
	// restart doesn't go through every project one by one.
	projectConnections = 8
)

// +kubebuilder:rbac:groups=resourcemanager.miloapis.com,resources=projects,verbs=get;list;watch

// NewManager wraps mgr so that controllers can watch project resources in every
// project. Start the returned manager instead of mgr.
//
// Only the leader connects to projects. That is enough for controllers, but it
// means that webhooks, which run on every replica, must not use GetCluster.
func NewManager(mgr manager.Manager, mode config.DiscoveryMode) (mcmanager.Manager, error) {
	provider, err := newProvider(mgr, mode)
	if err != nil {
		return nil, err
	}
	return mcmanager.WithMultiCluster(mgr, provider)
}

func newProvider(mgr manager.Manager, mode config.DiscoveryMode) (multicluster.Provider, error) {
	switch mode {
	case config.DiscoveryModeSingle:
		return single.New(singleClusterName, mgr), nil
	case config.DiscoveryModeMilo:
		provider, err := miloprovider.New(mgr, miloprovider.Options{
			ProjectRestConfig:       mgr.GetConfig(),
			MaxConcurrentReconciles: projectConnections,
			PrestartInformers:       []client.Object{&objectstoragev1alpha1.ObjectStore{}, &objectstoragev1alpha1.Bucket{}},
			// Without it, project caches don't know our types.
			ClusterOptions: []cluster.Option{func(o *cluster.Options) { o.Scheme = mgr.GetScheme() }},
		})
		if err != nil {
			return nil, fmt.Errorf("creating Milo provider: %w", err)
		}
		return provider, nil
	default:
		return nil, fmt.Errorf("unknown discovery mode %q", mode)
	}
}

func objectStorageScheme() (*runtime.Scheme, error) {
	scheme := runtime.NewScheme()
	if err := objectstoragev1alpha1.AddToScheme(scheme); err != nil {
		return nil, fmt.Errorf("building scheme: %w", err)
	}
	return scheme, nil
}
