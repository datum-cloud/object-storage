// SPDX-License-Identifier: AGPL-3.0-only

package objectstorage

import (
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	objectstoragev1alpha1 "go.datum.net/object-storage/api/objectstorage/v1alpha1"
)

func TestObjectStoreReady(t *testing.T) {
	const (
		pending  = `Waiting for the provider of ObjectStorageClass "a" to report.`
		removing = "The project's storage and all its data are being deleted."
	)
	provider := func(status metav1.ConditionStatus, generation int64) []metav1.Condition {
		return []metav1.Condition{{
			Type: "ProviderReady", Status: status, ObservedGeneration: generation,
			Reason: "FromProvider", Message: "Said by the provider.",
		}}
	}

	tests := []struct {
		name       string
		conditions []metav1.Condition
		deleting   bool
		status     metav1.ConditionStatus
		reason     string
		message    string
	}{
		{name: "missing", status: "False", reason: "Pending", message: pending},
		{name: "false", conditions: provider("False", 2), status: "False", reason: "FromProvider", message: "Said by the provider."},
		{name: "unknown", conditions: provider("Unknown", 2), status: "False", reason: "FromProvider", message: "Said by the provider."},
		{name: "true", conditions: provider("True", 2), status: "True", reason: "Ready", message: "The provider is ready."},
		{name: "true for an older generation", conditions: provider("True", 1), status: "True", reason: "Ready", message: "The provider is ready."},
		{name: "deleting while the provider is ready", conditions: provider("True", 2), deleting: true, status: "False", reason: "Deleting", message: removing},
		{name: "deleting while the provider fails", conditions: provider("False", 2), deleting: true, status: "False", reason: "Deleting", message: removing},
		{name: "deleting before the provider reported", deleting: true, status: "False", reason: "Deleting", message: removing},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &objectstoragev1alpha1.ObjectStore{ObjectMeta: metav1.ObjectMeta{Generation: 2}}
			store.Spec.ObjectStorageClassRef.Name = "a"
			store.Status.Conditions = tt.conditions
			if tt.deleting {
				now := metav1.Now()
				store.DeletionTimestamp = &now
			}

			got := objectStoreReady(store)
			if got.Type != "Ready" || got.Status != tt.status || got.Reason != tt.reason || got.Message != tt.message {
				t.Errorf("condition = %+v, want status %s, reason %s, message %q", got, tt.status, tt.reason, tt.message)
			}
			if got.ObservedGeneration != 2 {
				t.Errorf("observedGeneration = %d, want 2", got.ObservedGeneration)
			}
		})
	}
}

// Both kinds share readyFromProvider, so their constants must stay the same.
func TestObjectStoreConstantsMatchTheClass(t *testing.T) {
	for name, pair := range map[string][2]string{
		"ProviderReady": {objectstoragev1alpha1.ObjectStoreProviderReady, objectstoragev1alpha1.ObjectStorageClassProviderReady},
		"Ready":         {objectstoragev1alpha1.ObjectStoreReady, objectstoragev1alpha1.ObjectStorageClassReady},
		"ReasonReady":   {objectstoragev1alpha1.ObjectStoreReasonReady, objectstoragev1alpha1.ObjectStorageClassReasonReady},
		"ReasonPending": {objectstoragev1alpha1.ObjectStoreReasonPending, objectstoragev1alpha1.ObjectStorageClassReasonPending},
	} {
		if pair[0] != pair[1] {
			t.Errorf("%s: ObjectStore has %q, ObjectStorageClass has %q", name, pair[0], pair[1])
		}
	}
}
