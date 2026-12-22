// SPDX-License-Identifier: AGPL-3.0-only

package objectstorage

import (
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	objectstoragev1alpha1 "go.datum.net/object-storage/api/objectstorage/v1alpha1"
)

// readyFromProvider computes a Ready condition from ProviderReady, whatever
// generation the provider wrote it for. It copies the provider's reason and
// message, so use it only for resources that customers can't read, and only
// while nothing the provider acts on can change.
//
// ObjectStorageClass and ObjectStore use the same condition types and reasons.
func readyFromProvider(conditions []metav1.Condition, generation int64, pendingMessage string) metav1.Condition {
	provider := apimeta.FindStatusCondition(conditions, objectstoragev1alpha1.ObjectStorageClassProviderReady)
	switch {
	case provider == nil:
		return readyCondition(conditions, generation, metav1.ConditionFalse,
			objectstoragev1alpha1.ObjectStorageClassReasonPending, pendingMessage)
	case provider.Status == metav1.ConditionTrue:
		return readyCondition(conditions, generation, metav1.ConditionTrue,
			objectstoragev1alpha1.ObjectStorageClassReasonReady, "The provider is ready.")
	default:
		return readyCondition(conditions, generation, metav1.ConditionFalse, provider.Reason, provider.Message)
	}
}

// readyCondition builds a Ready condition. It keeps the transition time of the
// current one while the status stays the same.
func readyCondition(conditions []metav1.Condition, generation int64, status metav1.ConditionStatus, reason, message string) metav1.Condition {
	ready := metav1.Condition{
		Type:               objectstoragev1alpha1.ObjectStorageClassReady,
		Status:             status,
		ObservedGeneration: generation,
		LastTransitionTime: metav1.Now().Rfc3339Copy(),
		Reason:             reason,
		Message:            message,
	}
	if current := apimeta.FindStatusCondition(conditions, ready.Type); current != nil && current.Status == ready.Status {
		ready.LastTransitionTime = current.LastTransitionTime
	}
	return ready
}
