// SPDX-License-Identifier: AGPL-3.0-only

package v1alpha1

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	admissionv1 "k8s.io/api/admission/v1"
	authenticationv1 "k8s.io/api/authentication/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	servicesv1alpha1 "go.miloapis.com/service-catalog/api/v1alpha1"
)

func TestServiceConsumerDelete(t *testing.T) {
	const (
		ours    = "objectstorage-datumapis-com"
		refused = `Object Storage's record of project "acme" can't be deleted while the project has buckets. Delete the buckets first.`
	)
	consumerOf := func(service string, deleting bool) string {
		consumer := &servicesv1alpha1.ServiceConsumer{ObjectMeta: metav1.ObjectMeta{Name: "c"}}
		consumer.Spec.ServiceRef.Name = service
		consumer.Spec.ConsumerProjectRef.Name = "acme"
		if deleting {
			now := metav1.Now()
			consumer.DeletionTimestamp = &now
		}
		raw, err := json.Marshal(consumer)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	tests := []struct {
		name      string
		object    string
		operation admissionv1.Operation
		usage     bucketUsage
		checked   bool
		// code is 0 when the request is allowed.
		code    int32
		message string
	}{
		// Also what the check says when the project is being deleted or is gone.
		{name: "not in use", object: consumerOf(ours, false), checked: true},
		{name: "buckets", object: consumerOf(ours, false), usage: bucketUsage{inUse: true}, checked: true, code: http.StatusForbidden, message: refused},
		{name: "buckets, with the service's other name", object: consumerOf("objectstorage.datumapis.com", false), usage: bucketUsage{inUse: true}, checked: true, code: http.StatusForbidden, message: refused},
		{name: "another service", object: consumerOf("compute-datumapis-com", false), usage: bucketUsage{inUse: true}},
		{name: "not sure", object: consumerOf(ours, false), usage: bucketUsage{err: errors.New("internal details")}, checked: true, code: http.StatusInternalServerError, message: `project "acme" can't be deleted right now`},
		{name: "already being deleted", object: consumerOf(ours, true), usage: bucketUsage{inUse: true}},
		{name: "an update", object: consumerOf(ours, false), operation: admissionv1.Update, usage: bucketUsage{inUse: true}},
		{name: "unreadable", object: `{`, code: http.StatusBadRequest, message: "decoding the ServiceConsumer"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.operation == "" {
				tt.operation = admissionv1.Delete
			}
			response := (&serviceConsumerWebhook{buckets: &tt.usage}).Handle(context.Background(), admission.Request{
				AdmissionRequest: admissionv1.AdmissionRequest{
					Operation: tt.operation,
					OldObject: runtime.RawExtension{Raw: []byte(tt.object)},
					UserInfo:  authenticationv1.UserInfo{Username: "staff"},
				},
			})

			if response.Allowed != (tt.code == 0) {
				t.Fatalf("allowed = %t, result %+v", response.Allowed, response.Result)
			}
			if tt.code != 0 && (response.Result.Code != tt.code || !strings.Contains(response.Result.Message, tt.message)) {
				t.Errorf("result = %+v, want code %d and message %q", response.Result, tt.code, tt.message)
			}
			if strings.Contains(response.Result.Message, "internal details") {
				t.Errorf("message has internal details: %q", response.Result.Message)
			}
			var want []string
			if tt.checked {
				want = []string{"acme"}
			}
			if !slices.Equal(tt.usage.projects, want) {
				t.Errorf("asked about projects %q, want %q", tt.usage.projects, want)
			}
			// The user's project is the one that owns the service.
			if len(tt.usage.users) != 0 {
				t.Errorf("asked about the project of the request")
			}
		})
	}
}
