// SPDX-License-Identifier: AGPL-3.0-only

package projects

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	authenticationv1 "k8s.io/api/authentication/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/client"

	resourcemanagerv1alpha1 "go.miloapis.com/milo/pkg/apis/resourcemanager/v1alpha1"

	objectstoragev1alpha1 "go.datum.net/object-storage/api/objectstorage/v1alpha1"
)

func parent(kind, name string) authenticationv1.UserInfo {
	return authenticationv1.UserInfo{Username: "customer", Extra: map[string]authenticationv1.ExtraValue{
		"iam.miloapis.com/parent-api-group": {"resourcemanager.miloapis.com"},
		"iam.miloapis.com/parent-type":      {kind},
		"iam.miloapis.com/parent-name":      {name},
	}}
}

func buckets(items ...objectstoragev1alpha1.Bucket) answer {
	list := &objectstoragev1alpha1.BucketList{Items: items}
	list.SetGroupVersionKind(objectstoragev1alpha1.GroupVersion.WithKind("BucketList"))
	return respond(http.StatusOK, list)
}

func bucketIn(namespace string) objectstoragev1alpha1.Bucket {
	return objectstoragev1alpha1.Bucket{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: "logs"}}
}

func deletingBucket() objectstoragev1alpha1.Bucket {
	bucket := bucketIn("default")
	now := metav1.Now()
	bucket.DeletionTimestamp = &now
	return bucket
}

func projectNamed(name string, deleting bool) client.Object {
	project := &resourcemanagerv1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Name: name}}
	if deleting {
		now := metav1.Now()
		project.DeletionTimestamp = &now
		project.Finalizers = []string{"example.com/cleanup"}
	}
	return project
}

// newMiloBucketUsage returns the check for a Milo whose projects answer a list
// of all their buckets. A project that isn't in lists must not be asked.
func newMiloBucketUsage(t *testing.T, timeout time.Duration, platform client.Reader, lists map[string]answer) *BucketUsage {
	t.Helper()
	const suffix = "/control-plane/apis/objectstorage.datumapis.com/v1alpha1/buckets"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		list, ok := lists[strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, pathPrefix), suffix)]
		if !ok || r.Method != http.MethodGet || r.URL.RawQuery != "limit=1" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		list(w, r)
	}))
	t.Cleanup(server.Close)

	reader, err := newProjectReader(&rest.Config{Host: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	usage := newProjectBucketUsage(platform, reader)
	usage.timeout = timeout
	return usage
}

func expectInUse(t *testing.T, usage *BucketUsage, user authenticationv1.UserInfo, want bool, wantErr string) {
	t.Helper()
	got, err := usage.StorageInUse(context.Background(), user)
	expectAnswer(t, got, err, want, wantErr)
}

func expectAnswer(t *testing.T, got bool, err error, want bool, wantErr string) {
	t.Helper()
	if got != want {
		t.Errorf("in use = %t, want %t", got, want)
	}
	if wantErr == "" && err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if wantErr != "" && (err == nil || !strings.Contains(err.Error(), wantErr)) {
		t.Errorf("error = %v, want one with %q", err, wantErr)
	}
}

func TestBucketUsageInProject(t *testing.T) {
	const unknownProject = "the request doesn't say which project it is for"
	p1 := parent("Project", "p1")
	tests := []struct {
		name     string
		user     authenticationv1.UserInfo
		deleting bool
		lists    map[string]answer
		want     bool
		err      string
	}{
		{name: "no buckets", user: p1, lists: map[string]answer{"p1": buckets()}},
		{name: "a bucket in some namespace", user: p1, lists: map[string]answer{"p1": buckets(bucketIn("team-a"))}, want: true},
		{name: "a bucket that is being deleted", user: p1, lists: map[string]answer{"p1": buckets(deletingBucket())}, want: true},
		{name: "a bucket in another project", user: p1, lists: map[string]answer{"p1": buckets(), "p2": buckets(bucketIn("default"))}},
		// The project isn't asked at all, so it can't hold up its own deletion.
		{name: "the project is being deleted", user: p1, deleting: true},

		{name: "no parent", err: unknownProject},
		{name: "the parent is an organization", user: parent("Organization", "p1"), err: unknownProject},
		{name: "the parent has no name", user: parent("Project", ""), err: unknownProject},
		{name: "the project doesn't exist", user: parent("Project", "gone"), err: `reading project "gone"`},
		{name: "buckets aren't served", user: p1, lists: map[string]answer{"p1": notServed()}, err: `listing buckets in project "p1"`},
		{name: "the project is down", user: p1, lists: map[string]answer{"p1": broken()}, err: "the project is down"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			platform := platformClient(t, nil, projectNamed("p1", tt.deleting), projectNamed("p2", false))
			expectInUse(t, newMiloBucketUsage(t, 10*time.Second, platform, tt.lists), tt.user, tt.want, tt.err)
		})
	}
}

