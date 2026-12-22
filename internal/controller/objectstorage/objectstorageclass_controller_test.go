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
	"k8s.io/apimachinery/pkg/watch"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	objectstoragev1alpha1 "go.datum.net/object-storage/api/objectstorage/v1alpha1"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

const providerFieldManager = "example-provider"

// classFromJSON builds a class from a raw spec, so tests can leave fields out.
func classFromJSON(name, spec string) *unstructured.Unstructured {
	obj := &unstructured.Unstructured{Object: map[string]any{}}
	if spec != "" {
		var parsed map[string]any
		Expect(json.Unmarshal([]byte(spec), &parsed)).To(Succeed())
		obj.Object["spec"] = parsed
	}
	obj.SetGroupVersionKind(objectstoragev1alpha1.GroupVersion.WithKind("ObjectStorageClass"))
	obj.SetName(name)
	return obj
}

func createClass(name string) *objectstoragev1alpha1.ObjectStorageClass {
	class := &objectstoragev1alpha1.ObjectStorageClass{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec: objectstoragev1alpha1.ObjectStorageClassSpec{
			Provider: "example",
			ParametersRef: objectstoragev1alpha1.ObjectStorageClassParametersRef{
				Group: "example.objectstorage.datumapis.com", Kind: "ProviderConfig", Name: name,
			},
		},
	}
	Expect(k8sClient.Create(ctx, class)).To(Succeed())
	DeferCleanup(func() {
		Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, class))).To(Succeed())
	})
	return class
}

func getClass(name string) *objectstoragev1alpha1.ObjectStorageClass {
	var class objectstoragev1alpha1.ObjectStorageClass
	Expect(k8sClient.Get(ctx, client.ObjectKey{Name: name}, &class)).To(Succeed())
	return &class
}

// applyProviderReady writes ProviderReady the way a provider controller does.
func applyProviderReady(name string, status metav1.ConditionStatus, generation int64) {
	obj := classFromJSON(name, "")
	obj.Object["status"] = map[string]any{"conditions": []any{map[string]any{
		"type": "ProviderReady", "status": string(status), "observedGeneration": generation,
		"reason": "FromProvider", "message": "Said by the provider.",
		"lastTransitionTime": time.Now().UTC().Format(time.RFC3339),
	}}}
	Expect(k8sClient.Status().Apply(ctx, client.ApplyConfigurationFromUnstructured(obj),
		client.FieldOwner(providerFieldManager))).To(Succeed())
}

// staleClient always reads the same old copy of a class, like a cache that
// hasn't caught up.
type staleClient struct {
	client.Client
	class *objectstoragev1alpha1.ObjectStorageClass
}

func (c staleClient) Get(_ context.Context, _ client.ObjectKey, obj client.Object, _ ...client.GetOption) error {
	c.class.DeepCopyInto(obj.(*objectstoragev1alpha1.ObjectStorageClass))
	return nil
}

func expectReady(name string, status metav1.ConditionStatus, reason string, generation int64) {
	GinkgoHelper()
	Eventually(func(g Gomega) {
		class := getClass(name)
		ready := apimeta.FindStatusCondition(class.Status.Conditions, "Ready")
		g.Expect(ready).NotTo(BeNil())
		g.Expect(ready.Status).To(Equal(status))
		g.Expect(ready.Reason).To(Equal(reason))
		g.Expect(ready.ObservedGeneration).To(Equal(generation))
		g.Expect(class.Status.ObservedGeneration).To(Equal(generation))
	}, 10*time.Second, 50*time.Millisecond).Should(Succeed())
}

var _ = Describe("ObjectStorageClass schema", func() {
	DescribeTable("rejects an incomplete class",
		func(spec, wantField string) {
			err := k8sClient.Create(ctx, classFromJSON("incomplete", spec))
			Expect(apierrors.IsInvalid(err)).To(BeTrue(), "got %v", err)
			Expect(err.Error()).To(ContainSubstring(wantField))
		},
		Entry("no spec", ``, "spec: Required"),
		Entry("no provider", `{"parametersRef":{"group":"g","kind":"k","name":"n"}}`, "spec.provider: Required"),
		Entry("empty provider", `{"provider":"","parametersRef":{"group":"g","kind":"k","name":"n"}}`, "spec.provider"),
		Entry("no parametersRef", `{"provider":"p"}`, "spec.parametersRef: Required"),
		Entry("no group", `{"provider":"p","parametersRef":{"kind":"k","name":"n"}}`, "spec.parametersRef.group: Required"),
		Entry("no kind", `{"provider":"p","parametersRef":{"group":"g","name":"n"}}`, "spec.parametersRef.kind: Required"),
		Entry("no name", `{"provider":"p","parametersRef":{"group":"g","kind":"k"}}`, "spec.parametersRef.name: Required"),
		Entry("empty group", `{"provider":"p","parametersRef":{"group":"","kind":"k","name":"n"}}`, "spec.parametersRef.group"),
		Entry("empty kind", `{"provider":"p","parametersRef":{"group":"g","kind":"","name":"n"}}`, "spec.parametersRef.kind"),
		Entry("empty name", `{"provider":"p","parametersRef":{"group":"g","kind":"k","name":""}}`, "spec.parametersRef.name"),
		Entry("default is text", `{"provider":"p","parametersRef":{"group":"g","kind":"k","name":"n"},"default":"yes"}`, "spec.default"),
	)

	It("stores an omitted default as false", func() {
		obj := classFromJSON("omitted-default", `{"provider":"p","parametersRef":{"group":"g","kind":"k","name":"n"}}`)
		Expect(k8sClient.Create(ctx, obj)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, obj)).To(Succeed()) })

		value, found, err := unstructured.NestedBool(obj.Object, "spec", "default")
		Expect(err).NotTo(HaveOccurred())
		Expect(found).To(BeTrue())
		Expect(value).To(BeFalse())
	})

	DescribeTable("rejects changes to immutable fields",
		func(patch, message string) {
			class := createClass("immutable")
			err := k8sClient.Patch(ctx, class, client.RawPatch("application/merge-patch+json", []byte(patch)))
			Expect(apierrors.IsInvalid(err)).To(BeTrue(), "got %v", err)
			Expect(err.Error()).To(ContainSubstring(message))
		},
		Entry("provider", `{"spec":{"provider":"other"}}`, "provider is immutable; create a new ObjectStorageClass instead"),
		Entry("group", `{"spec":{"parametersRef":{"group":"other"}}}`, "parametersRef is immutable; create a new ObjectStorageClass instead"),
		Entry("kind", `{"spec":{"parametersRef":{"kind":"Other"}}}`, "parametersRef is immutable; create a new ObjectStorageClass instead"),
		Entry("name", `{"spec":{"parametersRef":{"name":"other"}}}`, "parametersRef is immutable; create a new ObjectStorageClass instead"),
	)

	It("accepts a default change as a new generation, and metadata changes", func() {
		class := createClass("editable")
		Expect(class.Generation).To(Equal(int64(1)))
		Expect(k8sClient.Patch(ctx, class, client.RawPatch("application/merge-patch+json", []byte(`{"spec":{"default":true}}`)))).To(Succeed())
		Expect(class.Generation).To(Equal(int64(2)))
		Expect(k8sClient.Patch(ctx, class, client.RawPatch("application/merge-patch+json", []byte(`{"metadata":{"annotations":{"a":"b"}}}`)))).To(Succeed())
		Expect(class.Generation).To(Equal(int64(2)))
	})
})

