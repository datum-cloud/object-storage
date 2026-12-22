// SPDX-License-Identifier: AGPL-3.0-only

package projects

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	resourcemanagerv1alpha1 "go.miloapis.com/milo/pkg/apis/resourcemanager/v1alpha1"

	objectstoragev1alpha1 "go.datum.net/object-storage/api/objectstorage/v1alpha1"
)

const (
	pathPrefix = "/apis/resourcemanager.miloapis.com/v1alpha1/projects/"
	pathSuffix = "/control-plane/apis/objectstorage.datumapis.com/v1alpha1/objectstores/default"
)

// answer writes one project's response.
type answer func(w http.ResponseWriter, r *http.Request)

func respond(code int, body any) answer {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(body)
	}
}

func uses(class string, mutate ...func(*objectstoragev1alpha1.ObjectStore)) answer {
	store := storeOf(class)
	for _, m := range mutate {
		m(store)
	}
	return respond(http.StatusOK, store)
}

func storeOf(class string) *objectstoragev1alpha1.ObjectStore {
	store := &objectstoragev1alpha1.ObjectStore{ObjectMeta: metav1.ObjectMeta{Name: "default"}}
	store.SetGroupVersionKind(objectstoragev1alpha1.GroupVersion.WithKind("ObjectStore"))
	store.Spec.ObjectStorageClassRef.Name = class
	return store
}

// fail answers with an error the way an API server does.
func fail(err *apierrors.StatusError) answer {
	status := err.Status()
	status.TypeMeta = metav1.TypeMeta{APIVersion: "v1", Kind: "Status"}
	return respond(int(status.Code), status)
}

func noStore() answer {
	return fail(apierrors.NewNotFound(
		schema.GroupResource{Group: "objectstorage.datumapis.com", Resource: "objectstores"}, "default"))
}

func broken() answer {
	return fail(apierrors.NewServiceUnavailable("the project is down"))
}

func notServed() answer {
	return func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }
}

func hangs() answer {
	return func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }
}

func platformClient(t *testing.T, listErr error, objects ...client.Object) client.Reader {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := resourcemanagerv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := objectstoragev1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	return fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).
		WithInterceptorFuncs(interceptor.Funcs{
			Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				if listErr != nil {
					return listErr
				}
				return c.Get(ctx, key, obj, opts...)
			},
			List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				if listErr != nil {
					return listErr
				}
				return c.List(ctx, list, opts...)
			},
		}).Build()
}

// newMiloUsage returns the check for a Milo that has the given projects.
func newMiloUsage(t *testing.T, timeout time.Duration, projects map[string]answer) *ClassUsage {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, pathPrefix), pathSuffix)
		project, ok := projects[name]
		if !ok || r.Method != http.MethodGet {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		project(w, r)
	}))
	t.Cleanup(server.Close)

	// No project has a status, so none of them is ready.
	var objects []client.Object
	for name := range projects {
		objects = append(objects, &resourcemanagerv1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Name: name}})
	}
	reader, err := newProjectReader(&rest.Config{Host: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	return &ClassUsage{timeout: timeout, find: findInProjects(platformClient(t, nil, objects...), reader)}
}

func expectUser(t *testing.T, usage *ClassUsage, want string, wantErrs ...string) {
	t.Helper()
	got, err := usage.FindUser(context.Background(), "a")
	if got != want {
		t.Errorf("user = %q, want %q", got, want)
	}
	if (err != nil) != (len(wantErrs) > 0) {
		t.Fatalf("error = %v, want one with %q", err, wantErrs)
	}
	for _, text := range wantErrs {
		if !strings.Contains(err.Error(), text) {
			t.Errorf("error = %q, want it to contain %q", err, text)
		}
	}
}

func TestClassUsageInProjects(t *testing.T) {
	deleting := func(store *objectstoragev1alpha1.ObjectStore) {
		now := metav1.Now()
		store.DeletionTimestamp = &now
		store.Finalizers = []string{"example.com/cleanup"}
	}
	tests := []struct {
		name     string
		projects map[string]answer
		want     string
		errs     []string
	}{
		{name: "no projects"},
		{name: "not used", projects: map[string]answer{"p1": noStore(), "p2": uses("b")}},
		{name: "used", projects: map[string]answer{"p1": noStore(), "p2": uses("a")}, want: `project "p2"`},
		{name: "used while being deleted", projects: map[string]answer{"p1": uses("a", deleting)}, want: `project "p1"`},
		{
			name:     "a project can't be read",
			projects: map[string]answer{"p1": noStore(), "p2": broken(), "p3": broken()},
			errs:     []string{`2 of 3 projects couldn't be read, such as "p2"`, "the project is down"},
		},
		{
			name:     "a project doesn't serve object stores",
			projects: map[string]answer{"p1": notServed()},
			errs:     []string{`1 of 1 projects couldn't be read, such as "p1"`},
		},
		{name: "used, and another project can't be read", projects: map[string]answer{"p1": broken(), "p2": uses("a")}, want: `project "p2"`},
		{name: "used, and another project hangs", projects: map[string]answer{"p1": hangs(), "p2": uses("a")}, want: `project "p2"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			expectUser(t, newMiloUsage(t, 10*time.Second, tt.projects), tt.want, tt.errs...)
		})
	}
}

func TestClassUsageRunsOutOfTime(t *testing.T) {
	usage := newMiloUsage(t, 200*time.Millisecond, map[string]answer{"p1": noStore(), "p2": hangs()})
	expectUser(t, usage, "", "the check didn't finish within 200ms", `such as "p2"`)
}

func TestClassUsageFailsWhenProjectsCannotBeListed(t *testing.T) {
	usage := &ClassUsage{timeout: time.Second, find: findInProjects(platformClient(t, fmt.Errorf("no access")), nil)}
	expectUser(t, usage, "", "listing projects: no access")
}

// Each request waits until 20 run at once, so fewer would run out of time.
func TestClassUsageReads20ProjectsAtOnce(t *testing.T) {
	var (
		mu               sync.Mutex
		running, highest int
		full             = make(chan struct{})
	)
	projects := map[string]answer{}
	for i := range 60 {
		projects[fmt.Sprintf("p%d", i)] = func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			running++
			highest = max(highest, running)
			if running == 20 {
				select {
				case <-full:
				default:
					close(full)
				}
			}
			mu.Unlock()

			select {
			case <-full:
			case <-r.Context().Done():
			}
			time.Sleep(5 * time.Millisecond)

			mu.Lock()
			running--
			mu.Unlock()
			noStore()(w, r)
		}
	}
	expectUser(t, newMiloUsage(t, 10*time.Second, projects), "")
	if highest != 20 {
		t.Errorf("ran %d requests at once, want 20", highest)
	}
}

func TestClassUsageInCluster(t *testing.T) {
	inCluster := func(readErr error, objects ...client.Object) *ClassUsage {
		return &ClassUsage{timeout: time.Second, find: findInCluster(platformClient(t, readErr, objects...))}
	}
	expectUser(t, inCluster(nil), "")
	expectUser(t, inCluster(nil, storeOf("b")), "")
	expectUser(t, inCluster(nil, storeOf("a")), "the ObjectStore in this cluster")
	expectUser(t, inCluster(fmt.Errorf("no access")), "", "reading the ObjectStore: no access")
}
