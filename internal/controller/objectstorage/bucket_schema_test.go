// SPDX-License-Identifier: AGPL-3.0-only

package objectstorage

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"

	objectstoragev1alpha1 "go.datum.net/object-storage/api/objectstorage/v1alpha1"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

const locked = `{"region":"r","bucketName":"abc","versioning":"Enabled","objectLock":{"enabled":true}}`

// bucketFromJSON builds a Bucket from a raw spec, so tests can leave fields
// out. An empty spec leaves out the whole field.
func bucketFromJSON(spec string) *unstructured.Unstructured {
	GinkgoHelper()
	obj := &unstructured.Unstructured{Object: map[string]any{}}
	if spec != "" {
		var parsed map[string]any
		Expect(json.Unmarshal([]byte(spec), &parsed)).To(Succeed())
		obj.Object["spec"] = parsed
	}
	obj.SetGroupVersionKind(objectstoragev1alpha1.GroupVersion.WithKind("Bucket"))
	obj.SetNamespace("default")
	obj.SetGenerateName("schema-")
	return obj
}

func createBucketFromJSON(spec string) (*unstructured.Unstructured, error) {
	GinkgoHelper()
	obj := bucketFromJSON(spec)
	err := k8sClient.Create(ctx, obj)
	if err == nil {
		DeferCleanup(func() { Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, obj))).To(Succeed()) })
	}
	return obj, err
}

func withTags(tags map[string]string) string {
	GinkgoHelper()
	spec, err := json.Marshal(map[string]any{"region": "r", "bucketName": "abc", "tags": tags})
	Expect(err).NotTo(HaveOccurred())
	return string(spec)
}

func manyTags(n int) map[string]string {
	tags := map[string]string{}
	for i := range n {
		tags[fmt.Sprintf("%03d%s", i, strings.Repeat("k", 125))] = strings.Repeat("v", 256)
	}
	return tags
}

