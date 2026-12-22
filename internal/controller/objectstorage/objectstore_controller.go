// SPDX-License-Identifier: AGPL-3.0-only

package objectstorage

import (
	"context"
	"fmt"
	"time"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/log"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	objectstoragev1alpha1 "go.datum.net/object-storage/api/objectstorage/v1alpha1"
)

const (
	// objectStoreFieldManager records this controller's status changes in
	// managedFields. It doesn't prevent overwrites; resourceVersion does.
	objectStoreFieldManager = "object-storage-objectstore"

	// Several workers and a time limit keep a project that doesn't answer from
	// holding up the others.
	objectStoreWorkers          = 5
	objectStoreReconcileTimeout = 30 * time.Second
)

// ObjectStoreReconciler sets the Ready condition of each project's ObjectStore
// from the ProviderReady condition that its provider controller writes.
type ObjectStoreReconciler struct {
	manager mcmanager.Manager
}

// +kubebuilder:rbac:groups=objectstorage.datumapis.com,resources=objectstores,verbs=get;list;watch
// +kubebuilder:rbac:groups=objectstorage.datumapis.com,resources=objectstores/status,verbs=update

// Reconcile handles the ObjectStore of one project. It returns an error only
// when a retry can fix it. Waiting for the provider isn't an error: its status
// update triggers the next reconcile.
func (r *ObjectStoreReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	// A project that is no longer connected gives ErrClusterNotFound, which the
	// builder's wrapper drops. Connecting again triggers a reconcile.
	project, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("getting project %q: %w", req.ClusterName, err)
	}
	return reconcileObjectStore(ctx, project.GetClient(), req.NamespacedName)
}

func reconcileObjectStore(ctx context.Context, c client.Client, key client.ObjectKey) (ctrl.Result, error) {
	var store objectstoragev1alpha1.ObjectStore
	if err := c.Get(ctx, key, &store); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	ready := objectStoreReady(&store)
	current := apimeta.FindStatusCondition(store.Status.Conditions, ready.Type)
	if current != nil && apiequality.Semantic.DeepEqual(*current, ready) &&
		store.Status.ObservedGeneration == store.Generation {
		return ctrl.Result{}, nil
	}

	// The update sends the whole status, including the provider's condition. If
	// the provider wrote since the read, it fails with a conflict and is retried.
	apimeta.SetStatusCondition(&store.Status.Conditions, ready)
	store.Status.ObservedGeneration = store.Generation
	if err := c.Status().Update(ctx, &store, client.FieldOwner(objectStoreFieldManager)); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, fmt.Errorf("updating status: %w", err)
	}
	log.FromContext(ctx).Info("updated object store readiness", "ready", ready.Status, "reason", ready.Reason)
	return ctrl.Result{}, nil
}

// objectStoreReady computes the Ready condition of an ObjectStore. The class
// can't change, so the provider's last result holds until the deletion starts.
func objectStoreReady(store *objectstoragev1alpha1.ObjectStore) metav1.Condition {
	if !store.DeletionTimestamp.IsZero() {
		return readyCondition(store.Status.Conditions, store.Generation, metav1.ConditionFalse,
			objectstoragev1alpha1.ObjectStoreReasonDeleting, "The project's storage and all its data are being deleted.")
	}
	return readyFromProvider(store.Status.Conditions, store.Generation,
		fmt.Sprintf("Waiting for the provider of ObjectStorageClass %q to report.", store.Spec.ObjectStorageClassRef.Name))
}

// SetupWithManager sets up the controller for the projects that the manager
// connects to. It has no predicates, because ProviderReady changes don't change
// the generation.
func (r *ObjectStoreReconciler) SetupWithManager(mgr mcmanager.Manager) error {
	r.manager = mgr

	return mcbuilder.ControllerManagedBy(mgr).
		Named("objectstore").
		For(&objectstoragev1alpha1.ObjectStore{}).
		WithOptions(controller.TypedOptions[mcreconcile.Request]{
			MaxConcurrentReconciles: objectStoreWorkers,
			ReconciliationTimeout:   objectStoreReconcileTimeout,
		}).
		Complete(r)
}
