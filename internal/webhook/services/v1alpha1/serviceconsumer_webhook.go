// SPDX-License-Identifier: AGPL-3.0-only

package v1alpha1

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	admissionv1 "k8s.io/api/admission/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/webhook"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	servicesv1alpha1 "go.miloapis.com/service-catalog/api/v1alpha1"
)

const serviceConsumerPath = "/validate-services-miloapis-com-v1alpha1-serviceconsumer"

var serviceConsumerLog = logf.Log.WithName("serviceconsumer-webhook")

// SetupServiceConsumerWebhookWithManager registers the ServiceConsumer webhook
// with the manager. Its configuration is written by hand, because our
// controller-gen can't generate the filter.
func SetupServiceConsumerWebhookWithManager(mgr ctrl.Manager, buckets BucketUsage) {
	mgr.GetWebhookServer().Register(serviceConsumerPath,
		&webhook.Admission{Handler: &serviceConsumerWebhook{buckets: buckets}})
}

// serviceConsumerWebhook refuses to delete the service catalog's record of a
// project that has buckets, because that starts the provider's teardown.
//
// The service catalog itself deletes the record only when the project's
// entitlement is being deleted, or when the project is gone. The first is
// refused only if a bucket was created after the entitlement's own check. The
// service catalog then tries again until that bucket is gone.
type serviceConsumerWebhook struct {
	buckets BucketUsage
}

var _ admission.Handler = &serviceConsumerWebhook{}

// Handle implements admission.Handler.
func (h *serviceConsumerWebhook) Handle(ctx context.Context, req admission.Request) admission.Response {
	if req.Operation != admissionv1.Delete {
		return admission.Allowed("")
	}
	var consumer servicesv1alpha1.ServiceConsumer
	if err := json.Unmarshal(req.OldObject.Raw, &consumer); err != nil {
		return admission.Errored(http.StatusBadRequest, fmt.Errorf("decoding the ServiceConsumer: %w", err))
	}

	// The API server already filters by service. Checking again keeps a mistake
	// in the filter from blocking other services.
	if !objectStorageServiceRefs[consumer.Spec.ServiceRef.Name] {
		return admission.Allowed("")
	}
	// Refusing to repeat a deletion that has started protects nothing.
	if !consumer.DeletionTimestamp.IsZero() {
		return admission.Allowed("")
	}

	// The request is for the project that owns the service, so only the object
	// says whose storage this is about.
	project := consumer.Spec.ConsumerProjectRef.Name
	log := serviceConsumerLog.WithValues("name", req.Name, "consumerProject", project)
	log.Info("validating delete")
	inUse, err := h.buckets.StorageInUseByProject(ctx, project)
	if err != nil {
		log.Error(err, "can't confirm that the project has no buckets")
		return admission.Errored(http.StatusInternalServerError,
			fmt.Errorf("Object Storage's record of project %q can't be deleted right now, because it isn't known whether the project has buckets. Try again later", project)) //nolint:staticcheck // People see this sentence.
	}
	if inUse {
		return admission.Denied(fmt.Sprintf(
			"Object Storage's record of project %q can't be deleted while the project has buckets. Delete the buckets first.", project))
	}
	return admission.Allowed("")
}
