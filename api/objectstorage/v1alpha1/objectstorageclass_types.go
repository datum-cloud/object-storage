// SPDX-License-Identifier: AGPL-3.0-only

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// Condition types of an ObjectStorageClass. Each has exactly one writer,
// which must not overwrite the other's condition.
const (
	// ObjectStorageClassProviderReady is written only by the provider
	// controller named in spec.provider. It is True when the provider can serve
	// the class with the configuration in spec.parametersRef.
	//
	// The provider must set the condition's observedGeneration to the
	// metadata.generation it evaluated. It doesn't affect Ready; it lets
	// operators confirm that the provider has seen a change to spec.default.
	ObjectStorageClassProviderReady = "ProviderReady"

	// ObjectStorageClassReady is written only by the Object Storage service. It
	// is True while ProviderReady is True, whatever generation the provider
	// wrote it for.
	ObjectStorageClassReady = "Ready"
)

// Condition reasons shared by the service and provider controllers. Providers
// define their own reasons for failures.
const (
	// ObjectStorageClassReasonReady is used when a condition is True.
	ObjectStorageClassReasonReady = "Ready"

	// ObjectStorageClassReasonPending is used until the provider first reports
	// on the class.
	ObjectStorageClassReasonPending = "Pending"
)

// ObjectStorageClassSpec defines the desired state of an ObjectStorageClass.
type ObjectStorageClassSpec struct {
	// Provider is the identity of the provider controller that reconciles this
	// class. It can't be changed, because projects keep their class for life
	// and the provider holds state for them.
	//
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="provider is immutable; create a new ObjectStorageClass instead"
	Provider string `json:"provider"`

	// ParametersRef points at the provider-owned configuration for this class.
	// Provider-specific settings live there, so adding a provider never changes
	// this schema. The reference can't be changed, and no two classes can share
	// one. To change settings, edit the resource it points at.
	//
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="parametersRef is immutable; create a new ObjectStorageClass instead"
	ParametersRef ObjectStorageClassParametersRef `json:"parametersRef"`

	// Default marks the class given to projects that turn on Object Storage.
	// Only one class can be the default. Changing it doesn't affect projects
	// that already have a class.
	//
	// +kubebuilder:validation:Optional
	// +kubebuilder:default=false
	Default bool `json:"default"`
}

// ObjectStorageClassParametersRef identifies a cluster-scoped, provider-owned
// configuration resource.
type ObjectStorageClassParametersRef struct {
	// Group is the API group of the configuration resource.
	//
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	Group string `json:"group"`

	// Kind is the kind of the configuration resource.
	//
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	Kind string `json:"kind"`

	// Name is the name of the configuration resource.
	//
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`
}

// ObjectStorageClassStatus defines the observed state of an ObjectStorageClass.
type ObjectStorageClassStatus struct {
	// Conditions report whether the class can be used. ProviderReady is written
	// by the provider controller, and Ready by the Object Storage service.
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

// ObjectStorageClass names the provider controller behind Object Storage and
// points at its configuration. Platform operators configure classes; customers
// never see them.
//
// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Cluster
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Provider",type=string,JSONPath=`.spec.provider`
// +kubebuilder:printcolumn:name="Default",type=boolean,JSONPath=`.spec.default`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`
// +kubebuilder:metadata:annotations="discovery.miloapis.com/parent-contexts=Platform"
type ObjectStorageClass struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// No omitempty: it would make spec optional, and a class without a spec
	// would skip every check on the fields inside it.

	// Spec is the desired state of the class.
	//
	// +kubebuilder:validation:Required
	Spec   ObjectStorageClassSpec   `json:"spec"`
	Status ObjectStorageClassStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ObjectStorageClassList contains a list of ObjectStorageClass.
type ObjectStorageClassList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ObjectStorageClass `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(scheme *runtime.Scheme) error {
		scheme.AddKnownTypes(GroupVersion, &ObjectStorageClass{}, &ObjectStorageClassList{})
		metav1.AddToGroupVersion(scheme, GroupVersion)
		return nil
	})
}
