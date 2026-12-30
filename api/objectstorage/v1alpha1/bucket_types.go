// SPDX-License-Identifier: AGPL-3.0-only

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// Condition types of a Bucket. Each has exactly one writer, which must not
// overwrite the other's condition.
const (
	// BucketProviderReady is written only by the provider controller named in
	// spec.provider of the project's ObjectStorageClass. Every other provider
	// controller must ignore the Bucket. It is True while the bucket at the
	// provider matches the spec.
	//
	// The provider must set the condition's observedGeneration to the
	// metadata.generation it applied.
	//
	// Customers can read this condition. Its reason and message must not reveal
	// the provider, so raw errors belong in the provider's logs or its own
	// resources.
	BucketProviderReady = "ProviderReady"

	// BucketReady is written only by the Object Storage service. It is True
	// while ProviderReady is True for the current generation, the project's
	// ObjectStore is Ready and the Bucket isn't being deleted.
	BucketReady = "Ready"
)

// Condition reasons of a Bucket. A provider controller uses Ready, NameTaken,
// UnsupportedRegion and ProviderUnavailable where they fit. The service reports
// any other reason of a provider as Failed.
const (
	// BucketReasonReady is used when a condition is True.
	BucketReasonReady = "Ready"

	// BucketReasonDeleting is used while the Bucket is being deleted.
	BucketReasonDeleting = "Deleting"

	// BucketReasonSettingUp is used while the project's storage account isn't
	// ready and the provider has never reported on the Bucket.
	BucketReasonSettingUp = "SettingUp"

	// BucketReasonPending is used until the provider first reports on the Bucket.
	BucketReasonPending = "Pending"

	// BucketReasonUpdating is used until the provider has applied the latest
	// change to the spec.
	BucketReasonUpdating = "Updating"

	// BucketReasonNameTaken is used when someone else has the exact name in
	// spec.bucketName.
	BucketReasonNameTaken = "NameTaken"

	// BucketReasonUnsupportedRegion is used when spec.region isn't offered.
	BucketReasonUnsupportedRegion = "UnsupportedRegion"

	// BucketReasonProviderUnavailable is used while the provider can't be
	// reached, or the project's storage account has stopped being ready.
	BucketReasonProviderUnavailable = "ProviderUnavailable"

	// BucketReasonFailed is used for every other problem.
	BucketReasonFailed = "Failed"
)

// BucketVersioning says whether a bucket keeps old versions of its objects.
//
// +kubebuilder:validation:Enum=Enabled;Suspended
type BucketVersioning string

const (
	// BucketVersioningEnabled keeps every version of an object.
	BucketVersioningEnabled BucketVersioning = "Enabled"

	// BucketVersioningSuspended stops creating versions, and keeps existing ones.
	BucketVersioningSuspended BucketVersioning = "Suspended"
)

// BucketRetentionMode says who can delete a locked object version early.
//
// +kubebuilder:validation:Enum=Governance
type BucketRetentionMode string

// BucketRetentionGovernance lets only keys with the Admin role delete a locked
// version early, and only when they ask for it explicitly.
const BucketRetentionGovernance BucketRetentionMode = "Governance"

// Names that S3 reserves, from
// https://docs.aws.amazon.com/AmazonS3/latest/userguide/bucketnamingrules.html.
//
// The starts are in the rule on BucketNameStart, and the ends in the rule on
// BucketSpec.BucketName. To change a list, edit both the rule and its message,
// then run `task manifests`.
//
// The rules skip a name that is already set (oldSelf.hasValue()), so reserving
// another one never blocks changes to a bucket that has it.

// BucketNameStart is text that an S3 name starts with. Fields of this type need
// the Type=string marker, or controller-gen refuses their length limits.
//
// +kubebuilder:validation:XValidation:optionalOldSelf=true,rule="oldSelf.hasValue() || !['xn--', 'sthree-', 'amzn-s3-demo-'].exists(start, self.startsWith(start))",message="S3 reserves names that start with xn--, sthree- or amzn-s3-demo-"
type BucketNameStart string