var _ = Describe("Bucket schema", func() {
	const (
		oneName      = "set exactly one of bucketName or bucketNamePrefix"
		onePeriod    = "set exactly one of days or years"
		needsVersion = "Object lock requires versioning"
		atCreation   = "object lock can only be set when the bucket is created"
		starts       = "S3 reserves names that start with xn--, sthree- or amzn-s3-demo-"
		ends         = "S3 reserves names that end with -s3alias, --ol-s3, --x-s3, --table-s3 or -an"
		tagChars     = "tags can contain only letters, digits, spaces and _ . : / = + - @"
	)

	DescribeTable("accepts a valid bucket",
		func(spec string) {
			_, err := createBucketFromJSON(spec)
			Expect(err).NotTo(HaveOccurred())
		},
		Entry("exact name", `{"region":"r","bucketName":"abc"}`),
		Entry("longest exact name", `{"region":"r","bucketName":"`+strings.Repeat("a", 63)+`"}`),
		Entry("prefix that ends in a hyphen", `{"region":"r","bucketNamePrefix":"audit-exports-"}`),
		Entry("one-character prefix", `{"region":"r","bucketNamePrefix":"a"}`),
		Entry("longest prefix", `{"region":"r","bucketNamePrefix":"`+strings.Repeat("a", 57)+`"}`),
		Entry("reserved start in the middle of a name", `{"region":"r","bucketName":"logs-xn--a"}`),
		Entry("name that is close to a reserved end", `{"region":"r","bucketName":"logs-plan"}`),
		Entry("prefix with a reserved end", `{"region":"r","bucketNamePrefix":"logs-an"}`),
		Entry("object lock without retention", locked),
		Entry("retention in days", `{"region":"r","bucketName":"abc","versioning":"Enabled","objectLock":{"enabled":true,"defaultRetention":{"mode":"Governance","days":36500}}}`),
		Entry("retention in years", `{"region":"r","bucketName":"abc","versioning":"Enabled","objectLock":{"enabled":true,"defaultRetention":{"mode":"Governance","years":100}}}`),
		Entry("object lock turned off", `{"region":"r","bucketName":"abc","objectLock":{"enabled":false}}`),
		Entry("tags", `{"region":"r","bucketName":"abc","tags":{"team":"data","équipe données":"a+b","empty":"","_.:/=+-@":"_.:/=+-@"}}`),
		Entry("largest tags", withTags(manyTags(50))),
	)

	DescribeTable("rejects an invalid bucket",
		func(spec, field, message string) {
			_, err := createBucketFromJSON(spec)
			Expect(apierrors.IsInvalid(err)).To(BeTrue(), "got %v", err)
			Expect(err).To(MatchError(And(ContainSubstring(field+": "), ContainSubstring(message))))
		},
		Entry("no spec", ``, "spec", "Required value"),
		Entry("no region", `{"bucketName":"abc"}`, "spec.region", "Required value"),
		Entry("empty region", `{"region":"","bucketName":"abc"}`, "spec.region", "at least 1 chars"),
		Entry("no name", `{"region":"r"}`, "spec", oneName),
		Entry("both names", `{"region":"r","bucketName":"abc","bucketNamePrefix":"abc"}`, "spec", oneName),

		Entry("short name", `{"region":"r","bucketName":"ab"}`, "spec.bucketName", "at least 3 chars"),
		Entry("long name", `{"region":"r","bucketName":"`+strings.Repeat("a", 64)+`"}`, "spec.bucketName", "may not be more than 63"),
		Entry("uppercase name", `{"region":"r","bucketName":"Audit"}`, "spec.bucketName", "should match"),
		Entry("name that ends in a hyphen", `{"region":"r","bucketName":"audit-"}`, "spec.bucketName", "should match"),
		Entry("name with a dot", `{"region":"r","bucketName":"audit.logs"}`, "spec.bucketName", "should match"),
		Entry("IP address", `{"region":"r","bucketName":"192.168.0.1"}`, "spec.bucketName", "should match"),
		Entry("prefix that starts with a hyphen", `{"region":"r","bucketNamePrefix":"-a"}`, "spec.bucketNamePrefix", "should match"),
		Entry("long prefix", `{"region":"r","bucketNamePrefix":"`+strings.Repeat("a", 58)+`"}`, "spec.bucketNamePrefix", "may not be more than 57"),

		Entry("name that starts with xn--", `{"region":"r","bucketName":"xn--logs"}`, "spec.bucketName", starts),
		Entry("name that starts with sthree-", `{"region":"r","bucketName":"sthree-logs"}`, "spec.bucketName", starts),
		Entry("name that starts with amzn-s3-demo-", `{"region":"r","bucketName":"amzn-s3-demo-logs"}`, "spec.bucketName", starts),
		Entry("prefix that starts with xn--", `{"region":"r","bucketNamePrefix":"xn--logs-"}`, "spec.bucketNamePrefix", starts),
		Entry("prefix that starts with sthree-", `{"region":"r","bucketNamePrefix":"sthree-logs-"}`, "spec.bucketNamePrefix", starts),
		Entry("prefix that starts with amzn-s3-demo-", `{"region":"r","bucketNamePrefix":"amzn-s3-demo-"}`, "spec.bucketNamePrefix", starts),
		Entry("name that ends with -s3alias", `{"region":"r","bucketName":"logs-s3alias"}`, "spec.bucketName", ends),
		Entry("name that ends with --ol-s3", `{"region":"r","bucketName":"logs--ol-s3"}`, "spec.bucketName", ends),
		Entry("name that ends with --x-s3", `{"region":"r","bucketName":"logs--x-s3"}`, "spec.bucketName", ends),
		Entry("name that ends with --table-s3", `{"region":"r","bucketName":"logs--table-s3"}`, "spec.bucketName", ends),
		Entry("name that ends with -an", `{"region":"r","bucketName":"logs-an"}`, "spec.bucketName", ends),

		Entry("unknown versioning", `{"region":"r","bucketName":"abc","versioning":"On"}`, "spec.versioning", `supported values: "Enabled", "Suspended"`),
		Entry("object lock without versioning", `{"region":"r","bucketName":"abc","objectLock":{"enabled":true}}`, "spec", needsVersion),
		Entry("object lock with suspended versioning", `{"region":"r","bucketName":"abc","versioning":"Suspended","objectLock":{"enabled":true}}`, "spec", needsVersion),

		Entry("compliance retention", `{"region":"r","bucketName":"abc","versioning":"Enabled","objectLock":{"enabled":true,"defaultRetention":{"mode":"Compliance","years":7}}}`,
			"spec.objectLock.defaultRetention.mode", `supported values: "Governance"`),
		Entry("both periods", `{"region":"r","bucketName":"abc","versioning":"Enabled","objectLock":{"enabled":true,"defaultRetention":{"mode":"Governance","days":1,"years":7}}}`,
			"spec.objectLock.defaultRetention", onePeriod),
		Entry("no period", `{"region":"r","bucketName":"abc","versioning":"Enabled","objectLock":{"enabled":true,"defaultRetention":{"mode":"Governance"}}}`,
			"spec.objectLock.defaultRetention", onePeriod),
		Entry("zero days", `{"region":"r","bucketName":"abc","versioning":"Enabled","objectLock":{"enabled":true,"defaultRetention":{"mode":"Governance","days":0}}}`,
			"spec.objectLock.defaultRetention.days", "greater than or equal to 1"),
		Entry("too many years", `{"region":"r","bucketName":"abc","versioning":"Enabled","objectLock":{"enabled":true,"defaultRetention":{"mode":"Governance","years":101}}}`,
			"spec.objectLock.defaultRetention.years", "less than or equal to 100"),
		Entry("retention without object lock", `{"region":"r","bucketName":"abc","versioning":"Enabled","objectLock":{"enabled":false,"defaultRetention":{"mode":"Governance","years":7}}}`,
			"spec.objectLock", "defaultRetention needs object lock to be enabled"),

		Entry("too many tags", withTags(manyTags(51)), "spec.tags", "must have at most 50 items"),
		Entry("empty tag key", withTags(map[string]string{"": "v"}), "spec.tags", "tag keys must have 1 to 128 characters"),
		Entry("long tag key", withTags(map[string]string{strings.Repeat("k", 129): "v"}), "spec.tags", "tag keys must have 1 to 128 characters"),
		Entry("long tag value", withTags(map[string]string{"k": strings.Repeat("v", 257)}), "spec.tags.k", "may not be more than 256"),
		Entry("reserved tag key", withTags(map[string]string{"AWS:k": "v"}), "spec.tags", "tag keys can't start with aws:"),
		Entry("character in a tag key", withTags(map[string]string{"a#": "v"}), "spec.tags", tagChars),
		Entry("character in a tag value", withTags(map[string]string{"k": "v#"}), "spec.tags", tagChars),
	)

	DescribeTable("checks changes",
		func(before, after, message string) {
			bucket, err := createBucketFromJSON(before)
			Expect(err).NotTo(HaveOccurred())

			// A JSON patch replaces the whole spec, and can't conflict with the
			// controller.
			err = k8sClient.Patch(ctx, bucket, client.RawPatch("application/json-patch+json",
				[]byte(`[{"op":"replace","path":"/spec","value":`+after+`}]`)))
			if message == "" {
				Expect(err).NotTo(HaveOccurred())
				return
			}
			Expect(apierrors.IsInvalid(err)).To(BeTrue(), "got %v", err)
			Expect(err).To(MatchError(ContainSubstring(message)))
		},
		Entry("region", `{"region":"r","bucketName":"abc"}`, `{"region":"q","bucketName":"abc"}`, "the region can't be changed"),
		Entry("exact name", `{"region":"r","bucketName":"abc"}`, `{"region":"r","bucketName":"abd"}`, "bucketName can't be changed"),
		Entry("prefix", `{"region":"r","bucketNamePrefix":"abc"}`, `{"region":"r","bucketNamePrefix":"abd"}`, "bucketNamePrefix can't be changed"),
		Entry("exact name to prefix", `{"region":"r","bucketName":"abc"}`, `{"region":"r","bucketNamePrefix":"abc"}`, "bucketName can't be changed"),
		Entry("prefix to exact name", `{"region":"r","bucketNamePrefix":"abc"}`, `{"region":"r","bucketName":"abc"}`, "bucketNamePrefix can't be changed"),

		Entry("versioning is enabled", `{"region":"r","bucketName":"abc"}`, `{"region":"r","bucketName":"abc","versioning":"Enabled"}`, ""),
		Entry("versioning is suspended", `{"region":"r","bucketName":"abc","versioning":"Enabled"}`, `{"region":"r","bucketName":"abc","versioning":"Suspended"}`, ""),
		Entry("versioning is removed", `{"region":"r","bucketName":"abc","versioning":"Enabled"}`, `{"region":"r","bucketName":"abc"}`, "versioning can't be removed; suspend it instead"),
		Entry("versioning is suspended with object lock", locked,
			`{"region":"r","bucketName":"abc","versioning":"Suspended","objectLock":{"enabled":true}}`, needsVersion),

		Entry("object lock is disabled", locked, `{"region":"r","bucketName":"abc","versioning":"Enabled","objectLock":{"enabled":false}}`, atCreation),
		Entry("object lock is removed", locked, `{"region":"r","bucketName":"abc","versioning":"Enabled"}`, atCreation),
		Entry("object lock is added", `{"region":"r","bucketName":"abc","versioning":"Enabled"}`, locked, atCreation),
		Entry("object lock stays off", `{"region":"r","bucketName":"abc"}`, `{"region":"r","bucketName":"abc","objectLock":{"enabled":false}}`, ""),

		Entry("retention is added", locked,
			`{"region":"r","bucketName":"abc","versioning":"Enabled","objectLock":{"enabled":true,"defaultRetention":{"mode":"Governance","days":90}}}`, ""),
		Entry("retention is changed",
			`{"region":"r","bucketName":"abc","versioning":"Enabled","objectLock":{"enabled":true,"defaultRetention":{"mode":"Governance","years":7}}}`,
			`{"region":"r","bucketName":"abc","versioning":"Enabled","objectLock":{"enabled":true,"defaultRetention":{"mode":"Governance","days":90}}}`, ""),
		Entry("retention is removed",
			`{"region":"r","bucketName":"abc","versioning":"Enabled","objectLock":{"enabled":true,"defaultRetention":{"mode":"Governance","years":7}}}`, locked, ""),
		Entry("tags", `{"region":"r","bucketName":"abc","tags":{"a":"b"}}`, `{"region":"r","bucketName":"abc","tags":{"a":"c","d":"e"}}`, ""),
	)

	It("accepts the sample, and metadata changes to it", func() {
		sample, err := os.ReadFile("../../../config/samples/objectstorage_v1alpha1_bucket.yaml")
		Expect(err).NotTo(HaveOccurred())
		bucket := &unstructured.Unstructured{}
		Expect(yaml.UnmarshalStrict(sample, &bucket.Object)).To(Succeed())
		Expect(k8sClient.Create(ctx, bucket, client.FieldValidation("Strict"))).To(Succeed())

		patch := func(body string) error {
			return k8sClient.Patch(ctx, bucket, client.RawPatch("application/merge-patch+json", []byte(body)))
		}
		Expect(patch(`{"metadata":{"labels":{"a":"b"},"finalizers":["` + testFinalizer + `"]}}`)).To(Succeed())
		Expect(patch(`{"metadata":{"finalizers":null}}`)).To(Succeed())
		Expect(k8sClient.Delete(ctx, bucket)).To(Succeed())
	})

	It("keeps existing buckets editable when their name is reserved later", func() {
		// A copy in another API group, so that changing it doesn't affect the
		// controller.
		const group = "later.example.com"
		raw, err := os.ReadFile("../../../config/base/crd/bases/objectstorage.datumapis.com_buckets.yaml")
		Expect(err).NotTo(HaveOccurred())
		install := func(manifest string) {
			GinkgoHelper()
			crd := &unstructured.Unstructured{}
			Expect(yaml.Unmarshal([]byte(manifest), &crd.Object)).To(Succeed())
			Expect(k8sClient.Apply(ctx, client.ApplyConfigurationFromUnstructured(crd),
				client.FieldOwner("test"), client.ForceOwnership)).To(Succeed())
			DeferCleanup(func() { Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, crd))).To(Succeed()) })
		}
		newCopy := func(field, name string) *unstructured.Unstructured {
			GinkgoHelper()
			bucket := bucketFromJSON(`{"region":"r","` + field + `":"` + name + `"}`)
			bucket.SetAPIVersion(group + "/v1alpha1")
			return bucket
		}

		before := strings.ReplaceAll(string(raw), "objectstorage.datumapis.com", group)
		install(before)
		byName, byPrefix, byEnd := newCopy("bucketName", "legacy-logs"), newCopy("bucketNamePrefix", "legacy-"), newCopy("bucketName", "logs-legacy")
		for _, bucket := range []*unstructured.Unstructured{byName, byPrefix, byEnd} {
			bucket.SetFinalizers([]string{testFinalizer})
			Eventually(func() error { return k8sClient.Create(ctx, bucket) }, 10*time.Second, 100*time.Millisecond).Should(Succeed())
		}

		after := strings.NewReplacer("['xn--'", "['legacy-', 'xn--'", "['-s3alias'", "['-legacy', '-s3alias'").Replace(before)
		Expect(strings.Count(after, "legacy")).To(Equal(3))
		install(after)
		for field, name := range map[string]string{"bucketName": "legacy-new", "bucketNamePrefix": "legacy-new"} {
			Eventually(func() error { return k8sClient.Create(ctx, newCopy(field, name), client.DryRunAll) }, 10*time.Second, 100*time.Millisecond).
				Should(MatchError(ContainSubstring(starts)))
		}
		Expect(k8sClient.Create(ctx, newCopy("bucketName", "new-legacy"), client.DryRunAll)).To(MatchError(ContainSubstring(ends)))

		for _, bucket := range []*unstructured.Unstructured{byName, byPrefix, byEnd} {
			for _, patch := range []string{`{"spec":{"tags":{"a":"b"}}}`, `{"metadata":{"finalizers":null}}`} {
				Expect(k8sClient.Patch(ctx, bucket, client.RawPatch("application/merge-patch+json", []byte(patch)))).To(Succeed())
			}
			Expect(k8sClient.Delete(ctx, bucket)).To(Succeed())
		}
	})

	It("allows the same name in two namespaces", func() {
		for _, namespace := range []string{"default", "kube-public"} {
			bucket := bucketFromJSON(`{"region":"r","bucketNamePrefix":"logs-"}`)
			bucket.SetGenerateName("")
			bucket.SetName("logs")
			bucket.SetNamespace(namespace)
			Expect(k8sClient.Create(ctx, bucket)).To(Succeed())
			DeferCleanup(func() { Expect(k8sClient.Delete(ctx, bucket)).To(Succeed()) })
		}
	})
})
