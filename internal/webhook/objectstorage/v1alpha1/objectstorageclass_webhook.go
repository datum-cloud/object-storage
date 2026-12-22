// SPDX-License-Identifier: AGPL-3.0-only

package v1alpha1

import (
	"context"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	objectstoragev1alpha1 "go.datum.net/object-storage/api/objectstorage/v1alpha1"
	validation "go.datum.net/object-storage/internal/validation/objectstorage"
)

var objectStorageClassLog = logf.Log.WithName("objectstorageclass-webhook")

// ClassUsage finds out whether a class is in use.
type ClassUsage interface {
	// FindUser returns who uses the class, such as `project "a"`, or an empty
	// string when nobody does. It returns an error when it can't be sure that
	// nobody does.
	FindUser(ctx context.Context, className string) (string, error)
}

// SetupObjectStorageClassWebhookWithManager registers the ObjectStorageClass
// webhook with the manager.
func SetupObjectStorageClassWebhookWithManager(mgr ctrl.Manager, usage ClassUsage) error {
	return ctrl.NewWebhookManagedBy(mgr, &objectstoragev1alpha1.ObjectStorageClass{}).
		WithValidator(&objectStorageClassWebhook{reader: mgr.GetAPIReader(), usage: usage}).
		Complete()
}

// +kubebuilder:rbac:groups=objectstorage.datumapis.com,resources=objectstorageclasses,verbs=list

// +kubebuilder:webhook:path=/validate-objectstorage-datumapis-com-v1alpha1-objectstorageclass,mutating=false,failurePolicy=fail,sideEffects=None,groups=objectstorage.datumapis.com,resources=objectstorageclasses,verbs=create;update;delete,versions=v1alpha1,name=vobjectstorageclass.objectstorage.objectstorage.datumapis.com,admissionReviewVersions=v1,timeoutSeconds=30,serviceName=object-storage-webhook

// objectStorageClassWebhook checks a class against the other classes, and
// refuses to delete one that a project uses. The CRD schema and its CEL rules
// cover everything else. The timeout is the longest allowed, because a delete
// checks every project.
type objectStorageClassWebhook struct {
	// reader reads from the API server, not the cache. Right after a class
	// stops being the default, a stale cache would still show it as one and
	// wrongly reject its replacement.
	reader client.Reader
	usage  ClassUsage
}

var _ admission.Validator[*objectstoragev1alpha1.ObjectStorageClass] = &objectStorageClassWebhook{}

// ValidateCreate implements webhook.CustomValidator.
func (r *objectStorageClassWebhook) ValidateCreate(ctx context.Context, class *objectstoragev1alpha1.ObjectStorageClass) (admission.Warnings, error) {
	objectStorageClassLog.Info("validating create", "name", class.GetName())

	existing, err := r.listClasses(ctx)
	if err != nil {
		return nil, err
	}
	if errs := validation.ValidateObjectStorageClassCreate(class, existing); len(errs) > 0 {
		return nil, apierrors.NewInvalid(objectStorageClassGroupKind(), class.Name, errs)
	}
	return nil, nil
}

// ValidateUpdate implements webhook.CustomValidator.
func (r *objectStorageClassWebhook) ValidateUpdate(ctx context.Context, oldClass, newClass *objectstoragev1alpha1.ObjectStorageClass) (admission.Warnings, error) {
	objectStorageClassLog.Info("validating update", "name", newClass.GetName())

	if !validation.ObjectStorageClassBecomesDefault(oldClass, newClass) {
		return nil, nil
	}
	existing, err := r.listClasses(ctx)
	if err != nil {
		return nil, err
	}
	if errs := validation.ValidateObjectStorageClassUpdate(oldClass, newClass, existing); len(errs) > 0 {
		return nil, apierrors.NewInvalid(objectStorageClassGroupKind(), newClass.Name, errs)
	}
	return nil, nil
}

// ValidateDelete implements webhook.CustomValidator. It refuses the deletion
// instead of holding it with a finalizer, because a deletion can't be cancelled
// once it has started.
func (r *objectStorageClassWebhook) ValidateDelete(ctx context.Context, class *objectstoragev1alpha1.ObjectStorageClass) (admission.Warnings, error) {
	objectStorageClassLog.Info("validating delete", "name", class.GetName())

	usedBy, err := r.usage.FindUser(ctx, class.Name)
	if err != nil {
		return nil, apierrors.NewInternalError(fmt.Errorf("can't confirm that no project uses ObjectStorageClass %q: %w", class.Name, err))
	}
	if errs := validation.ValidateObjectStorageClassDelete(class, usedBy); len(errs) > 0 {
		return nil, apierrors.NewInvalid(objectStorageClassGroupKind(), class.Name, errs)
	}
	return nil, nil
}

// listClasses returns every class. An error refuses the request, because
// admitting it unchecked could leave two defaults.
func (r *objectStorageClassWebhook) listClasses(ctx context.Context) ([]objectstoragev1alpha1.ObjectStorageClass, error) {
	var classes objectstoragev1alpha1.ObjectStorageClassList
	if err := r.reader.List(ctx, &classes); err != nil {
		return nil, apierrors.NewInternalError(fmt.Errorf("listing ObjectStorageClasses: %w", err))
	}
	return classes.Items, nil
}

func objectStorageClassGroupKind() schema.GroupKind {
	return objectstoragev1alpha1.GroupVersion.WithKind("ObjectStorageClass").GroupKind()
}