// Rules that compare an optional field with the old object are on the whole
// spec, because a rule on the field itself doesn't run when it is added or
// removed.

// BucketSpec defines the desired state of a Bucket.
//
// +kubebuilder:validation:XValidation:rule="has(self.bucketName) != has(self.bucketNamePrefix)",message="set exactly one of bucketName or bucketNamePrefix"
// +kubebuilder:validation:XValidation:rule="has(self.bucketName) == has(oldSelf.bucketName) && (!has(self.bucketName) || self.bucketName == oldSelf.bucketName)",message="bucketName can't be changed after the bucket is created"
// +kubebuilder:validation:XValidation:rule="has(self.bucketNamePrefix) == has(oldSelf.bucketNamePrefix) && (!has(self.bucketNamePrefix) || self.bucketNamePrefix == oldSelf.bucketNamePrefix)",message="bucketNamePrefix can't be changed after the bucket is created"
// +kubebuilder:validation:XValidation:rule="has(self.versioning) || !has(oldSelf.versioning)",message="versioning can't be removed; suspend it instead"
// +kubebuilder:validation:XValidation:rule="!has(self.objectLock) || !self.objectLock.enabled || (has(self.versioning) && self.versioning == 'Enabled')",message="Object lock requires versioning"
// +kubebuilder:validation:XValidation:rule="(has(self.objectLock) && self.objectLock.enabled) == (has(oldSelf.objectLock) && oldSelf.objectLock.enabled)",message="object lock can only be set when the bucket is created"
type BucketSpec struct {
	// BucketName is the exact S3 name of the bucket. S3 names are shared by all
	// customers, so it may be taken. Set either this or bucketNamePrefix. It
	// can't be changed.
	//
	// +kubebuilder:validation:Optional
	// +kubebuilder:validation:Type=string
	// +kubebuilder:validation:MinLength=3
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern=`^[a-z0-9][a-z0-9-]*[a-z0-9]$`
	// +kubebuilder:validation:XValidation:optionalOldSelf=true,rule="oldSelf.hasValue() || !['-s3alias', '--ol-s3', '--x-s3', '--table-s3', '-an'].exists(end, self.endsWith(end))",message="S3 reserves names that end with -s3alias, --ol-s3, --x-s3, --table-s3 or -an"
	BucketName BucketNameStart `json:"bucketName,omitempty"`

	// BucketNamePrefix is the start of the bucket's S3 name. A short suffix that
	// makes the name unique is added to it, and status.bucketName has the result.
	// Set either this or bucketName. It can't be changed.
	//
	// +kubebuilder:validation:Optional
	// +kubebuilder:validation:Type=string
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=57
	// +kubebuilder:validation:Pattern=`^[a-z0-9][a-z0-9-]*$`
	BucketNamePrefix BucketNameStart `json:"bucketNamePrefix,omitempty"`

	// Region is where the bucket's data is stored. It can't be changed.
	//
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="the region can't be changed after the bucket is created"
	Region string `json:"region"`

	// Versioning keeps old versions of objects. Leave it out for a bucket that
	// never had versions. Once it's enabled it can be suspended, but not removed.
	//
	// +kubebuilder:validation:Optional
	Versioning BucketVersioning `json:"versioning,omitempty"`

	// ObjectLock protects object versions from being deleted. It needs versioning
	// to be Enabled, and can only be turned on when the bucket is created.
	//
	// +kubebuilder:validation:Optional
	ObjectLock *BucketObjectLock `json:"objectLock,omitempty"`

	// Tags are the bucket's S3 tags.
	//
	// +kubebuilder:validation:Optional
	// +kubebuilder:validation:MaxProperties=50
	// +kubebuilder:validation:XValidation:rule="self.all(k, size(k) >= 1 && size(k) <= 128)",message="tag keys must have 1 to 128 characters"
	// +kubebuilder:validation:XValidation:rule="self.all(k, !k.lowerAscii().startsWith('aws:'))",message="tag keys can't start with aws:"
	// +kubebuilder:validation:XValidation:rule="self.all(k, k.matches('^[\\\\p{L}\\\\p{Z}\\\\p{N}_.:/=+@-]*$') && self[k].matches('^[\\\\p{L}\\\\p{Z}\\\\p{N}_.:/=+@-]*$'))",message="tags can contain only letters, digits, spaces and _ . : / = + - @"
	Tags map[string]BucketTagValue `json:"tags,omitempty"`
}

