// SPDX-License-Identifier: AGPL-3.0-only

// Package objectstorage holds the controllers for the
// objectstorage.datumapis.com API group.
package objectstorage

import (
	"context"
	"fmt"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	objectstoragev1alpha1 "go.datum.net/object-storage/api/objectstorage/v1alpha1"
)

// objectStorageClassFieldManager records this controller's status changes in
// managedFields. It doesn't prevent overwrites; resourceVersion does.
const objectStorageClassFieldManager = "object-storage-objectstorageclass"

// ObjectStorageClassReconciler sets the Ready condition of each class from the
// ProviderReady condition that its provider controller writes.
type ObjectStorageClassReconciler struct {
	client client.Client
}

// +kubebuilder:rbac:groups=objectstorage.datumapis.com,resources=objectstorageclasses,verbs=get;list;watch
// +kubebuilder:rbac:groups=objectstorage.datumapis.com,resources=objectstorageclasses/status,verbs=update

// Reconcile returns an error only when a retry can fix it. Waiting for the
// provider isn't an error: its status update triggers the next reconcile.
func (r *ObjectStorageClassReconciler) Reconcile(ctx context.Context, req reconcile.Request) (ctrl.Result, error) {
	var class objectstoragev1alpha1.ObjectStorageClass
	if err := r.client.Get(ctx, req.NamespacedName, &class); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	ready := objectStorageClassReady(&class)
	current := apimeta.FindStatusCondition(class.Status.Conditions, ready.Type)
	if current != nil && apiequality.Semantic.DeepEqual(*current, ready) &&
		class.Status.ObservedGeneration == class.Generation {
		return ctrl.Result{}, nil
	}

	// The update sends the whole status, including the provider's condition. If
	// the provider wrote since the read, it fails with a conflict and is retried.
	apimeta.SetStatusCondition(&class.Status.Conditions, ready)
	class.Status.ObservedGeneration = class.Generation
	if err := r.client.Status().Update(ctx, &class, client.FieldOwner(objectStorageClassFieldManager)); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, fmt.Errorf("updating status: %w", err)
	}
	log.FromContext(ctx).Info("updated class readiness", "ready", ready.Status, "reason", ready.Reason)
	return ctrl.Result{}, nil
}

// objectStorageClassReady computes the Ready condition of a class from
// ProviderReady, whatever generation the provider wrote it for. The only field
// that can change is default, which the provider doesn't act on, so its last
// result still holds. Compare the generations here if that stops being true.
func objectStorageClassReady(class *objectstoragev1alpha1.ObjectStorageClass) metav1.Condition {
	ready := metav1.Condition{
		Type:               objectstoragev1alpha1.ObjectStorageClassReady,
		Status:             metav1.ConditionFalse,
		ObservedGeneration: class.Generation,
		LastTransitionTime: metav1.Now().Rfc3339Copy(),
	}

	provider := apimeta.FindStatusCondition(class.Status.Conditions, objectstoragev1alpha1.ObjectStorageClassProviderReady)
	switch {
	case provider == nil:
		ready.Reason = objectstoragev1alpha1.ObjectStorageClassReasonPending
		ready.Message = fmt.Sprintf("Waiting for provider %q to report.", class.Spec.Provider)
	case provider.Status == metav1.ConditionTrue:
		ready.Status = metav1.ConditionTrue
		ready.Reason = objectstoragev1alpha1.ObjectStorageClassReasonReady
		ready.Message = "The provider is ready."
	default:
		ready.Reason = provider.Reason
		ready.Message = provider.Message
	}

	if current := apimeta.FindStatusCondition(class.Status.Conditions, ready.Type); current != nil && current.Status == ready.Status {
		ready.LastTransitionTime = current.LastTransitionTime
	}
	return ready
}

// SetupWithManager sets up the controller with the Manager. It has no
// predicates, because ProviderReady changes don't change the generation.
func (r *ObjectStorageClassReconciler) SetupWithManager(mgr ctrl.Manager) error {
	r.client = mgr.GetClient()

	return ctrl.NewControllerManagedBy(mgr).
		Named("objectstorageclass").
		For(&objectstoragev1alpha1.ObjectStorageClass{}).
		Complete(r)
}
