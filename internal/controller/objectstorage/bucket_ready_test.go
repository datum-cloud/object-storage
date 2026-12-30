// SPDX-License-Identifier: AGPL-3.0-only

package objectstorage

import (
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/event"

	objectstoragev1alpha1 "go.datum.net/object-storage/api/objectstorage/v1alpha1"
)

func TestBucketReady(t *testing.T) {
	const (
		unavailable = "Object Storage is temporarily unavailable. The bucket will be ready again once it recovers."
		failed      = "There's a problem with this bucket. Contact support if it continues."
		updating    = "The latest change to the bucket is being applied."
	)
	// The bucket's generation is 2.
	provider := func(status metav1.ConditionStatus, generation int64, reason string) *metav1.Condition {
		return &metav1.Condition{
			Type: "ProviderReady", Status: status, ObservedGeneration: generation,
			Reason: reason, Message: "Acme account 123 said so.",
		}
	}

	tests := []struct {
		name          string
		provider      *metav1.Condition
		storeNotReady bool
		deleting      bool
		prefix        bool
		reason        string
		message       string
	}{
		{name: "everything is ready", provider: provider("True", 2, "Ready"), reason: "Ready", message: "The bucket is ready."},
		{name: "ready with a reason of the provider's own", provider: provider("True", 2, "AcmeCreated"), reason: "Ready", message: "The bucket is ready."},

		{name: "deleting while everything is ready", provider: provider("True", 2, "Ready"), deleting: true, reason: "Deleting", message: "The bucket is being deleted."},
		{name: "deleting while nothing is ready", storeNotReady: true, deleting: true, reason: "Deleting", message: "The bucket is being deleted."},

		{name: "store isn't ready and the provider hasn't reported", storeNotReady: true, reason: "SettingUp", message: "Object Storage is being set up for this project."},
		{name: "store isn't ready and the provider was", provider: provider("True", 2, "Ready"), storeNotReady: true, reason: "ProviderUnavailable", message: unavailable},
		{name: "store isn't ready and the name is taken", provider: provider("False", 2, "NameTaken"), storeNotReady: true, reason: "ProviderUnavailable", message: unavailable},

		{name: "provider hasn't reported", reason: "Pending", message: "The bucket is being created."},
		{name: "change to a working bucket", provider: provider("True", 1, "Ready"), reason: "Updating", message: updating + " The bucket can still be used."},
		{name: "change to a bucket that never worked", provider: provider("False", 1, "NameTaken"), reason: "Updating", message: updating},

		{name: "exact name is taken", provider: provider("False", 2, "NameTaken"), reason: "NameTaken", message: "Bucket name `audit-exports` is already taken. Choose a different name."},
		{name: "no name for the prefix", provider: provider("False", 2, "NameTaken"), prefix: true, reason: "NameTaken", message: "No free name was found for the prefix `audit-`. Choose a different prefix."},
		{name: "region isn't offered", provider: provider("False", 2, "UnsupportedRegion"), reason: "UnsupportedRegion", message: "Region `mars-1` isn't available. Choose a different region."},
		{name: "provider is unavailable", provider: provider("False", 2, "ProviderUnavailable"), reason: "ProviderUnavailable", message: unavailable},
		{name: "provider doesn't know", provider: provider("Unknown", 2, "ProviderUnavailable"), reason: "ProviderUnavailable", message: unavailable},
		{name: "unknown reason", provider: provider("False", 2, "AcmeQuotaExceeded"), reason: "Failed", message: failed},
		{name: "reason that says it's ready", provider: provider("False", 2, "Ready"), reason: "Failed", message: failed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bucket := &objectstoragev1alpha1.Bucket{ObjectMeta: metav1.ObjectMeta{Generation: 2}}
			bucket.Spec.Region = "mars-1"
			if tt.prefix {
				bucket.Spec.BucketNamePrefix = "audit-"
			} else {
				bucket.Spec.BucketName = "audit-exports"
			}
			if tt.provider != nil {
				bucket.Status.Conditions = []metav1.Condition{*tt.provider}
			}
			if tt.deleting {
				now := metav1.Now()
				bucket.DeletionTimestamp = &now
			}

			got := bucketReady(bucket, !tt.storeNotReady)
			if got.Type != "Ready" || got.Reason != tt.reason || got.Message != tt.message {
				t.Errorf("condition = %+v, want reason %s, message %q", got, tt.reason, tt.message)
			}
			if (got.Status == metav1.ConditionTrue) != (tt.reason == "Ready") {
				t.Errorf("status = %s for reason %s", got.Status, got.Reason)
			}
			if got.ObservedGeneration != 2 {
				t.Errorf("observedGeneration = %d, want 2", got.ObservedGeneration)
			}
			if strings.Contains(got.Reason+got.Message, "Acme") {
				t.Errorf("condition reveals the provider: %+v", got)
			}
		})
	}
}

// Bucket shares readyCondition, and compares with the ObjectStore's Ready.
func TestBucketConstantsMatchTheObjectStore(t *testing.T) {
	if objectstoragev1alpha1.BucketReady != objectstoragev1alpha1.ObjectStoreReady ||
		objectstoragev1alpha1.BucketProviderReady != objectstoragev1alpha1.ObjectStoreProviderReady {
		t.Error("Bucket and ObjectStore have different condition types")
	}
}

func TestObjectStoreReadyChanged(t *testing.T) {
	store := func(status metav1.ConditionStatus, reason string) *objectstoragev1alpha1.ObjectStore {
		s := &objectstoragev1alpha1.ObjectStore{}
		if status != "" {
			s.Status.Conditions = []metav1.Condition{{Type: "Ready", Status: status, Reason: reason}}
		}
		return s
	}
	tests := []struct {
		name          string
		before, after *objectstoragev1alpha1.ObjectStore
		want          bool
	}{
		{"becomes ready", store("False", "Pending"), store("True", "Ready"), true},
		{"stops being ready", store("True", "Ready"), store("False", "Failing"), true},
		{"gets its first condition", store("", ""), store("False", "Pending"), false},
		{"changes the reason", store("False", "Pending"), store("False", "Failing"), false},
		{"stays ready", store("True", "Ready"), store("True", "Ready"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := objectStoreReadyChanged().Update(event.UpdateEvent{ObjectOld: tt.before, ObjectNew: tt.after}); got != tt.want {
				t.Errorf("reconciles buckets = %t, want %t", got, tt.want)
			}
		})
	}
}
