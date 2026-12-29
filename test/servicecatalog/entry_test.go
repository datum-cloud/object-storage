// SPDX-License-Identifier: AGPL-3.0-only

// Package servicecatalog checks Object Storage's entry in the service catalog.
// Some edits to it make the catalog delete every project's ObjectStore, and the
// provider then erases the data.
package servicecatalog

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"

	objectstoragev1alpha1 "go.datum.net/object-storage/api/objectstorage/v1alpha1"
)

const (
	entryDir = "../../config/components/service-catalog"
	crdDir   = "../../config/base/crd/bases"

	storeCRDFile  = "objectstorage.datumapis.com_objectstores.yaml"
	bucketCRDFile = "objectstorage.datumapis.com_buckets.yaml"

	serviceFile       = "service.yaml"
	configurationFile = "service-configuration.yaml"

	entryName       = "objectstorage-datumapis-com"
	serviceName     = "objectstorage.datumapis.com"
	producerProject = "datum-cloud"
	declarationName = "object-store"

	pruneAnnotation = "kustomize.toolkit.fluxcd.io/prune"

	guide = `See "What deletes object stores" in docs/object-stores.md.`
)

// entry is everything that keeps projects' ObjectStores and Buckets in place.
type entry struct {
	kustomization, service, configuration, storeCRD, bucketCRD map[string]any
}

// problems returns a message for each thing in the entry that would delete
// projects' ObjectStores, or that leaves them unprotected.
func (e entry) problems() []string {
	var out []string
	deletesAll := func(format string, args ...any) {
		out = append(out, fmt.Sprintf(format, args...)+": this deletes every project's data. "+guide)
	}
	stopsSetup := func(format string, args ...any) {
		out = append(out, fmt.Sprintf(format, args...)+": new projects can't set up Object Storage. "+guide)
	}
	mustEqual := func(report func(string, ...any), object map[string]any, what, want string, path ...string) {
		if got, _, _ := unstructured.NestedString(object, path...); got != want {
			report("%s %s is %q, not %q", what, strings.Join(path, "."), got, want)
		}
	}

	files, _, _ := unstructured.NestedStringSlice(e.kustomization, "resources")
	if !slices.Contains(files, serviceFile) {
		deletesAll("the kustomization doesn't list %s", serviceFile)
	}
	if !slices.Contains(files, configurationFile) {
		stopsSetup("the kustomization doesn't list %s", configurationFile)
	}

	for _, protected := range []struct {
		what   string
		object map[string]any
	}{
		{"Service", e.service},
		{"ServiceConfiguration", e.configuration},
		{"ObjectStore CRD", e.storeCRD},
		{"Bucket CRD", e.bucketCRD},
	} {
		annotations, _, _ := unstructured.NestedStringMap(protected.object, "metadata", "annotations")
		if annotations[pruneAnnotation] != "disabled" {
			out = append(out, fmt.Sprintf(
				"the %s doesn't have the annotation %s: disabled, so Flux deletes it if it disappears from Git. That can delete every project's data. %s",
				protected.what, pruneAnnotation, guide))
		}
	}

	mustEqual(deletesAll, e.service, "Service", entryName, "metadata", "name")
	mustEqual(deletesAll, e.service, "Service", serviceName, "spec", "serviceName")
	mustEqual(deletesAll, e.service, "Service", producerProject, "spec", "owner", "producerProjectRef", "name")
	mustEqual(deletesAll, e.service, "Service", "Published", "spec", "phase")
	if mode, _, _ := unstructured.NestedString(e.service, "spec", "enablementPolicy", "mode"); mode != "SelfService" {
		out = append(out, fmt.Sprintf(
			"Service spec.enablementPolicy.mode is %q, not \"SelfService\": this deletes the data of projects that already use the service, because none of them has an approval. %s",
			mode, guide))
	}

	mustEqual(stopsSetup, e.configuration, "ServiceConfiguration", entryName, "metadata", "name")
	mustEqual(stopsSetup, e.configuration, "ServiceConfiguration", entryName, "spec", "serviceRef", "name")
	mustEqual(stopsSetup, e.configuration, "ServiceConfiguration", "Published", "spec", "phase")

	objects, found := declaredObjects(e.configuration)
	if !found {
		deletesAll("the ServiceConfiguration doesn't declare the %q resource", declarationName)
		return out
	}
	if len(objects) != 1 || !isDefaultObjectStore(objects[0]) {
		deletesAll("the %q resource must contain only the ObjectStore %q, with an empty spec",
			declarationName, objectstoragev1alpha1.ObjectStoreName)
	}
	return out
}