var _ = Describe("ObjectStorageClass controller", func() {
	It("follows ProviderReady without taking it over", func() {
		class := createClass("follows-provider")
		expectReady(class.Name, metav1.ConditionFalse, "Pending", 1)

		applyProviderReady(class.Name, metav1.ConditionTrue, 1)
		expectReady(class.Name, metav1.ConditionTrue, "Ready", 1)

		applyProviderReady(class.Name, metav1.ConditionFalse, 1)
		expectReady(class.Name, metav1.ConditionFalse, "FromProvider", 1)

		stored := getClass(class.Name)
		Expect(stored.Status.Conditions).To(HaveLen(2))
		provider := apimeta.FindStatusCondition(stored.Status.Conditions, "ProviderReady")
		Expect(provider).NotTo(BeNil())
		Expect(provider.Message).To(Equal("Said by the provider."))
		Expect(stored.Spec).To(Equal(class.Spec))
	})

	It("stays ready through a default change that the provider hasn't seen", func() {
		class := createClass("default-change")
		applyProviderReady(class.Name, metav1.ConditionTrue, 1)
		expectReady(class.Name, metav1.ConditionTrue, "Ready", 1)

		By("recording every status the class goes through")
		watcher, err := k8sClient.Watch(ctx, &objectstoragev1alpha1.ObjectStorageClassList{},
			client.MatchingFields{"metadata.name": class.Name})
		Expect(err).NotTo(HaveOccurred())
		defer watcher.Stop()

		Expect(k8sClient.Patch(ctx, class, client.RawPatch("application/merge-patch+json", []byte(`{"spec":{"default":true}}`)))).To(Succeed())
		expectReady(class.Name, metav1.ConditionTrue, "Ready", 2)
		provider := apimeta.FindStatusCondition(getClass(class.Name).Status.Conditions, "ProviderReady")
		Expect(provider.ObservedGeneration).To(Equal(int64(1)))

		for seen := int64(0); seen < 2; {
			var event watch.Event
			Eventually(watcher.ResultChan()).Should(Receive(&event))
			ready := apimeta.FindStatusCondition(event.Object.(*objectstoragev1alpha1.ObjectStorageClass).Status.Conditions, "Ready")
			Expect(ready.Status).To(Equal(metav1.ConditionTrue))
			seen = ready.ObservedGeneration
		}
	})

	It("doesn't overwrite a provider report it hasn't read", func() {
		stale := createClass("stale-read")
		applyProviderReady(stale.Name, metav1.ConditionTrue, 1)
		expectReady(stale.Name, metav1.ConditionTrue, "Ready", 1)

		reconciler := &ObjectStorageClassReconciler{client: staleClient{Client: k8sClient, class: stale}}
		_, err := reconciler.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(stale)})
		Expect(apierrors.IsConflict(err)).To(BeTrue(), "got %v", err)

		conditions := getClass(stale.Name).Status.Conditions
		Expect(apimeta.IsStatusConditionTrue(conditions, "ProviderReady")).To(BeTrue())
		Expect(apimeta.IsStatusConditionTrue(conditions, "Ready")).To(BeTrue())
	})

	It("stops writing once the status is settled", func() {
		class := createClass("settled")
		applyProviderReady(class.Name, metav1.ConditionTrue, 1)
		expectReady(class.Name, metav1.ConditionTrue, "Ready", 1)

		settled := getClass(class.Name).ResourceVersion
		Consistently(func() string { return getClass(class.Name).ResourceVersion }, 2*time.Second, 100*time.Millisecond).
			Should(Equal(settled))
	})
})
