// SPDX-License-Identifier: AGPL-3.0-only

package projects

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/serializer"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/manager"

	resourcemanagerv1alpha1 "go.miloapis.com/milo/pkg/apis/resourcemanager/v1alpha1"

	objectstoragev1alpha1 "go.datum.net/object-storage/api/objectstorage/v1alpha1"
	"go.datum.net/object-storage/internal/config"
)

const (
	// classUsageTimeout ends the check before the webhook's own 30s timeout, so
	// the caller gets a message that says what happened.
	classUsageTimeout = 25 * time.Second

	// classUsageRequests is how many projects are read at once.
	classUsageRequests = 20
)

// ClassUsage finds out whether any project's ObjectStore uses a class. It reads
// everything live, so it works on every replica and never misses a project that
// the operator isn't connected to.
type ClassUsage struct {
	timeout time.Duration
	find    func(ctx context.Context, className string) (string, error)
}

// NewClassUsage returns the check for the given mode.
func NewClassUsage(mgr manager.Manager, mode config.DiscoveryMode) (*ClassUsage, error) {
	switch mode {
	case config.DiscoveryModeSingle:
		return &ClassUsage{timeout: classUsageTimeout, find: findInCluster(mgr.GetAPIReader())}, nil
	case config.DiscoveryModeMilo:
		projects, err := newProjectReader(mgr.GetConfig())
		if err != nil {
			return nil, err
		}
		return &ClassUsage{timeout: classUsageTimeout, find: findInProjects(mgr.GetAPIReader(), projects)}, nil
	default:
		return nil, fmt.Errorf("unknown discovery mode %q", mode)
	}
}

// FindUser returns who uses the class, such as `project "a"`, or an empty
// string when nobody does. It returns an error when it can't be sure that
// nobody does.
func (u *ClassUsage) FindUser(ctx context.Context, className string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, u.timeout)
	defer cancel()

	user, err := u.find(ctx, className)
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "", fmt.Errorf("the check didn't finish within %s: %w", u.timeout, err)
	}
	return user, err
}

func findInCluster(reader client.Reader) func(context.Context, string) (string, error) {
	return func(ctx context.Context, className string) (string, error) {
		var store objectstoragev1alpha1.ObjectStore
		err := reader.Get(ctx, client.ObjectKey{Name: objectstoragev1alpha1.ObjectStoreName}, &store)
		if apierrors.IsNotFound(err) {
			return "", nil
		}
		if err != nil {
			return "", fmt.Errorf("reading the ObjectStore: %w", err)
		}
		if store.Spec.ObjectStorageClassRef.Name != className {
			return "", nil
		}
		return "the ObjectStore in this cluster", nil
	}
}

// findInProjects reads the ObjectStore of every project, ready or not, because
// one that isn't ready can still have one.
func findInProjects(platform client.Reader, projects *projectReader) func(context.Context, string) (string, error) {
	return func(ctx context.Context, className string) (string, error) {
		var list metav1.PartialObjectMetadataList
		list.SetGroupVersionKind(resourcemanagerv1alpha1.GroupVersion.WithKind("ProjectList"))
		if err := platform.List(ctx, &list); err != nil {
			return "", fmt.Errorf("listing projects: %w", err)
		}

		// Finding a user settles the question, so it stops the other reads.
		ctx, stop := context.WithCancel(ctx)
		defer stop()

		type failure struct {
			project string
			err     error
		}
		var (
			mu       sync.Mutex
			user     string
			failures []failure
			workers  sync.WaitGroup
			queue    = make(chan string)
		)
		for range min(classUsageRequests, len(list.Items)) {
			workers.Go(func() {
				for project := range queue {
					used, err := projects.usesClass(ctx, project, className)
					mu.Lock()
					switch {
					case used:
						user = project
						stop()
					case err != nil:
						failures = append(failures, failure{project, err})
					}
					mu.Unlock()
				}
			})
		}
		for i := range list.Items {
			queue <- list.Items[i].Name
		}
		close(queue)
		workers.Wait()

		if user != "" {
			return fmt.Sprintf("project %q", user), nil
		}
		if len(failures) > 0 {
			first := slices.MinFunc(failures, func(a, b failure) int { return cmp.Compare(a.project, b.project) })
			return "", fmt.Errorf("%d of %d projects couldn't be read, such as %q: %w",
				len(failures), len(list.Items), first.project, first.err)
		}
		return "", nil
	}
}

// projectReader reads object storage resources through Milo's address for each
// project. One client serves them all, because only the path differs.
type projectReader struct {
	client rest.Interface
}

func newProjectReader(platform *rest.Config) (*projectReader, error) {
	scheme, err := objectStorageScheme()
	if err != nil {
		return nil, err
	}
	cfg := rest.CopyConfig(platform)
	cfg.APIPath = "/apis"
	cfg.GroupVersion = &objectstoragev1alpha1.GroupVersion
	cfg.NegotiatedSerializer = serializer.NewCodecFactory(scheme).WithoutConversion()
	// classUsageRequests limits the load of a class check instead. A bucket check
	// makes one request.
	cfg.QPS = -1

	restClient, err := rest.RESTClientFor(cfg)
	if err != nil {
		return nil, fmt.Errorf("creating project client: %w", err)
	}
	return &projectReader{client: restClient}, nil
}

func (r *projectReader) usesClass(ctx context.Context, project, className string) (bool, error) {
	var store objectstoragev1alpha1.ObjectStore
	err := r.get(project, "objectstores", objectstoragev1alpha1.ObjectStoreName).Do(ctx).Into(&store)
	if isObjectStoreNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return store.Spec.ObjectStorageClassRef.Name == className, nil
}

// hasBuckets reports whether the project has a Bucket in any namespace. A
// project without buckets answers with an empty list, so every error, even a
// 404, means that it isn't known.
func (r *projectReader) hasBuckets(ctx context.Context, project string) (bool, error) {
	var buckets objectstoragev1alpha1.BucketList
	if err := r.get(project, "buckets").Param("limit", "1").Do(ctx).Into(&buckets); err != nil {
		return false, err
	}
	return len(buckets.Items) > 0, nil
}

// get builds a request for a path under our API in the project.
func (r *projectReader) get(project string, path ...string) *rest.Request {
	return r.client.Get().AbsPath(append([]string{
		"/apis", resourcemanagerv1alpha1.GroupVersion.String(), "projects", project, "control-plane",
		"apis", objectstoragev1alpha1.GroupVersion.String(),
	}, path...)...)
}

// isObjectStoreNotFound reports whether the project answered that it has no
// ObjectStore. Any other 404, such as one for a path that isn't served, says
// nothing about the project, so it must not count as "not used".
func isObjectStoreNotFound(err error) bool {
	var status apierrors.APIStatus
	if !apierrors.IsNotFound(err) || !errors.As(err, &status) {
		return false
	}
	details := status.Status().Details
	return details != nil && details.Kind == "objectstores" && details.Name == objectstoragev1alpha1.ObjectStoreName
}
