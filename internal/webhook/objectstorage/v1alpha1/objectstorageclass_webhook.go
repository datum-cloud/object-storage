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

// SetupObjectStorageClassWebhookWithManager registers the ObjectStorageClass
// webhook with the manager.
func SetupObjectStorageClassWebhookWithManager(mgr ctrl.Manager) error {
	return ctrl.NewWebhookManagedBy(mgr, &objectstoragev1alpha1.ObjectStorageClass{}).
		WithValidator(&objectStorageClassWebhook{reader: mgr.GetAPIReader()}).
		Complete()
}

// +kubebuilder:rbac:groups=objectstorage.datumapis.com,resources=objectstorageclasses,verbs=list

// +kubebuilder:webhook:path=/validate-objectstorage-datumapis-com-v1alpha1-objectstorageclass,mutating=false,failurePolicy=fail,sideEffects=None,groups=objectstorage.datumapis.com,resources=objectstorageclasses,verbs=create;update,versions=v1alpha1,name=vobjectstorageclass.objectstorage.objectstorage.datumapis.com,admissionReviewVersions=v1,serviceName=object-storage-webhook

// objectStorageClassWebhook checks a class against the other classes. The CRD
// schema and its CEL rules cover everything else.
type objectStorageClassWebhook struct {
	// reader reads from the API server, not the cache. Right after a class
	// stops being the default, a stale cache would still show it as one and
	// wrongly reject its replacement.
	reader client.Reader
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

// ValidateDelete implements webhook.CustomValidator. Deletes aren't validated,
// and the webhook isn't registered for them.
func (r *objectStorageClassWebhook) ValidateDelete(context.Context, *objectstoragev1alpha1.ObjectStorageClass) (admission.Warnings, error) {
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
