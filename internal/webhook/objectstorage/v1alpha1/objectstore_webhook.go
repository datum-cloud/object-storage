// SPDX-License-Identifier: AGPL-3.0-only

package v1alpha1

import (
	"context"
	"encoding/json"
	"fmt"

	admissionv1 "k8s.io/api/admission/v1"
	authenticationv1 "k8s.io/api/authentication/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	objectstoragev1alpha1 "go.datum.net/object-storage/api/objectstorage/v1alpha1"
	validation "go.datum.net/object-storage/internal/validation/objectstorage"
)

var objectStoreLog = logf.Log.WithName("objectstore-webhook")

// BucketUsage finds out whether the project that a request is for still needs
// its storage.
type BucketUsage interface {
	// StorageInUse returns an error when it can't be sure.
	StorageInUse(ctx context.Context, user authenticationv1.UserInfo) (bool, error)
}

// SetupObjectStoreWebhookWithManager registers the ObjectStore webhooks with
// the manager.
func SetupObjectStoreWebhookWithManager(mgr ctrl.Manager, buckets BucketUsage) error {
	webhook := &objectStoreWebhook{reader: mgr.GetAPIReader(), buckets: buckets}

	return ctrl.NewWebhookManagedBy(mgr, &objectstoragev1alpha1.ObjectStore{}).
		WithDefaulter(webhook).
		WithValidator(webhook).
		Complete()
}

// +kubebuilder:rbac:groups=objectstorage.datumapis.com,resources=objectstorageclasses,verbs=get;list

// +kubebuilder:webhook:path=/mutate-objectstorage-datumapis-com-v1alpha1-objectstore,mutating=true,failurePolicy=fail,sideEffects=None,groups=objectstorage.datumapis.com,resources=objectstores,verbs=create;update,versions=v1alpha1,name=mobjectstore.objectstorage.objectstorage.datumapis.com,admissionReviewVersions=v1,serviceName=object-storage-webhook

// +kubebuilder:webhook:path=/validate-objectstorage-datumapis-com-v1alpha1-objectstore,mutating=false,failurePolicy=fail,sideEffects=None,groups=objectstorage.datumapis.com,resources=objectstores,verbs=create;delete,versions=v1alpha1,name=vobjectstore.objectstorage.objectstorage.datumapis.com,admissionReviewVersions=v1,serviceName=object-storage-webhook

// objectStoreWebhook gives a new ObjectStore its class, and refuses to delete
// one while the project has buckets. The CRD schema and its CEL rules enforce
// the name and keep the class from changing.
//
// Requests come from every project. The webhook must not depend on a connection
// to the project, because a new project's first request can arrive before there
// is one. It reads classes from the platform control plane, and buckets with a
// request of its own.
type objectStoreWebhook struct {
	// reader reads classes from the platform's API server, not the cache.
	reader  client.Reader
	buckets BucketUsage
}

var _ admission.Defaulter[*objectstoragev1alpha1.ObjectStore] = &objectStoreWebhook{}
var _ admission.Validator[*objectstoragev1alpha1.ObjectStore] = &objectStoreWebhook{}

// Default implements webhook.CustomDefaulter. It fills in a class that was left
// out: the default class on create, and the stored one on update. The service
// catalog applies the same empty spec again and again, and by then the default
// may be another class or none.
func (r *objectStoreWebhook) Default(ctx context.Context, store *objectstoragev1alpha1.ObjectStore) error {
	if store.Spec.ObjectStorageClassRef.Name != "" {
		return nil
	}
	objectStoreLog.Info("filling in the class", "name", store.GetName())

	req, err := admission.RequestFromContext(ctx)
	if err != nil {
		return apierrors.NewInternalError(fmt.Errorf("reading the admission request: %w", err))
	}
	if req.Operation == admissionv1.Update {
		var stored objectstoragev1alpha1.ObjectStore
		if err := json.Unmarshal(req.OldObject.Raw, &stored); err != nil {
			return apierrors.NewInternalError(fmt.Errorf("decoding the stored ObjectStore: %w", err))
		}
		store.Spec.ObjectStorageClassRef = stored.Spec.ObjectStorageClassRef
		return nil
	}

	var classes objectstoragev1alpha1.ObjectStorageClassList
	if err := r.reader.List(ctx, &classes); err != nil {
		return apierrors.NewInternalError(fmt.Errorf("listing ObjectStorageClasses: %w", err))
	}
	name, errs := validation.DefaultClassForObjectStore(classes.Items)
	if len(errs) > 0 {
		return apierrors.NewInvalid(objectStoreGroupKind(), store.Name, errs)
	}
	store.Spec.ObjectStorageClassRef.Name = name
	return nil
}

// ValidateCreate implements webhook.CustomValidator.
func (r *objectStoreWebhook) ValidateCreate(ctx context.Context, store *objectstoragev1alpha1.ObjectStore) (admission.Warnings, error) {
	objectStoreLog.Info("validating create", "name", store.GetName())

	class := &objectstoragev1alpha1.ObjectStorageClass{}
	key := client.ObjectKey{Name: store.Spec.ObjectStorageClassRef.Name}
	if err := r.reader.Get(ctx, key, class); apierrors.IsNotFound(err) {
		class = nil
	} else if err != nil {
		return nil, apierrors.NewInternalError(fmt.Errorf("reading ObjectStorageClass %q: %w", key.Name, err))
	}
	if errs := validation.ValidateObjectStoreCreate(store, class); len(errs) > 0 {
		return nil, apierrors.NewInvalid(objectStoreGroupKind(), store.Name, errs)
	}
	return nil, nil
}

// ValidateUpdate implements webhook.CustomValidator. The CRD's CEL rules cover
// updates, and the webhook isn't registered for them.
func (r *objectStoreWebhook) ValidateUpdate(context.Context, *objectstoragev1alpha1.ObjectStore, *objectstoragev1alpha1.ObjectStore) (admission.Warnings, error) {
	return nil, nil
}

// ValidateDelete implements webhook.CustomValidator. It refuses the deletion
// instead of holding it with a finalizer, because a deletion can't be cancelled
// once it has started. One that has started is let through: the service catalog
// and Milo repeat their deletes, and refusing them protects nothing.
func (r *objectStoreWebhook) ValidateDelete(ctx context.Context, store *objectstoragev1alpha1.ObjectStore) (admission.Warnings, error) {
	objectStoreLog.Info("validating delete", "name", store.GetName())

	if !store.DeletionTimestamp.IsZero() {
		return nil, nil
	}
	req, err := admission.RequestFromContext(ctx)
	if err != nil {
		return nil, apierrors.NewInternalError(fmt.Errorf("reading the admission request: %w", err))
	}
	inUse, err := r.buckets.StorageInUse(ctx, req.UserInfo)
	if err != nil {
		return nil, apierrors.NewInternalError(fmt.Errorf("can't confirm that the project has no buckets: %w", err))
	}
	if errs := validation.ValidateObjectStoreDelete(inUse); len(errs) > 0 {
		return nil, apierrors.NewInvalid(objectStoreGroupKind(), store.Name, errs)
	}
	return nil, nil
}

func objectStoreGroupKind() schema.GroupKind {
	return objectstoragev1alpha1.GroupVersion.WithKind("ObjectStore").GroupKind()
}
