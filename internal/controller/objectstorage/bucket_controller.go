// SPDX-License-Identifier: AGPL-3.0-only

package objectstorage

import (
	"context"
	"fmt"
	"time"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/cluster"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mchandler "sigs.k8s.io/multicluster-runtime/pkg/handler"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	"sigs.k8s.io/multicluster-runtime/pkg/multicluster"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	objectstoragev1alpha1 "go.datum.net/object-storage/api/objectstorage/v1alpha1"
)

const (
	// bucketFieldManager records this controller's status changes in
	// managedFields. It doesn't prevent overwrites; resourceVersion does.
	bucketFieldManager = "object-storage-bucket"

	// Several workers and a time limit keep a project that doesn't answer from
	// holding up the others.
	bucketWorkers          = 5
	bucketReconcileTimeout = 30 * time.Second
)

// BucketReconciler sets the Ready condition of every project's Buckets, from
// the ProviderReady condition that the provider controller writes and the
// project's ObjectStore.
type BucketReconciler struct {
	manager mcmanager.Manager
}

// +kubebuilder:rbac:groups=objectstorage.datumapis.com,resources=buckets,verbs=get;list;watch
// +kubebuilder:rbac:groups=objectstorage.datumapis.com,resources=buckets/status,verbs=update
// +kubebuilder:rbac:groups=objectstorage.datumapis.com,resources=objectstores,verbs=get;list;watch

// Reconcile handles one Bucket. It returns an error only when a retry can fix
// it. Waiting for the provider or the ObjectStore isn't an error: a change to
// either triggers the next reconcile.
func (r *BucketReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	// A project that is no longer connected gives ErrClusterNotFound, which the
	// builder's wrapper drops. Connecting again triggers a reconcile.
	project, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("getting project %q: %w", req.ClusterName, err)
	}
	return reconcileBucket(ctx, project.GetClient(), req.NamespacedName)
}

func reconcileBucket(ctx context.Context, c client.Client, key client.ObjectKey) (ctrl.Result, error) {
	var bucket objectstoragev1alpha1.Bucket
	if err := c.Get(ctx, key, &bucket); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	var store objectstoragev1alpha1.ObjectStore
	storeKey := client.ObjectKey{Name: objectstoragev1alpha1.ObjectStoreName}
	if err := c.Get(ctx, storeKey, &store); client.IgnoreNotFound(err) != nil {
		return ctrl.Result{}, fmt.Errorf("reading the project's ObjectStore: %w", err)
	}

	// A missing ObjectStore has no conditions, so it isn't ready either.
	ready := bucketReady(&bucket, isObjectStoreReady(&store))
	current := apimeta.FindStatusCondition(bucket.Status.Conditions, ready.Type)
	if current != nil && apiequality.Semantic.DeepEqual(*current, ready) &&
		bucket.Status.ObservedGeneration == bucket.Generation {
		return ctrl.Result{}, nil
	}

	// The update sends the whole status, including what the provider wrote. If
	// the provider wrote since the read, it fails with a conflict and is retried.
	apimeta.SetStatusCondition(&bucket.Status.Conditions, ready)
	bucket.Status.ObservedGeneration = bucket.Generation
	if err := c.Status().Update(ctx, &bucket, client.FieldOwner(bucketFieldManager)); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, fmt.Errorf("updating status: %w", err)
	}
	log.FromContext(ctx).Info("updated bucket readiness", "ready", ready.Status, "reason", ready.Reason)
	return ctrl.Result{}, nil
}

func isObjectStoreReady(store *objectstoragev1alpha1.ObjectStore) bool {
	return apimeta.IsStatusConditionTrue(store.Status.Conditions, objectstoragev1alpha1.ObjectStoreReady)
}

// SetupWithManager sets up the controller for the projects that the manager
// connects to. Buckets have no predicates, because ProviderReady changes don't
// change the generation.
func (r *BucketReconciler) SetupWithManager(mgr mcmanager.Manager) error {
	r.manager = mgr

	return mcbuilder.ControllerManagedBy(mgr).
		Named("bucket").
		For(&objectstoragev1alpha1.Bucket{}).
		Watches(&objectstoragev1alpha1.ObjectStore{}, allBucketsInProject, mcbuilder.WithPredicates(objectStoreReadyChanged())).
		WithOptions(controller.TypedOptions[mcreconcile.Request]{
			MaxConcurrentReconciles: bucketWorkers,
			ReconciliationTimeout:   bucketReconcileTimeout,
		}).
		Complete(r)
}

// allBucketsInProject queues every Bucket in the project whose ObjectStore
// changed.
func allBucketsInProject(name multicluster.ClusterName, project cluster.Cluster) mchandler.EventHandler {
	return mchandler.EnqueueRequestsFromMapFunc(func(ctx context.Context, _ client.Object) []reconcile.Request {
		var buckets objectstoragev1alpha1.BucketList
		if err := project.GetClient().List(ctx, &buckets); err != nil {
			log.FromContext(ctx).Error(err, "listing buckets after the ObjectStore changed", "project", name)
			return nil
		}
		requests := make([]reconcile.Request, len(buckets.Items))
		for i := range buckets.Items {
			requests[i].NamespacedName = client.ObjectKeyFromObject(&buckets.Items[i])
		}
		return requests
	})(name, project)
}

// objectStoreReadyChanged drops ObjectStore updates that can't affect a Bucket,
// because each one that passes reconciles every Bucket in the project.
func objectStoreReadyChanged() predicate.Predicate {
	return predicate.Funcs{
		UpdateFunc: func(e event.UpdateEvent) bool {
			before, okBefore := e.ObjectOld.(*objectstoragev1alpha1.ObjectStore)
			after, okAfter := e.ObjectNew.(*objectstoragev1alpha1.ObjectStore)
			return !okBefore || !okAfter || isObjectStoreReady(before) != isObjectStoreReady(after)
		},
	}
}
