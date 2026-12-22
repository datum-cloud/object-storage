// SPDX-License-Identifier: AGPL-3.0-only

package objectstorage

import (
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	objectstoragev1alpha1 "go.datum.net/object-storage/api/objectstorage/v1alpha1"
)

const noDefault = `spec.objectStorageClassRef: Required value: Object Storage can't be set up right now, because there is no default storage class`

func deleting(c *objectstoragev1alpha1.ObjectStorageClass) {
	now := metav1.NewTime(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	c.DeletionTimestamp = &now
}

func notReady(c *objectstoragev1alpha1.ObjectStorageClass) {
	c.Status.Conditions = []metav1.Condition{{Type: "Ready", Status: metav1.ConditionFalse, Reason: "Pending"}}
}

func TestDefaultClassForObjectStore(t *testing.T) {
	type classes = []objectstoragev1alpha1.ObjectStorageClass

	tests := []struct {
		name    string
		classes classes
		want    string
		errs    []string
	}{
		{name: "one default", classes: classes{class("a", false), class("b", true)}, want: "b"},
		{name: "two defaults, first in the list", classes: classes{class("a", false), class("b", true), class("c", true)}, want: "b"},
		{name: "default that isn't ready", classes: classes{class("a", true, notReady)}, want: "a"},
		{name: "skips a default being deleted", classes: classes{class("a", true, deleting), class("b", true)}, want: "b"},
		{name: "only default is being deleted", classes: classes{class("a", true, deleting), class("b", false)}, errs: []string{noDefault}},
		{name: "no default", classes: classes{class("a", false)}, errs: []string{noDefault}},
		{name: "no classes", errs: []string{noDefault}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, errs := DefaultClassForObjectStore(tt.classes)
			if got != tt.want {
				t.Errorf("class = %q, want %q", got, tt.want)
			}
			assertErrors(t, errs, tt.errs)
		})
	}
}

// Customers see this message in their service entitlement.
func TestMissingDefaultMessageNamesNoClassOrProvider(t *testing.T) {
	c := class("secret-class", false, withProvider("secret-provider"), withRef("secret-group", "SecretKind", "secret-config"))
	_, errs := DefaultClassForObjectStore([]objectstoragev1alpha1.ObjectStorageClass{c})
	if len(errs) != 1 {
		t.Fatalf("got %d errors, want 1", len(errs))
	}
	if message := errs[0].Error(); strings.Contains(strings.ToLower(message), "secret") {
		t.Errorf("message gives away the class or its provider: %s", message)
	}
}

func TestValidateObjectStoreCreate(t *testing.T) {
	existing, beingDeleted := class("a", false), class("a", false, deleting)

	tests := []struct {
		name  string
		class *objectstoragev1alpha1.ObjectStorageClass
		want  []string
	}{
		{name: "class exists", class: &existing},
		{name: "class doesn't exist", want: []string{`spec.objectStorageClassRef.name: Invalid value: "a": ObjectStorageClass "a" doesn't exist`}},
		{name: "class is being deleted", class: &beingDeleted, want: []string{`spec.objectStorageClassRef.name: Invalid value: "a": ObjectStorageClass "a" is being deleted`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &objectstoragev1alpha1.ObjectStore{}
			store.Spec.ObjectStorageClassRef.Name = "a"
			assertErrors(t, ValidateObjectStoreCreate(store, tt.class), tt.want)
		})
	}
}

func TestValidateObjectStorageClassDelete(t *testing.T) {
	c := class("a", true)
	assertErrors(t, ValidateObjectStorageClassDelete(&c, ""), nil)
	assertErrors(t, ValidateObjectStorageClassDelete(&c, `project "p"`), []string{
		`metadata.name: Forbidden: ObjectStorageClass "a" is used by project "p"; a class can't be deleted while a project uses it`,
	})
}
