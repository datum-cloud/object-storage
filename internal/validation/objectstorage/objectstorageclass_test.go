// SPDX-License-Identifier: AGPL-3.0-only

package objectstorage

import (
	"slices"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation/field"

	objectstoragev1alpha1 "go.datum.net/object-storage/api/objectstorage/v1alpha1"
)

const (
	duplicateRefOfA = `spec.parametersRef: Forbidden: ObjectStorageClass "a" already uses this configuration; each class needs its own`
	defaultIsA      = `spec.default: Forbidden: ObjectStorageClass "a" is already the default; set its spec.default to false first`
)

func class(name string, isDefault bool, mutate ...func(*objectstoragev1alpha1.ObjectStorageClass)) objectstoragev1alpha1.ObjectStorageClass {
	c := objectstoragev1alpha1.ObjectStorageClass{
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
	for _, m := range mutate {
		m(&c)
	}
	return c
}

func withRef(group, kind, name string) func(*objectstoragev1alpha1.ObjectStorageClass) {
	return func(c *objectstoragev1alpha1.ObjectStorageClass) {
		c.Spec.ParametersRef = objectstoragev1alpha1.ObjectStorageClassParametersRef{Group: group, Kind: kind, Name: name}
	}
}

func withProvider(provider string) func(*objectstoragev1alpha1.ObjectStorageClass) {
	return func(c *objectstoragev1alpha1.ObjectStorageClass) { c.Spec.Provider = provider }
}

func assertErrors(t *testing.T, got field.ErrorList, want []string) {
	t.Helper()
	var messages []string
	for _, err := range got {
		messages = append(messages, err.Error())
	}
	if !slices.Equal(messages, want) {
		t.Fatalf("errors = %q, want %q", messages, want)
	}
}

func TestValidateObjectStorageClassCreate(t *testing.T) {
	type classes = []objectstoragev1alpha1.ObjectStorageClass
	const group, kind = "example.objectstorage.datumapis.com", "ProviderConfig"

	tests := []struct {
		name     string
		class    objectstoragev1alpha1.ObjectStorageClass
		existing classes
		want     []string
	}{
		{name: "first class", class: class("b", false)},
		{name: "first default", class: class("b", true), existing: classes{class("a", false)}},
		{name: "not default beside a default", class: class("b", false), existing: classes{class("a", true)}},
		{name: "second default", class: class("b", true), existing: classes{class("a", true)}, want: []string{defaultIsA}},
		{name: "same reference", class: class("b", false, withRef(group, kind, "a")), existing: classes{class("a", false)}, want: []string{duplicateRefOfA}},
		{
			name:     "same reference under another provider",
			class:    class("b", false, withRef(group, kind, "a"), withProvider("other")),
			existing: classes{class("a", false)},
			want:     []string{duplicateRefOfA},
		},
		{name: "reference differs in group", class: class("b", false, withRef("other.example.com", kind, "a")), existing: classes{class("a", false)}},
		{name: "reference differs in kind", class: class("b", false, withRef(group, "OtherConfig", "a")), existing: classes{class("a", false)}},
		{name: "reference differs in name", class: class("b", false, withRef(group, kind, "b")), existing: classes{class("a", false)}},
		{
			name:     "both rules broken",
			class:    class("b", true, withRef(group, kind, "a")),
			existing: classes{class("a", true)},
			want:     []string{duplicateRefOfA, defaultIsA},
		},
		{name: "existing class of the same name is not a conflict", class: class("a", true), existing: classes{class("a", true)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertErrors(t, ValidateObjectStorageClassCreate(&tt.class, tt.existing), tt.want)
		})
	}
}

func TestValidateObjectStorageClassUpdate(t *testing.T) {
	type classes = []objectstoragev1alpha1.ObjectStorageClass

	tests := []struct {
		name       string
		oldDefault bool
		newDefault bool
		existing   classes
		want       []string
	}{
		{name: "becomes the only default", newDefault: true, existing: classes{class("a", false), class("b", false)}},
		{name: "becomes a second default", newDefault: true, existing: classes{class("a", true), class("b", false)}, want: []string{defaultIsA}},
		{name: "own stored copy is not a conflict", newDefault: true, existing: classes{class("b", true)}},
		{name: "stops being the default", oldDefault: true, existing: classes{class("b", true)}},
		{name: "stops being one of two defaults", oldDefault: true, existing: classes{class("a", true), class("b", true)}},
		{name: "stays one of two defaults", oldDefault: true, newDefault: true, existing: classes{class("a", true), class("b", true)}},
		{name: "stays not default", existing: classes{class("a", true), class("b", false)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			oldClass, newClass := class("b", tt.oldDefault), class("b", tt.newDefault)
			assertErrors(t, ValidateObjectStorageClassUpdate(&oldClass, &newClass, tt.existing), tt.want)
		})
	}
}
