// SPDX-License-Identifier: AGPL-3.0-only

package objectstorage

import (
	"context"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"

	objectstoragev1alpha1 "go.datum.net/object-storage/api/objectstorage/v1alpha1"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var bucketKey = client.ObjectKey{Namespace: "default", Name: "audit-exports"}

func createBucket() *objectstoragev1alpha1.Bucket {
	GinkgoHelper()
	bucket := &objectstoragev1alpha1.Bucket{ObjectMeta: metav1.ObjectMeta{Namespace: bucketKey.Namespace, Name: bucketKey.Name}}
	bucket.Spec.BucketName = "audit-exports"
	bucket.Spec.Region = "us-east-1"
	Expect(k8sClient.Create(ctx, bucket)).To(Succeed())
	DeferCleanup(func() {
		Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, bucket))).To(Succeed())
		Eventually(func() error {
			return patchBucket(`{"metadata":{"finalizers":null}}`)
		}).Should(Satisfy(apierrors.IsNotFound))
	})
	return bucket.DeepCopy()
}

func getBucket(g Gomega) *objectstoragev1alpha1.Bucket {
	GinkgoHelper()
	var bucket objectstoragev1alpha1.Bucket
	g.Expect(k8sClient.Get(ctx, bucketKey, &bucket)).To(Succeed())
	return &bucket
}

func patchBucket(patch string) error {
	bucket := &objectstoragev1alpha1.Bucket{ObjectMeta: metav1.ObjectMeta{Namespace: bucketKey.Namespace, Name: bucketKey.Name}}
	return k8sClient.Patch(ctx, bucket, client.RawPatch("application/merge-patch+json", []byte(patch)))
}

// reportBucket writes what a provider controller would, for the current
// generation.
func reportBucket(status metav1.ConditionStatus, reason string) {
	GinkgoHelper()
	obj := &unstructured.Unstructured{Object: map[string]any{"status": map[string]any{
		"bucketName": "audit-exports",
		"endpoint":   "https://s3.example.com",
		"conditions": []any{map[string]any{
			"type": "ProviderReady", "status": string(status), "observedGeneration": getBucket(Default).Generation,
			"reason": reason, "message": "Said by the provider.",
			"lastTransitionTime": time.Now().UTC().Format(time.RFC3339),
		}},
	}}}
	obj.SetGroupVersionKind(objectstoragev1alpha1.GroupVersion.WithKind("Bucket"))
	obj.SetNamespace(bucketKey.Namespace)
	obj.SetName(bucketKey.Name)
	Expect(k8sClient.Status().Apply(ctx, client.ApplyConfigurationFromUnstructured(obj),
		client.FieldOwner(providerFieldManager))).To(Succeed())
}

func expectBucketReady(reason string) {
	GinkgoHelper()
	Eventually(func(g Gomega) {
		bucket := getBucket(g)
		ready := apimeta.FindStatusCondition(bucket.Status.Conditions, "Ready")
		g.Expect(ready).NotTo(BeNil())
		g.Expect(ready.Reason).To(Equal(reason))
		g.Expect(ready.Status == metav1.ConditionTrue).To(Equal(reason == "Ready"))
		g.Expect(ready.ObservedGeneration).To(Equal(bucket.Generation))
		g.Expect(bucket.Status.ObservedGeneration).To(Equal(bucket.Generation))
	}, 10*time.Second, 50*time.Millisecond).Should(Succeed())
}

// staleBucketClient always reads the same old Bucket, like a cache that hasn't
// caught up.
type staleBucketClient struct {
	client.Client
	bucket *objectstoragev1alpha1.Bucket
}

func (c staleBucketClient) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	if bucket, ok := obj.(*objectstoragev1alpha1.Bucket); ok {
		c.bucket.DeepCopyInto(bucket)
		return nil
	}
	return c.Client.Get(ctx, key, obj, opts...)
}

var _ = Describe("Bucket controller", func() {
	It("follows the provider from setup to deletion", func() {
		created := createBucket()
		expectBucketReady("SettingUp")

		createStore()
		applyStoreProviderReady(metav1.ConditionTrue)
		expectBucketReady("Pending")

		reportBucket(metav1.ConditionTrue, "Created")
		expectBucketReady("Ready")

		bucket := getBucket(Default)
		Expect(bucket.Spec).To(Equal(created.Spec))
		Expect(bucket.Finalizers).To(BeEmpty())
		Expect(bucket.Status.BucketName).To(Equal("audit-exports"))
		Expect(bucket.Status.Endpoint).To(Equal("https://s3.example.com"))
		Expect(bucket.Status.Conditions).To(HaveLen(2))
		provider := apimeta.FindStatusCondition(bucket.Status.Conditions, "ProviderReady")
		Expect(provider.Reason).To(Equal("Created"))
		Expect(provider.Message).To(Equal("Said by the provider."))

		Expect(patchBucket(`{"spec":{"tags":{"team":"data"}}}`)).To(Succeed())
		expectBucketReady("Updating")
		reportBucket(metav1.ConditionTrue, "Created")
		expectBucketReady("Ready")

		reportBucket(metav1.ConditionFalse, "NameTaken")
		expectBucketReady("NameTaken")
		reportBucket(metav1.ConditionTrue, "Created")
		expectBucketReady("Ready")

		Expect(patchBucket(`{"metadata":{"finalizers":["` + testFinalizer + `"]}}`)).To(Succeed())
		Expect(k8sClient.Delete(ctx, bucket)).To(Succeed())
		expectBucketReady("Deleting")
		Expect(getBucket(Default).Finalizers).To(Equal([]string{testFinalizer}))
	})

	It("follows the ObjectStore without a change to the bucket", func() {
		store := createStore()
		applyStoreProviderReady(metav1.ConditionTrue)
		expectStoreReady(metav1.ConditionTrue, "Ready")
		createBucket()
		reportBucket(metav1.ConditionTrue, "Created")
		expectBucketReady("Ready")

		applyStoreProviderReady(metav1.ConditionFalse)
		expectBucketReady("ProviderUnavailable")
		applyStoreProviderReady(metav1.ConditionTrue)
		expectBucketReady("Ready")

		Expect(k8sClient.Delete(ctx, store)).To(Succeed())
		expectBucketReady("ProviderUnavailable")
	})

	It("doesn't overwrite a provider report it hasn't read", func() {
		stale := createBucket()
		reportBucket(metav1.ConditionTrue, "Created")
		expectBucketReady("ProviderUnavailable")

		_, err := reconcileBucket(ctx, staleBucketClient{Client: k8sClient, bucket: stale}, bucketKey)
		Expect(apierrors.IsConflict(err)).To(BeTrue(), "got %v", err)
		Expect(getBucket(Default).Status.BucketName).To(Equal("audit-exports"))
	})

	It("stops writing once the status is settled", func() {
		createBucket()
		reportBucket(metav1.ConditionTrue, "Created")
		expectBucketReady("ProviderUnavailable")

		settled := getBucket(Default).ResourceVersion
		Consistently(func() string { return getBucket(Default).ResourceVersion }, 2*time.Second, 100*time.Millisecond).
			Should(Equal(settled))
	})
})