// declaredObjects returns the objects of the object-store declaration, and
// whether there is one.
func declaredObjects(configuration map[string]any) ([]any, bool) {
	resources, _, _ := unstructured.NestedSlice(configuration, "spec", "provisioning", "resources")
	for _, r := range resources {
		if resource, ok := r.(map[string]any); ok && resource["name"] == declarationName {
			objects, _ := resource["objects"].([]any)
			return objects, true
		}
	}
	return nil, false
}

func isDefaultObjectStore(object any) bool {
	content, ok := object.(map[string]any)
	if !ok {
		return false
	}
	u := unstructured.Unstructured{Object: content}
	spec, hasSpec := content["spec"].(map[string]any)
	return u.GroupVersionKind() == objectstoragev1alpha1.GroupVersion.WithKind("ObjectStore") &&
		u.GetName() == objectstoragev1alpha1.ObjectStoreName &&
		hasSpec && len(spec) == 0
}

func loadEntry(t *testing.T) entry {
	t.Helper()
	load := func(path string) map[string]any {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("Removing this file can delete every project's data. %s\n%v", guide, err)
		}
		var object map[string]any
		if err := yaml.Unmarshal(data, &object); err != nil {
			t.Fatalf("parsing %s: %v", path, err)
		}
		return object
	}
	return entry{
		kustomization: load(filepath.Join(entryDir, "kustomization.yaml")),
		service:       load(filepath.Join(entryDir, serviceFile)),
		configuration: load(filepath.Join(entryDir, configurationFile)),
		storeCRD:      load(filepath.Join(crdDir, storeCRDFile)),
		bucketCRD:     load(filepath.Join(crdDir, bucketCRDFile)),
	}
}

// TestEntryKeepsProjectStorage fails when a change to the catalog entry would
// delete projects' ObjectStores. If you are retiring Object Storage on purpose,
// change this test in the same pull request.
func TestEntryKeepsProjectStorage(t *testing.T) {
	for _, problem := range loadEntry(t).problems() {
		t.Error(problem)
	}
}

