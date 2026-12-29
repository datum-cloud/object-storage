// SPDX-License-Identifier: AGPL-3.0-only

package projects

import (
	"context"
	"errors"
	"fmt"
	"time"

	authenticationv1 "k8s.io/api/authentication/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/manager"

	iamv1alpha1 "go.miloapis.com/milo/pkg/apis/iam/v1alpha1"
	resourcemanagerv1alpha1 "go.miloapis.com/milo/pkg/apis/resourcemanager/v1alpha1"

	objectstoragev1alpha1 "go.datum.net/object-storage/api/objectstorage/v1alpha1"
	"go.datum.net/object-storage/internal/config"
)

// bucketUsageTimeout ends the check before the webhooks' own 10s timeout, so
// the caller gets a message that says what happened.
const bucketUsageTimeout = 8 * time.Second

// BucketUsage finds out whether a project's storage must be kept, because the
// project still has buckets. It reads everything live, so it works on every
// replica and before the operator has connected to the project.
type BucketUsage struct {
	timeout time.Duration
	// projectOf returns the name of the project that a request is for.
	projectOf func(user authenticationv1.UserInfo) (string, error)
	// inUse returns errProjectGone when the project doesn't exist.
	inUse func(ctx context.Context, project string) (bool, error)
}

var errProjectGone = errors.New("the project doesn't exist")

// NewBucketUsage returns the check for the given mode.
func NewBucketUsage(mgr manager.Manager, mode config.DiscoveryMode) (*BucketUsage, error) {
	switch mode {
	case config.DiscoveryModeSingle:
		return newClusterBucketUsage(mgr.GetAPIReader()), nil
	case config.DiscoveryModeMilo:
		projects, err := newProjectReader(mgr.GetConfig())
		if err != nil {
			return nil, err
		}
		return newProjectBucketUsage(mgr.GetAPIReader(), projects), nil
	default:
		return nil, fmt.Errorf("unknown discovery mode %q", mode)
	}
}

// newClusterBucketUsage ignores which project is asked for, because there is
// only one cluster in single mode, and requests name no project.
func newClusterBucketUsage(reader client.Reader) *BucketUsage {
	return &BucketUsage{
		timeout:   bucketUsageTimeout,
		projectOf: func(authenticationv1.UserInfo) (string, error) { return "", nil },
		inUse:     bucketsInCluster(reader),
	}
}

func newProjectBucketUsage(platform client.Reader, projects *projectReader) *BucketUsage {
	return &BucketUsage{timeout: bucketUsageTimeout, projectOf: projectOf, inUse: bucketsInProject(platform, projects)}
}

// StorageInUse reports whether the project that an admission request is for has
// a Bucket, including one that is being deleted. It is false when the project
// itself is being deleted, because then everything in it must go. The user is
// the one in the request.
//
// It returns an error when it can't be sure.
func (u *BucketUsage) StorageInUse(ctx context.Context, user authenticationv1.UserInfo) (bool, error) {
	project, err := u.projectOf(user)
	if err != nil {
		return false, err
	}
	return u.check(ctx, project)
}

// StorageInUseByProject is StorageInUse for a request that is about another
// project than the one it's for. It is also false when that project doesn't
// exist, because then there is nothing left to keep.
func (u *BucketUsage) StorageInUseByProject(ctx context.Context, project string) (bool, error) {
	inUse, err := u.check(ctx, project)
	if errors.Is(err, errProjectGone) {
		return false, nil
	}
	return inUse, err
}

func (u *BucketUsage) check(ctx context.Context, project string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, u.timeout)
	defer cancel()

	inUse, err := u.inUse(ctx, project)
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return false, fmt.Errorf("the check didn't finish within %s: %w", u.timeout, err)
	}
	return inUse, err
}

func bucketsInCluster(reader client.Reader) func(context.Context, string) (bool, error) {
	return func(ctx context.Context, _ string) (bool, error) {
		var buckets objectstoragev1alpha1.BucketList
		if err := reader.List(ctx, &buckets, client.Limit(1)); err != nil {
			return false, fmt.Errorf("listing buckets: %w", err)
		}
		return len(buckets.Items) > 0, nil
	}
}

func bucketsInProject(platform client.Reader, projects *projectReader) func(context.Context, string) (bool, error) {
	return func(ctx context.Context, name string) (bool, error) {
		// Only the platform's record says that the project is being deleted.
		// Anything in the project itself could be changed by its users.
		var project metav1.PartialObjectMetadata
		project.SetGroupVersionKind(resourcemanagerv1alpha1.GroupVersion.WithKind("Project"))
		if err := platform.Get(ctx, client.ObjectKey{Name: name}, &project); apierrors.IsNotFound(err) {
			return false, fmt.Errorf("reading project %q: %w", name, errProjectGone)
		} else if err != nil {
			return false, fmt.Errorf("reading project %q: %w", name, err)
		}
		if !project.DeletionTimestamp.IsZero() {
			return false, nil
		}

		hasBuckets, err := projects.hasBuckets(ctx, name)
		if err != nil {
			return false, fmt.Errorf("listing buckets in project %q: %w", name, err)
		}
		return hasBuckets, nil
	}
}

// projectOf returns the project that a request is for. Milo adds it to the user
// of every request to a project's control plane, whoever sends it.
func projectOf(user authenticationv1.UserInfo) (string, error) {
	kind, name := user.Extra[iamv1alpha1.ParentKindExtraKey], user.Extra[iamv1alpha1.ParentNameExtraKey]
	if len(kind) != 1 || kind[0] != "Project" || len(name) != 1 || name[0] == "" {
		return "", errors.New("the request doesn't say which project it is for")
	}
	return name[0], nil
}
