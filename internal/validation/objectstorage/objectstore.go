// SPDX-License-Identifier: AGPL-3.0-only

package objectstorage

import (
	"fmt"

	"k8s.io/apimachinery/pkg/util/validation/field"

	objectstoragev1alpha1 "go.datum.net/object-storage/api/objectstorage/v1alpha1"
)

// DefaultClassForObjectStore returns the name of the class that a new
// ObjectStore gets when it names none. If simultaneous writes ever left more
// than one default, it is the first in the list, which the API server sorts by
// name. Readiness doesn't matter: the provider picks the ObjectStore up once it
// recovers.
//
// The service catalog shows the error to customers, so it must not name a
// class or a provider.
func DefaultClassForObjectStore(classes []objectstoragev1alpha1.ObjectStorageClass) (string, field.ErrorList) {
	for i := range classes {
		class := &classes[i]
		if class.Spec.Default && class.DeletionTimestamp.IsZero() {
			return class.Name, nil
		}
	}
	return "", field.ErrorList{field.Required(
		field.NewPath("spec", "objectStorageClassRef"),
		"Object Storage can't be set up right now, because there is no default storage class",
	)}
}

// ValidateObjectStoreDelete validates deleting an ObjectStore, which erases the
// project's data. inUse says that the project still has buckets and isn't being
// deleted itself.
func ValidateObjectStoreDelete(inUse bool) field.ErrorList {
	if !inUse {
		return nil
	}
	return field.ErrorList{field.Forbidden(
		field.NewPath("metadata", "name"),
		"the project's storage can't be deleted while the project has buckets; delete the buckets first",
	)}
}

// ValidateObjectStoreCreate validates a new ObjectStore against the class it
// names. A nil class means that it doesn't exist.
func ValidateObjectStoreCreate(store *objectstoragev1alpha1.ObjectStore, class *objectstoragev1alpha1.ObjectStorageClass) field.ErrorList {
	name := store.Spec.ObjectStorageClassRef.Name
	path := field.NewPath("spec", "objectStorageClassRef", "name")
	switch {
	case class == nil:
		return field.ErrorList{field.Invalid(path, name, fmt.Sprintf("ObjectStorageClass %q doesn't exist", name))}
	case !class.DeletionTimestamp.IsZero():
		return field.ErrorList{field.Invalid(path, name, fmt.Sprintf("ObjectStorageClass %q is being deleted", name))}
	}
	return nil
}