// TestProblems makes one edit to the real entry in each case.
func TestProblems(t *testing.T) {
	const (
		deletesAll = "this deletes every project's data"
		stopsSetup = "new projects can't set up Object Storage"
	)

	set := func(object map[string]any, value any, path ...string) {
		if err := unstructured.SetNestedField(object, value, path...); err != nil {
			t.Fatal(err)
		}
	}
	unprotect := func(object map[string]any) {
		unstructured.RemoveNestedField(object, "metadata", "annotations", pruneAnnotation)
	}
	declaration := func(e entry) map[string]any {
		return e.configuration["spec"].(map[string]any)["provisioning"].(map[string]any)["resources"].([]any)[0].(map[string]any)
	}
	store := func(e entry) map[string]any {
		return declaration(e)["objects"].([]any)[0].(map[string]any)
	}

	tests := []struct {
		name string
		edit func(e entry)
		// want is what the only problem must contain. Empty means no problem.
		want []string
	}{
		{"display name and description change", func(e entry) {
			set(e.service, "Storage", "spec", "displayName")
			set(e.service, "Something else.", "spec", "description")
		}, nil},
		{"another resource is declared", func(e entry) {
			provisioning := e.configuration["spec"].(map[string]any)["provisioning"].(map[string]any)
			provisioning["resources"] = append(provisioning["resources"].([]any), map[string]any{"name": "other"})
		}, nil},

		{"service without protection", func(e entry) { unprotect(e.service) }, []string{"the Service doesn't have", "every project's data"}},
		{"configuration without protection", func(e entry) { unprotect(e.configuration) }, []string{"the ServiceConfiguration doesn't have", "every project's data"}},
		{"ObjectStore CRD without protection", func(e entry) { unprotect(e.storeCRD) }, []string{"the ObjectStore CRD doesn't have", "every project's data"}},
		{"Bucket CRD without protection", func(e entry) { unprotect(e.bucketCRD) }, []string{"the Bucket CRD doesn't have", "every project's data"}},
		{"protection turned off", func(e entry) {
			set(e.service, "enabled", "metadata", "annotations", pruneAnnotation)
		}, []string{"the Service doesn't have"}},

		{"service is a draft", func(e entry) { set(e.service, "Draft", "spec", "phase") }, []string{`Service spec.phase is "Draft"`, deletesAll}},
		{"service is deprecated", func(e entry) { set(e.service, "Deprecated", "spec", "phase") }, []string{`Service spec.phase is "Deprecated"`, deletesAll}},
		{"service is retired", func(e entry) { set(e.service, "Retired", "spec", "phase") }, []string{`Service spec.phase is "Retired"`, deletesAll}},
		{"configuration is deprecated", func(e entry) { set(e.configuration, "Deprecated", "spec", "phase") }, []string{`ServiceConfiguration spec.phase is "Deprecated"`, stopsSetup}},
		{"approval becomes required", func(e entry) {
			set(e.service, "GatedByProvider", "spec", "enablementPolicy", "mode")
		}, []string{`"GatedByProvider"`, "deletes the data of projects that already use the service"}},
		{"service is renamed", func(e entry) { set(e.service, "storage", "metadata", "name") }, []string{`Service metadata.name is "storage"`, deletesAll}},

		{"provisioning is removed", func(e entry) {
			unstructured.RemoveNestedField(e.configuration, "spec", "provisioning")
		}, []string{`doesn't declare the "object-store" resource`, deletesAll}},
		{"declaration is renamed", func(e entry) { declaration(e)["name"] = "store" }, []string{`doesn't declare the "object-store" resource`, deletesAll}},
		{"declaration is empty", func(e entry) { declaration(e)["objects"] = []any{} }, []string{"must contain only the ObjectStore", deletesAll}},
		{"object store is renamed", func(e entry) { set(store(e), "main", "metadata", "name") }, []string{"must contain only the ObjectStore", deletesAll}},
		{"object store has another kind", func(e entry) { store(e)["kind"] = "Bucket" }, []string{"must contain only the ObjectStore", deletesAll}},
		{"object store names a class", func(e entry) {
			set(store(e), "standard", "spec", "objectStorageClassRef", "name")
		}, []string{"must contain only the ObjectStore"}},
		{"object store has no spec", func(e entry) { delete(store(e), "spec") }, []string{"must contain only the ObjectStore"}},
		{"second object store", func(e entry) {
			declaration(e)["objects"] = append(declaration(e)["objects"].([]any), store(e))
		}, []string{"must contain only the ObjectStore"}},

		{"service isn't deployed", func(e entry) {
			e.kustomization["resources"] = []any{configurationFile}
		}, []string{"doesn't list service.yaml", deletesAll}},
		{"configuration isn't deployed", func(e entry) {
			e.kustomization["resources"] = []any{serviceFile}
		}, []string{"doesn't list service-configuration.yaml", stopsSetup}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := loadEntry(t)
			tt.edit(e)
			got := e.problems()

			if len(tt.want) == 0 {
				if len(got) > 0 {
					t.Fatalf("got problems %q, want none", got)
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("got %d problems %q, want 1", len(got), got)
			}
			for _, want := range tt.want {
				if !strings.Contains(got[0], want) {
					t.Errorf("problem %q doesn't contain %q", got[0], want)
				}
			}
		})
	}
}
