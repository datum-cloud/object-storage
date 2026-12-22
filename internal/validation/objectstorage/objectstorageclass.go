// SPDX-License-Identifier: AGPL-3.0-only

// Package objectstorage holds admission validation for the
// objectstorage.datumapis.com API group. It covers only the rules that the CRD
// schema and its CEL rules can't express. The webhooks call these functions and
// turn the returned field errors into API errors, so the rules stay testable
// without a webhook.
package objectstorage

import (
	"fmt"

	"k8s.io/apimachinery/pkg/util/validation/field"

	objectstoragev1alpha1 "go.datum.net/object-storage/api/objectstorage/v1alpha1"
)

// ValidateObjectStorageClassCreate validates a new class against the existing
// ones.
func ValidateObjectStorageClassCreate(class *objectstoragev1alpha1.ObjectStorageClass, existing []objectstoragev1alpha1.ObjectStorageClass) field.ErrorList {
	allErrs := validateUniqueParametersRef(class, existing)
	if class.Spec.Default {
		allErrs = append(allErrs, validateSingleDefault(class, existing)...)
	}
	return allErrs
}

// ValidateObjectStorageClassUpdate validates an update against the existing
// classes. Callers only need to pass them when
// ObjectStorageClassBecomesDefault is true.
func ValidateObjectStorageClassUpdate(oldClass, newClass *objectstoragev1alpha1.ObjectStorageClass, existing []objectstoragev1alpha1.ObjectStorageClass) field.ErrorList {
	if !ObjectStorageClassBecomesDefault(oldClass, newClass) {
		return nil
	}
	return validateSingleDefault(newClass, existing)
}

// ObjectStorageClassBecomesDefault reports whether an update makes a class the
// default. A class that already was the default isn't checked again: if two
// simultaneous writes ever leave two defaults, both must stay editable.
func ObjectStorageClassBecomesDefault(oldClass, newClass *objectstoragev1alpha1.ObjectStorageClass) bool {
	return newClass.Spec.Default && !oldClass.Spec.Default
}

// ValidateObjectStorageClassDelete refuses to delete a class in use. usedBy
// says who uses it, such as `project "a"`, and is empty when nobody does.
func ValidateObjectStorageClassDelete(class *objectstoragev1alpha1.ObjectStorageClass, usedBy string) field.ErrorList {
	if usedBy == "" {
		return nil
	}
	return field.ErrorList{field.Forbidden(
		field.NewPath("metadata", "name"),
		fmt.Sprintf("ObjectStorageClass %q is used by %s; a class can't be deleted while a project uses it", class.Name, usedBy),
	)}
}

// validateUniqueParametersRef rejects a class whose configuration another class
// already uses. The provider isn't compared, because a configuration belongs to
// one provider.
func validateUniqueParametersRef(class *objectstoragev1alpha1.ObjectStorageClass, existing []objectstoragev1alpha1.ObjectStorageClass) field.ErrorList {
	for i := range existing {
		if existing[i].Name == class.Name || existing[i].Spec.ParametersRef != class.Spec.ParametersRef {
			continue
		}
		return field.ErrorList{field.Forbidden(
			field.NewPath("spec", "parametersRef"),
			fmt.Sprintf("ObjectStorageClass %q already uses this configuration; each class needs its own", existing[i].Name),
		)}
	}
	return nil
}

// validateSingleDefault rejects a default class while another one exists.
func validateSingleDefault(class *objectstoragev1alpha1.ObjectStorageClass, existing []objectstoragev1alpha1.ObjectStorageClass) field.ErrorList {
	for i := range existing {
		if existing[i].Name == class.Name || !existing[i].Spec.Default {
			continue
		}
		return field.ErrorList{field.Forbidden(
			field.NewPath("spec", "default"),
			fmt.Sprintf("ObjectStorageClass %q is already the default; set its spec.default to false first", existing[i].Name),
		)}
	}
	return nil
}
