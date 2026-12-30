// SPDX-License-Identifier: AGPL-3.0-only

// Package v1alpha1 has webhooks on the service catalog's types, which are
// defined in github.com/milo-os/service-catalog.
package v1alpha1

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	admissionv1 "k8s.io/api/admission/v1"
	authenticationv1 "k8s.io/api/authentication/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/webhook"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	servicesv1alpha1 "go.miloapis.com/service-catalog/api/v1alpha1"
)

const (
	serviceEntitlementPath = "/validate-services-miloapis-com-v1alpha1-serviceentitlement"

	turnOffRefused = "Object Storage can't be turned off while the project has buckets. Delete the buckets first."
)

// objectStorageServiceRefs are the names that the service catalog's objects can
// use for Object Storage. The service catalog accepts both. The filters in
// serviceentitlement.yaml and serviceconsumer.yaml, in config/base/webhook, must
// list the same names.
var objectStorageServiceRefs = map[string]bool{
	"objectstorage-datumapis-com": true,
	"objectstorage.datumapis.com": true,
}

var serviceEntitlementLog = logf.Log.WithName("serviceentitlement-webhook")

// BucketUsage finds out whether a project still needs its storage. It returns an
// error when it can't be sure.
type BucketUsage interface {
	// StorageInUse is about the project that a request is for.
	StorageInUse(ctx context.Context, user authenticationv1.UserInfo) (bool, error)
	// StorageInUseByProject is about the named project.
	StorageInUseByProject(ctx context.Context, project string) (bool, error)
}

// SetupServiceEntitlementWebhookWithManager registers the ServiceEntitlement
// webhook with the manager. Its configuration is written by hand, because our
// controller-gen can't generate the filter.
func SetupServiceEntitlementWebhookWithManager(mgr ctrl.Manager, buckets BucketUsage) {
	mgr.GetWebhookServer().Register(serviceEntitlementPath,
		&webhook.Admission{Handler: &serviceEntitlementWebhook{buckets: buckets}})
}

// serviceEntitlementWebhook refuses to turn off Object Storage while the project
// has buckets. The ObjectStore's webhook would be too late: when an entitlement
// is deleted, the service catalog starts the provider's teardown first.
type serviceEntitlementWebhook struct {
	buckets BucketUsage
}

var _ admission.Handler = &serviceEntitlementWebhook{}

// Handle implements admission.Handler. Customers see its messages.
func (h *serviceEntitlementWebhook) Handle(ctx context.Context, req admission.Request) admission.Response {
	if req.Operation != admissionv1.Delete {
		return admission.Allowed("")
	}
	var entitlement servicesv1alpha1.ServiceEntitlement
	if err := json.Unmarshal(req.OldObject.Raw, &entitlement); err != nil {
		return admission.Errored(http.StatusBadRequest, fmt.Errorf("decoding the ServiceEntitlement: %w", err))
	}

	// The API server already filters by service. Checking again keeps a mistake
	// in the filter from blocking other services.
	if !objectStorageServiceRefs[entitlement.Spec.ServiceRef.Name] {
		return admission.Allowed("")
	}
	// The service catalog and Milo repeat their deletes. Refusing one after the
	// deletion has started protects nothing.
	if !entitlement.DeletionTimestamp.IsZero() {
		return admission.Allowed("")
	}

	serviceEntitlementLog.Info("validating delete", "name", req.Name)
	inUse, err := h.buckets.StorageInUse(ctx, req.UserInfo)
	if err != nil {
		serviceEntitlementLog.Error(err, "can't confirm that the project has no buckets", "name", req.Name)
		return admission.Errored(http.StatusInternalServerError,
			errors.New("Object Storage can't be turned off right now, because it isn't known whether the project has buckets. Try again later")) //nolint:staticcheck // Customers see this sentence.
	}
	if inUse {
		return admission.Denied(turnOffRefused)
	}
	return admission.Allowed("")
}
