// SPDX-License-Identifier: AGPL-3.0-only

package objectstorage

import (
	"fmt"

	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	objectstoragev1alpha1 "go.datum.net/object-storage/api/objectstorage/v1alpha1"
)

// bucketReady computes the Ready condition of a Bucket. The first reason that
// applies wins.
//
// Customers read this condition, so every message is written here. It must not
// contain anything the provider or the ObjectStore says, not even a reason,
// because that could reveal the provider.
func bucketReady(bucket *objectstoragev1alpha1.Bucket, storeReady bool) metav1.Condition {
	conditions := bucket.Status.Conditions
	notReady := func(reason, message string) metav1.Condition {
		return readyCondition(conditions, bucket.Generation, metav1.ConditionFalse, reason, message)
	}
	provider := apimeta.FindStatusCondition(conditions, objectstoragev1alpha1.BucketProviderReady)

	switch {
	case !bucket.DeletionTimestamp.IsZero():
		return notReady(objectstoragev1alpha1.BucketReasonDeleting, "The bucket is being deleted.")
	case !storeReady && provider == nil:
		return notReady(objectstoragev1alpha1.BucketReasonSettingUp, "Object Storage is being set up for this project.")
	case !storeReady:
		return notReady(objectstoragev1alpha1.BucketReasonProviderUnavailable, bucketUnavailableMessage)
	case provider == nil:
		return notReady(objectstoragev1alpha1.BucketReasonPending, "The bucket is being created.")
	case provider.ObservedGeneration != bucket.Generation:
		message := "The latest change to the bucket is being applied."
		if provider.Status == metav1.ConditionTrue {
			message += " The bucket can still be used."
		}
		return notReady(objectstoragev1alpha1.BucketReasonUpdating, message)
	case provider.Status != metav1.ConditionTrue:
		return notReady(bucketProblem(bucket, provider.Reason))
	}
	return readyCondition(conditions, bucket.Generation, metav1.ConditionTrue,
		objectstoragev1alpha1.BucketReasonReady, "The bucket is ready.")
}

const bucketUnavailableMessage = "Object Storage is temporarily unavailable. The bucket will be ready again once it recovers."

// bucketProblem turns the provider's reason into a reason and message that
// customers can see.
func bucketProblem(bucket *objectstoragev1alpha1.Bucket, providerReason string) (reason, message string) {
	switch providerReason {
	case objectstoragev1alpha1.BucketReasonNameTaken:
		if bucket.Spec.BucketName == "" {
			return providerReason, fmt.Sprintf("No free name was found for the prefix `%s`. Choose a different prefix.", bucket.Spec.BucketNamePrefix)
		}
		return providerReason, fmt.Sprintf("Bucket name `%s` is already taken. Choose a different name.", bucket.Spec.BucketName)
	case objectstoragev1alpha1.BucketReasonUnsupportedRegion:
		return providerReason, fmt.Sprintf("Region `%s` isn't available. Choose a different region.", bucket.Spec.Region)
	case objectstoragev1alpha1.BucketReasonProviderUnavailable:
		return providerReason, bucketUnavailableMessage
	default:
		return objectstoragev1alpha1.BucketReasonFailed, "There's a problem with this bucket. Contact support if it continues."
	}
}
