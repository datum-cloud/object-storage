// SPDX-License-Identifier: AGPL-3.0-only

package v1alpha1

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	admissionv1 "k8s.io/api/admission/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	objectstoragev1alpha1 "go.datum.net/object-storage/api/objectstorage/v1alpha1"
)

func newStore(class string) *objectstoragev1alpha1.ObjectStore {
	store := &objectstoragev1alpha1.ObjectStore{ObjectMeta: metav1.ObjectMeta{Name: "default"}}
	store.Spec.ObjectStorageClassRef.Name = class
	return store
}

// newStoreWebhook returns a webhook that sees the given classes, and a counter
// of its reads. Every read fails with readErr when it is set.
func newStoreWebhook(t *testing.T, readErr error, classes ...client.Object) (*objectStoreWebhook, *int) {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := objectstoragev1alpha1.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme() error = %v", err)
	}
	reads := 0
	reader := fake.NewClientBuilder().WithScheme(scheme).WithObjects(classes...).
		WithInterceptorFuncs(interceptor.Funcs{
			Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				reads++
				if readErr != nil {
					return readErr
				}
				return c.Get(ctx, key, obj, opts...)
			},
			List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				reads++
				if readErr != nil {
					return readErr
				}
				return c.List(ctx, list, opts...)
			},
		}).Build()
	return &objectStoreWebhook{reader: reader}, &reads
}

// request returns a context with the admission request that Default reads.
func request(t *testing.T, old *objectstoragev1alpha1.ObjectStore) context.Context {
	t.Helper()
	req := admission.Request{AdmissionRequest: admissionv1.AdmissionRequest{Operation: admissionv1.Create}}
	if old != nil {
		raw, err := json.Marshal(old)
		if err != nil {
			t.Fatal(err)
		}
		req.Operation = admissionv1.Update
		req.OldObject = runtime.RawExtension{Raw: raw}
	}
	return admission.NewContextWithRequest(context.Background(), req)
}

func TestObjectStoreDefault(t *testing.T) {
	tests := []struct {
		name  string
		store *objectstoragev1alpha1.ObjectStore
		old   *objectstoragev1alpha1.ObjectStore
		want  string
		reads int
	}{
		{name: "create without a class", store: newStore(""), want: "a", reads: 1},
		{name: "create with a class", store: newStore("b"), want: "b"},
		{name: "update without a class", store: newStore(""), old: newStore("b"), want: "b"},
		{name: "update with the same class", store: newStore("b"), old: newStore("b"), want: "b"},
		{name: "update with another class is left for the schema to reject", store: newStore("a"), old: newStore("b"), want: "a"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			webhook, reads := newStoreWebhook(t, nil, newClass("a", true), newClass("b", false))
			if err := webhook.Default(request(t, tt.old), tt.store); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got := tt.store.Spec.ObjectStorageClassRef.Name; got != tt.want {
				t.Errorf("class = %q, want %q", got, tt.want)
			}
			if *reads != tt.reads {
				t.Errorf("read classes %d times, want %d", *reads, tt.reads)
			}
		})
	}
}

func TestObjectStoreRejections(t *testing.T) {
	webhook, _ := newStoreWebhook(t, nil, newClass("a", false))
	if err := webhook.Default(request(t, nil), newStore("")); !apierrors.IsInvalid(err) {
		t.Errorf("no default class: expected an Invalid API error, got %v", err)
	}
	if _, err := webhook.ValidateCreate(context.Background(), newStore("missing")); !apierrors.IsInvalid(err) {
		t.Errorf("missing class: expected an Invalid API error, got %v", err)
	}
	if _, err := webhook.ValidateCreate(context.Background(), newStore("a")); err != nil {
		t.Errorf("existing class: unexpected error: %v", err)
	}
}

func TestObjectStoreFailsClosed(t *testing.T) {
	webhook, _ := newStoreWebhook(t, errors.New("connection refused"))
	if err := webhook.Default(request(t, nil), newStore("")); !apierrors.IsInternalError(err) {
		t.Errorf("default: expected an InternalError, got %v", err)
	}
	if _, err := webhook.ValidateCreate(context.Background(), newStore("a")); !apierrors.IsInternalError(err) {
		t.Errorf("create: expected an InternalError, got %v", err)
	}
}
