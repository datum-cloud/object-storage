// SPDX-License-Identifier: AGPL-3.0-only

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// ObjectStoreName is the only name an ObjectStore can have.
const ObjectStoreName = "default"

// Condition types of an ObjectStore. Each has exactly one writer, which must
// not overwrite the other's condition.
const (
	// ObjectStoreProviderReady is written only by the provider controller named
	// in spec.provider of the ObjectStore's class. Every other provider
	// controller must ignore the ObjectStore. It is True while the project's
	// storage account exists and can be used.
	//
	// The provider must set the condition's observedGeneration to the
	// metadata.generation it evaluated.
	ObjectStoreProviderReady = "ProviderReady"

	// ObjectStoreReady is written only by the Object Storage service. It is True
	// while ProviderReady is True and the ObjectStore isn't being deleted.
	ObjectStoreReady = "Ready"
)

// Condition reasons shared by the service and provider controllers. Providers
// define their own reasons for failures.
const (
	// ObjectStoreReasonReady is used when a condition is True.
	ObjectStoreReasonReady = "Ready"

	// ObjectStoreReasonPending is used until the provider first reports on the
	// ObjectStore.
	ObjectStoreReasonPending = "Pending"

	// ObjectStoreReasonDeleting is used while the ObjectStore is being deleted
	// and the provider removes the project's data.
	ObjectStoreReasonDeleting = "Deleting"
)

// ObjectStoreSpec defines the desired state of an ObjectStore.
type ObjectStoreSpec struct {
	// ObjectStorageClassRef names the class that serves this project. When it's
	// left out, the service fills in the default class. It can't be changed,
	// because the provider behind the class holds the project's data.
	//
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="the class can't be changed after the ObjectStore is created"
	ObjectStorageClassRef ObjectStorageClassReference `json:"objectStorageClassRef"`
}

// ObjectStorageClassReference identifies an ObjectStorageClass in the platform
// control plane.
type ObjectStorageClassReference struct {
	// Name is the name of the ObjectStorageClass.
	//
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`
}

// ObjectStoreStatus defines the observed state of an ObjectStore.
type ObjectStoreStatus struct {
	// Conditions report whether the project's storage can be used. ProviderReady
	// is written by the provider controller, and Ready by the Object Storage
	// service.
	//
	// +kubebuilder:validation:Optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// ObservedGeneration is the generation that the Ready condition was last
	// evaluated for.
	//
	// +kubebuilder:validation:Optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
}

// The prune annotation below makes Flux keep the CRD if it disappears from Git.
// Deleting the CRD would delete every project's ObjectStore, and its data.

// ObjectStore is the one storage account a project has at the storage provider.
// The service catalog creates it when the project turns on Object Storage.
// Deleting it makes the provider delete everything in the account. Only staff
// can read it, because its status carries the provider's own messages.
//
// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Cluster
// +kubebuilder:subresource:status
// +kubebuilder:validation:XValidation:rule="self.metadata.name == 'default'",message="a project has one ObjectStore, and it must be named default"
// +kubebuilder:printcolumn:name="Class",type=string,JSONPath=`.spec.objectStorageClassRef.name`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`
// +kubebuilder:metadata:annotations="discovery.miloapis.com/parent-contexts=Project"
// +kubebuilder:metadata:annotations="kustomize.toolkit.fluxcd.io/prune=disabled"
type ObjectStore struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// No omitempty: it would make spec optional, and an ObjectStore without a
	// spec would skip every check on the fields inside it.

	// Spec is the desired state of the ObjectStore.
	//
	// +kubebuilder:validation:Required
	Spec   ObjectStoreSpec   `json:"spec"`
	Status ObjectStoreStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ObjectStoreList contains a list of ObjectStore.
type ObjectStoreList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ObjectStore `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(scheme *runtime.Scheme) error {
		scheme.AddKnownTypes(GroupVersion, &ObjectStore{}, &ObjectStoreList{})
		metav1.AddToGroupVersion(scheme, GroupVersion)
		return nil
	})
}