// BucketTagValue is the value of an S3 tag.
//
// +kubebuilder:validation:MaxLength=256
type BucketTagValue string

// BucketObjectLock protects object versions from being deleted.
//
// +kubebuilder:validation:XValidation:rule="self.enabled || !has(self.defaultRetention)",message="defaultRetention needs object lock to be enabled"
type BucketObjectLock struct {
	// Enabled turns on object lock. It can't be changed.
	//
	// +kubebuilder:validation:Required
	Enabled bool `json:"enabled"`

	// DefaultRetention locks new objects that don't have their own retention.
	//
	// +kubebuilder:validation:Optional
	DefaultRetention *BucketDefaultRetention `json:"defaultRetention,omitempty"`
}

// BucketDefaultRetention says how long new objects are locked.
//
// +kubebuilder:validation:XValidation:rule="has(self.days) != has(self.years)",message="set exactly one of days or years"
type BucketDefaultRetention struct {
	// Mode says who can delete a locked version early.
	//
	// +kubebuilder:validation:Required
	Mode BucketRetentionMode `json:"mode"`

	// Days is how many days new objects are locked. Set either this or years.
	//
	// +kubebuilder:validation:Optional
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=36500
	Days *int32 `json:"days,omitempty"`

	// Years is how many years new objects are locked. Set either this or days.
	//
	// +kubebuilder:validation:Optional
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=100
	Years *int32 `json:"years,omitempty"`
}

// BucketStatus defines the observed state of a Bucket.
type BucketStatus struct {
	// BucketName is the bucket's S3 name, which S3 clients use. The provider
	// controller writes it.
	//
	// +kubebuilder:validation:Optional
	BucketName string `json:"bucketName,omitempty"`

	// Endpoint is the address that S3 clients connect to. The provider
	// controller writes it.
	//
	// +kubebuilder:validation:Optional
	Endpoint string `json:"endpoint,omitempty"`

	// Conditions report whether the bucket can be used. Check Ready. It is
	// written by the Object Storage service, and ProviderReady by the provider
	// controller.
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
// Deleting the CRD would delete every project's buckets.

// Bucket is an S3 bucket in a project.
//
// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Namespaced
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="S3 Name",type=string,JSONPath=`.status.bucketName`
// +kubebuilder:printcolumn:name="Region",type=string,JSONPath=`.spec.region`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`
// +kubebuilder:metadata:annotations="discovery.miloapis.com/parent-contexts=Project"
// +kubebuilder:metadata:annotations="kustomize.toolkit.fluxcd.io/prune=disabled"
type Bucket struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// No omitempty: it would make spec optional, and a Bucket without a spec
	// would skip every check on the fields inside it.

	// Spec is the desired state of the Bucket.
	//
	// +kubebuilder:validation:Required
	Spec   BucketSpec   `json:"spec"`
	Status BucketStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// BucketList contains a list of Bucket.
type BucketList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Bucket `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(scheme *runtime.Scheme) error {
		scheme.AddKnownTypes(GroupVersion, &Bucket{}, &BucketList{})
		metav1.AddToGroupVersion(scheme, GroupVersion)
		return nil
	})
}