func TestBucketUsageByProject(t *testing.T) {
	tests := []struct {
		name     string
		project  string
		deleting bool
		readErr  error
		lists    map[string]answer
		want     bool
		err      string
	}{
		{name: "no buckets", project: "p1", lists: map[string]answer{"p1": buckets()}},
		{name: "a bucket", project: "p1", lists: map[string]answer{"p1": buckets(bucketIn("team-a"))}, want: true},
		{name: "a bucket that is being deleted", project: "p1", lists: map[string]answer{"p1": buckets(deletingBucket())}, want: true},
		{name: "the project is being deleted", project: "p1", deleting: true},
		{name: "the project is gone", project: "gone"},

		{name: "the project's record can't be read", project: "p1", readErr: errors.New("no access"), err: `reading project "p1": no access`},
		// Also a 404, but it doesn't mean that the project is gone.
		{name: "buckets aren't served", project: "p1", lists: map[string]answer{"p1": notServed()}, err: `listing buckets in project "p1"`},
		{name: "the project is down", project: "p1", lists: map[string]answer{"p1": broken()}, err: "the project is down"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			platform := platformClient(t, tt.readErr, projectNamed("p1", tt.deleting))
			got, err := newMiloBucketUsage(t, 10*time.Second, platform, tt.lists).StorageInUseByProject(context.Background(), tt.project)
			expectAnswer(t, got, err, tt.want, tt.err)
		})
	}
}

func TestBucketUsageFailsWhenTheProjectCannotBeRead(t *testing.T) {
	usage := newMiloBucketUsage(t, 10*time.Second, platformClient(t, errors.New("no access")), nil)
	expectInUse(t, usage, parent("Project", "p1"), false, `reading project "p1": no access`)
}

func TestBucketUsageRunsOutOfTime(t *testing.T) {
	usage := newMiloBucketUsage(t, 200*time.Millisecond, platformClient(t, nil, projectNamed("p1", false)), map[string]answer{"p1": hangs()})
	expectInUse(t, usage, parent("Project", "p1"), false, "the check didn't finish within 200ms")
}

func TestBucketUsageInCluster(t *testing.T) {
	inCluster := func(readErr error, objects ...client.Object) *BucketUsage {
		return newClusterBucketUsage(platformClient(t, readErr, objects...))
	}
	bucket := bucketIn("team-a")
	// Requests name no project in this mode.
	expectInUse(t, inCluster(nil), authenticationv1.UserInfo{}, false, "")
	expectInUse(t, inCluster(nil, &bucket), authenticationv1.UserInfo{}, true, "")
	expectInUse(t, inCluster(errors.New("no access")), authenticationv1.UserInfo{}, false, "listing buckets: no access")

	// The project's name makes no difference in this mode.
	got, err := inCluster(nil, &bucket).StorageInUseByProject(context.Background(), "e2e-single-cluster")
	expectAnswer(t, got, err, true, "")
	got, err = inCluster(nil).StorageInUseByProject(context.Background(), "e2e-single-cluster")
	expectAnswer(t, got, err, false, "")
}
