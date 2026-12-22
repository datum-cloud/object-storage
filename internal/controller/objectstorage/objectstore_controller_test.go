// SPDX-License-Identifier: AGPL-3.0-only

package objectstorage

import (
	"context"
	"encoding/json"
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

const testFinalizer = "example.objectstorage.datumapis.com/cleanup"

var storeKey = client.ObjectKey{Name: "default"}

// storeFromJSON builds an ObjectStore from a raw spec, so tests can leave
// fields out.
func storeFromJSON(name, spec string) *unstructured.Unstructured {
	obj := &unstructured.Unstructured{Object: map[string]any{}}
	if spec != "" {
		var parsed map[string]any
		Expect(json.Unmarshal([]byte(spec), &parsed)).To(Succeed())
		obj.Object["spec"] = parsed
	}
	obj.SetGroupVersionKind(objectstoragev1alpha1.GroupVersion.WithKind("ObjectStore"))
	obj.SetName(name)
	return obj
}

// createStore creates the only ObjectStore the cluster can have, and waits for
// it to be gone after the test.
func createStore() *objectstoragev1alpha1.ObjectStore {
	GinkgoHelper()
	store := &objectstoragev1alpha1.ObjectStore{ObjectMeta: metav1.ObjectMeta{Name: "default"}}
	store.Spec.ObjectStorageClassRef.Name = "a"
	Expect(k8sClient.Create(ctx, store)).To(Succeed())
	DeferCleanup(func() {
		Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, store))).To(Succeed())
		Eventually(func() error {
			return patchStore(`{"metadata":{"finalizers":null}}`)
		}).Should(Satisfy(apierrors.IsNotFound))
	})
	return store.DeepCopy()
}

func getStore(g Gomega) *objectstoragev1alpha1.ObjectStore {
	GinkgoHelper()
	var store objectstoragev1alpha1.ObjectStore
	g.Expect(k8sClient.Get(ctx, storeKey, &store)).To(Succeed())
	return &store
}

func patchStore(patch string) error {
	store := &objectstoragev1alpha1.ObjectStore{ObjectMeta: metav1.ObjectMeta{Name: "default"}}
	return k8sClient.Patch(ctx, store, client.RawPatch("application/merge-patch+json", []byte(patch)))
}

func applyStoreProviderReady(status metav1.ConditionStatus) {
	GinkgoHelper()
	obj := storeFromJSON("default", "")
	obj.Object["status"] = map[string]any{"conditions": []any{map[string]any{
		"type": "ProviderReady", "status": string(status), "observedGeneration": int64(1),
		"reason": "FromProvider", "message": "Said by the provider.",
		"lastTransitionTime": time.Now().UTC().Format(time.RFC3339),
	}}}
	Expect(k8sClient.Status().Apply(ctx, client.ApplyConfigurationFromUnstructured(obj),
		client.FieldOwner(providerFieldManager))).To(Succeed())
}

func expectStoreReady(status metav1.ConditionStatus, reason string) {
	GinkgoHelper()
	Eventually(func(g Gomega) {
		store := getStore(g)
		ready := apimeta.FindStatusCondition(store.Status.Conditions, "Ready")
		g.Expect(ready).NotTo(BeNil())
		g.Expect(ready.Status).To(Equal(status))
		g.Expect(ready.Reason).To(Equal(reason))
		g.Expect(ready.ObservedGeneration).To(Equal(store.Generation))
		g.Expect(store.Status.ObservedGeneration).To(Equal(store.Generation))
	}, 10*time.Second, 50*time.Millisecond).Should(Succeed())
}

// staleStoreClient always reads the same old copy, like a cache that hasn't
// caught up.
type staleStoreClient struct {
	client.Client
	store *objectstoragev1alpha1.ObjectStore
}

func (c staleStoreClient) Get(_ context.Context, _ client.ObjectKey, obj client.Object, _ ...client.GetOption) error {
	c.store.DeepCopyInto(obj.(*objectstoragev1alpha1.ObjectStore))
	return nil
}

