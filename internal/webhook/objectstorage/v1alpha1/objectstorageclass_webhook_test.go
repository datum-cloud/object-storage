// SPDX-License-Identifier: AGPL-3.0-only

package v1alpha1

import (
	"context"
	"errors"
	"strings"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	objectstoragev1alpha1 "go.datum.net/object-storage/api/objectstorage/v1alpha1"
)

func newClass(name string, isDefault bool) *objectstoragev1alpha1.ObjectStorageClass {
	return &objectstoragev1alpha1.ObjectStorageClass{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec: objectstoragev1alpha1.ObjectStorageClassSpec{
			Provider: "example",
			ParametersRef: objectstoragev1alpha1.ObjectStorageClassParametersRef{
				Group: "example.objectstorage.datumapis.com",
				Kind:  "ProviderConfig",
				Name:  name,
			},
			Default: isDefault,
		},
	}
}

// classUsage is a ClassUsage with a fixed answer.
type classUsage struct {
	user string
	err  error
}

func (u classUsage) FindUser(context.Context, string) (string, error) { return u.user, u.err }

// newWebhook returns a webhook that sees the given classes, and a counter of
// its list calls. Every list fails with listErr when it is set.
func newWebhook(t *testing.T, listErr error, existing ...client.Object) (*objectStorageClassWebhook, *int) {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := objectstoragev1alpha1.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme() error = %v", err)
	}
	lists := 0
	reader := fake.NewClientBuilder().WithScheme(scheme).WithObjects(existing...).
		WithInterceptorFuncs(interceptor.Funcs{
			List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				lists++
				if listErr != nil {
					return listErr
				}
				return c.List(ctx, list, opts...)
			},
		}).Build()
	return &objectStorageClassWebhook{reader: reader, usage: classUsage{}}, &lists
}

func TestObjectStorageClassRejectsSecondDefault(t *testing.T) {
	webhook, _ := newWebhook(t, nil, newClass("a", true), newClass("b", false))

	_, createErr := webhook.ValidateCreate(context.Background(), newClass("c", true))
	_, updateErr := webhook.ValidateUpdate(context.Background(), newClass("b", false), newClass("b", true))

	for name, err := range map[string]error{"create": createErr, "update": updateErr} {
		if !apierrors.IsInvalid(err) {
			t.Errorf("%s: expected an Invalid API error, got %v", name, err)
			continue
		}
		if !strings.Contains(err.Error(), `ObjectStorageClass "a" is already the default`) {
			t.Errorf("%s: error doesn't name the current default: %v", name, err)
		}
	}
}

func TestObjectStorageClassRejectsDuplicateReference(t *testing.T) {
	webhook, _ := newWebhook(t, nil, newClass("a", false))
	duplicate := newClass("b", false)
	duplicate.Spec.ParametersRef.Name = "a"

	_, err := webhook.ValidateCreate(context.Background(), duplicate)
	if !apierrors.IsInvalid(err) || !strings.Contains(err.Error(), `ObjectStorageClass "a" already uses this configuration`) {
		t.Fatalf("expected an Invalid API error naming class a, got %v", err)
	}
}

func TestObjectStorageClassFailsClosed(t *testing.T) {
	webhook, _ := newWebhook(t, errors.New("connection refused"))

	_, createErr := webhook.ValidateCreate(context.Background(), newClass("b", false))
	_, updateErr := webhook.ValidateUpdate(context.Background(), newClass("b", false), newClass("b", true))

	for name, err := range map[string]error{"create": createErr, "update": updateErr} {
		if !apierrors.IsInternalError(err) {
			t.Errorf("%s: expected an InternalError, got %v", name, err)
		}
	}
}

func TestObjectStorageClassListsOnlyWhenNeeded(t *testing.T) {
	tests := []struct {
		name  string
		call  func(*objectStorageClassWebhook) error
		lists int
	}{
		{name: "create", lists: 1, call: func(w *objectStorageClassWebhook) error {
			_, err := w.ValidateCreate(context.Background(), newClass("b", false))
			return err
		}},
		{name: "becomes the default", lists: 1, call: func(w *objectStorageClassWebhook) error {
			_, err := w.ValidateUpdate(context.Background(), newClass("b", false), newClass("b", true))
			return err
		}},
		{name: "stays the default", call: func(w *objectStorageClassWebhook) error {
			_, err := w.ValidateUpdate(context.Background(), newClass("b", true), newClass("b", true))
			return err
		}},
		{name: "stops being the default", call: func(w *objectStorageClassWebhook) error {
			_, err := w.ValidateUpdate(context.Background(), newClass("b", true), newClass("b", false))
			return err
		}},
		{name: "delete", call: func(w *objectStorageClassWebhook) error {
			_, err := w.ValidateDelete(context.Background(), newClass("b", true))
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			webhook, lists := newWebhook(t, nil)
			if err := tt.call(webhook); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if *lists != tt.lists {
				t.Fatalf("listed classes %d times, want %d", *lists, tt.lists)
			}
		})
	}
}

func TestObjectStorageClassDelete(t *testing.T) {
	tests := []struct {
		name    string
		usage   classUsage
		is      func(error) bool
		message string
	}{
		{name: "not used"},
		{
			name: "used", usage: classUsage{user: `project "a"`}, is: apierrors.IsInvalid,
			message: `ObjectStorageClass "b" is used by project "a"; a class can't be deleted while a project uses it`,
		},
		{
			name: "can't be sure", usage: classUsage{err: errors.New(`1 of 2 projects couldn't be read, such as "a"`)}, is: apierrors.IsInternalError,
			message: `can't confirm that no project uses ObjectStorageClass "b": 1 of 2 projects couldn't be read, such as "a"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			webhook, _ := newWebhook(t, nil)
			webhook.usage = tt.usage
			// The default class follows the same rule as any other.
			for _, isDefault := range []bool{false, true} {
				_, err := webhook.ValidateDelete(context.Background(), newClass("b", isDefault))
				if tt.is == nil {
					if err != nil {
						t.Errorf("default %t: unexpected error: %v", isDefault, err)
					}
					continue
				}
				if !tt.is(err) || !strings.Contains(err.Error(), tt.message) {
					t.Errorf("default %t: error = %v, want one with %q", isDefault, err, tt.message)
				}
			}
		})
	}
}
