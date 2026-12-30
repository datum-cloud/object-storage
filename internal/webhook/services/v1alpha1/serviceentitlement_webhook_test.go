// SPDX-License-Identifier: AGPL-3.0-only

package v1alpha1

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	admissionv1 "k8s.io/api/admission/v1"
	authenticationv1 "k8s.io/api/authentication/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	servicesv1alpha1 "go.miloapis.com/service-catalog/api/v1alpha1"
)

type bucketUsage struct {
	inUse bool
	err   error
	users []string
	// projects are the ones asked about by name.
	projects []string
}

func (u *bucketUsage) StorageInUseByProject(_ context.Context, project string) (bool, error) {
	u.projects = append(u.projects, project)
	return u.inUse, u.err
}

func (u *bucketUsage) StorageInUse(_ context.Context, user authenticationv1.UserInfo) (bool, error) {
	u.users = append(u.users, user.Username)
	return u.inUse, u.err
}

func entitlementFor(service string, mutate ...func(*servicesv1alpha1.ServiceEntitlement)) string {
	entitlement := &servicesv1alpha1.ServiceEntitlement{ObjectMeta: metav1.ObjectMeta{Name: "e"}}
	entitlement.Spec.ServiceRef.Name = service
	for _, m := range mutate {
		m(entitlement)
	}
	raw, err := json.Marshal(entitlement)
	if err != nil {
		panic(err)
	}
	return string(raw)
}

func TestServiceEntitlementDelete(t *testing.T) {
	const (
		ours    = "objectstorage-datumapis-com"
		refused = "Object Storage can't be turned off while the project has buckets. Delete the buckets first."
	)
	deleting := func(entitlement *servicesv1alpha1.ServiceEntitlement) {
		now := metav1.Now()
		entitlement.DeletionTimestamp = &now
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
		{name: "no buckets", object: entitlementFor(ours), checked: true},
		{name: "buckets", object: entitlementFor(ours), usage: bucketUsage{inUse: true}, checked: true, code: http.StatusForbidden, message: refused},
		{name: "buckets, with the service's other name", object: entitlementFor("objectstorage.datumapis.com"), usage: bucketUsage{inUse: true}, checked: true, code: http.StatusForbidden, message: refused},
		{name: "another service", object: entitlementFor("compute-datumapis-com"), usage: bucketUsage{inUse: true}},
		{name: "not sure", object: entitlementFor(ours), usage: bucketUsage{err: errors.New("acme refused")}, checked: true, code: http.StatusInternalServerError, message: "can't be turned off right now"},
		{name: "already being deleted", object: entitlementFor(ours, deleting), usage: bucketUsage{inUse: true}},
		{name: "an update", object: entitlementFor(ours), operation: admissionv1.Update, usage: bucketUsage{inUse: true}},
		{name: "unreadable", object: `{`, code: http.StatusBadRequest, message: "decoding the ServiceEntitlement"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.operation == "" {
				tt.operation = admissionv1.Delete
			}
			response := (&serviceEntitlementWebhook{buckets: &tt.usage}).Handle(context.Background(), admission.Request{
				AdmissionRequest: admissionv1.AdmissionRequest{
					Operation: tt.operation,
					OldObject: runtime.RawExtension{Raw: []byte(tt.object)},
					UserInfo:  authenticationv1.UserInfo{Username: "customer"},
				},
			})

			if response.Allowed != (tt.code == 0) {
				t.Fatalf("allowed = %t, result %+v", response.Allowed, response.Result)
			}
			if tt.code != 0 && (response.Result.Code != tt.code || !strings.Contains(response.Result.Message, tt.message)) {
				t.Errorf("result = %+v, want code %d and message %q", response.Result, tt.code, tt.message)
			}
			if strings.Contains(response.Result.Message, "acme") {
				t.Errorf("message has internal details: %q", response.Result.Message)
			}
			if got := len(tt.usage.users) == 1 && tt.usage.users[0] == "customer"; got != tt.checked {
				t.Errorf("checked for %q, want a check: %t", tt.usage.users, tt.checked)
			}
		})
	}
}