var _ = Describe("ObjectStore schema", func() {
	DescribeTable("rejects an invalid object store",
		func(name, spec, message string) {
			err := k8sClient.Create(ctx, storeFromJSON(name, spec))
			Expect(apierrors.IsInvalid(err)).To(BeTrue(), "got %v", err)
			Expect(err.Error()).To(ContainSubstring(message))
		},
		Entry("another name", "other", `{"objectStorageClassRef":{"name":"a"}}`, "a project has one ObjectStore, and it must be named default"),
		Entry("no spec", "default", ``, "spec: Required"),
		Entry("no class", "default", `{}`, "spec.objectStorageClassRef: Required"),
		Entry("no class name", "default", `{"objectStorageClassRef":{}}`, "spec.objectStorageClassRef.name: Required"),
		Entry("empty class name", "default", `{"objectStorageClassRef":{"name":""}}`, "spec.objectStorageClassRef.name"),
	)

	It("rejects another class and accepts metadata changes", func() {
		createStore()

		err := patchStore(`{"spec":{"objectStorageClassRef":{"name":"b"}}}`)
		Expect(apierrors.IsInvalid(err)).To(BeTrue(), "got %v", err)
		Expect(err.Error()).To(ContainSubstring("the class can't be changed after the ObjectStore is created"))

		Expect(patchStore(`{"metadata":{"labels":{"a":"b"},"finalizers":["` + testFinalizer + `"]}}`)).To(Succeed())
	})
})

var _ = Describe("ObjectStore controller", func() {
	It("follows ProviderReady without taking it over", func() {
		created := createStore()
		expectStoreReady(metav1.ConditionFalse, "Pending")

		applyStoreProviderReady(metav1.ConditionTrue)
		expectStoreReady(metav1.ConditionTrue, "Ready")

		applyStoreProviderReady(metav1.ConditionFalse)
		expectStoreReady(metav1.ConditionFalse, "FromProvider")

		store := getStore(Default)
		Expect(store.Status.Conditions).To(HaveLen(2))
		Expect(apimeta.FindStatusCondition(store.Status.Conditions, "ProviderReady").Message).To(Equal("Said by the provider."))
		Expect(apimeta.FindStatusCondition(store.Status.Conditions, "Ready").Message).To(Equal("Said by the provider."))
		Expect(store.Spec).To(Equal(created.Spec))
		Expect(store.Finalizers).To(BeEmpty())
	})

	It("isn't ready while the provider's finalizer holds the deletion", func() {
		store := createStore()
		Expect(patchStore(`{"metadata":{"finalizers":["` + testFinalizer + `"]}}`)).To(Succeed())
		applyStoreProviderReady(metav1.ConditionTrue)
		expectStoreReady(metav1.ConditionTrue, "Ready")

		Expect(k8sClient.Delete(ctx, store)).To(Succeed())
		expectStoreReady(metav1.ConditionFalse, "Deleting")
		Expect(getStore(Default).Finalizers).To(Equal([]string{testFinalizer}))

		Expect(patchStore(`{"metadata":{"finalizers":null}}`)).To(Succeed())
		Eventually(func() error { return k8sClient.Get(ctx, storeKey, &objectstoragev1alpha1.ObjectStore{}) }).
			Should(Satisfy(apierrors.IsNotFound))
	})

	It("doesn't overwrite a provider report it hasn't read", func() {
		stale := createStore()
		applyStoreProviderReady(metav1.ConditionTrue)
		expectStoreReady(metav1.ConditionTrue, "Ready")

		_, err := reconcileObjectStore(ctx, staleStoreClient{Client: k8sClient, store: stale}, storeKey)
		Expect(apierrors.IsConflict(err)).To(BeTrue(), "got %v", err)

		conditions := getStore(Default).Status.Conditions
		Expect(apimeta.IsStatusConditionTrue(conditions, "ProviderReady")).To(BeTrue())
		Expect(apimeta.IsStatusConditionTrue(conditions, "Ready")).To(BeTrue())
	})

	It("stops writing once the status is settled", func() {
		createStore()
		applyStoreProviderReady(metav1.ConditionTrue)
		expectStoreReady(metav1.ConditionTrue, "Ready")

		settled := getStore(Default).ResourceVersion
		Consistently(func() string { return getStore(Default).ResourceVersion }, 2*time.Second, 100*time.Millisecond).
			Should(Equal(settled))
	})
})
