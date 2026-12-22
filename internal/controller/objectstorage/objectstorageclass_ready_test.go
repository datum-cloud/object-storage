// SPDX-License-Identifier: AGPL-3.0-only

package objectstorage

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	objectstoragev1alpha1 "go.datum.net/object-storage/api/objectstorage/v1alpha1"
)

func TestObjectStorageClassReady(t *testing.T) {
	const pendingMessage = `Waiting for provider "example" to report.`
	provider := func(status metav1.ConditionStatus, generation int64) *metav1.Condition {
		return &metav1.Condition{
			Type: "ProviderReady", Status: status, ObservedGeneration: generation,
			Reason: "FromProvider", Message: "Said by the provider.",
		}
	}

	tests := []struct {
		name     string
		provider *metav1.Condition
		status   metav1.ConditionStatus
		reason   string
		message  string
	}{
		{name: "missing", status: "False", reason: "Pending", message: pendingMessage},
		{name: "true for an older generation", provider: provider("True", 1), status: "True", reason: "Ready", message: "The provider is ready."},
		{name: "false for an older generation", provider: provider("False", 1), status: "False", reason: "FromProvider", message: "Said by the provider."},
		{name: "true without a generation", provider: provider("True", 0), status: "True", reason: "Ready", message: "The provider is ready."},
		{name: "false", provider: provider("False", 2), status: "False", reason: "FromProvider", message: "Said by the provider."},
		{name: "unknown", provider: provider("Unknown", 2), status: "False", reason: "FromProvider", message: "Said by the provider."},
		{name: "true", provider: provider("True", 2), status: "True", reason: "Ready", message: "The provider is ready."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			class := &objectstoragev1alpha1.ObjectStorageClass{
				ObjectMeta: metav1.ObjectMeta{Generation: 2},
				Spec:       objectstoragev1alpha1.ObjectStorageClassSpec{Provider: "example"},
			}
			if tt.provider != nil {
				class.Status.Conditions = []metav1.Condition{*tt.provider}
			}

			got := objectStorageClassReady(class)
			if got.Type != "Ready" || got.Status != tt.status || got.Reason != tt.reason || got.Message != tt.message {
				t.Errorf("condition = %+v, want status %s, reason %s, message %q", got, tt.status, tt.reason, tt.message)
			}
			if got.ObservedGeneration != 2 {
				t.Errorf("observedGeneration = %d, want 2", got.ObservedGeneration)
			}
		})
	}
}

func TestObjectStorageClassReadyTransitionTime(t *testing.T) {
	before := metav1.NewTime(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	class := &objectstoragev1alpha1.ObjectStorageClass{
		ObjectMeta: metav1.ObjectMeta{Generation: 2},
		Status: objectstoragev1alpha1.ObjectStorageClassStatus{Conditions: []metav1.Condition{
			{Type: "Ready", Status: "False", Reason: "Pending", LastTransitionTime: before},
			{Type: "ProviderReady", Status: "False", Reason: "FromProvider", ObservedGeneration: 2},
		}},
	}

	if got := objectStorageClassReady(class); !got.LastTransitionTime.Equal(&before) {
		t.Errorf("transition time changed to %v while the status stayed False", got.LastTransitionTime)
	}
	class.Status.Conditions[1].Status = "True"
	if got := objectStorageClassReady(class); !got.LastTransitionTime.After(before.Time) {
		t.Errorf("transition time stayed %v when the status changed", got.LastTransitionTime)
	}
}
