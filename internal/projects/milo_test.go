// SPDX-License-Identifier: AGPL-3.0-only

package projects_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	. "github.com/onsi/gomega"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/webhook"

	iamv1alpha1 "go.miloapis.com/milo/pkg/apis/iam/v1alpha1"
	resourcemanagerv1alpha1 "go.miloapis.com/milo/pkg/apis/resourcemanager/v1alpha1"
	servicesv1alpha1 "go.miloapis.com/service-catalog/api/v1alpha1"

	objectstoragev1alpha1 "go.datum.net/object-storage/api/objectstorage/v1alpha1"
	"go.datum.net/object-storage/internal/config"
	objectstoragecontroller "go.datum.net/object-storage/internal/controller/objectstorage"
	"go.datum.net/object-storage/internal/projects"
	objectstoragewebhookv1alpha1 "go.datum.net/object-storage/internal/webhook/objectstorage/v1alpha1"
	serviceswebhookv1alpha1 "go.datum.net/object-storage/internal/webhook/services/v1alpha1"
)

const (
	entitlementWebhookPath = "../../config/base/webhook/serviceentitlement.yaml"
	consumerWebhookPath    = "../../config/base/webhook/serviceconsumer.yaml"

	crdPath     = "../../config/base/crd/bases"
	webhookPath = "../../config/base/webhook/manifests.yaml"
	projectPath = "/apis/resourcemanager.miloapis.com/v1alpha1/projects/"
)

// controlPlane is one real API server.
type controlPlane struct {
	env    *envtest.Environment
	config *rest.Config
	client client.Client
	down   atomic.Bool
}

// TestMilo runs the operator's parts in Milo mode. The platform and each of two
// projects are separate API servers, behind a proxy that serves them at Milo's
// paths. The test itself talks to each server directly.
func TestMilo(t *testing.T) {
	g := NewWithT(t)
	logf.SetLogger(zap.New(zap.WriteTo(t.Output())))
	ctx := context.Background()

	scheme := runtime.NewScheme()
	g.Expect(clientgoscheme.AddToScheme(scheme)).To(Succeed())
	g.Expect(objectstoragev1alpha1.AddToScheme(scheme)).To(Succeed())
	g.Expect(resourcemanagerv1alpha1.AddToScheme(scheme)).To(Succeed())
	g.Expect(servicesv1alpha1.AddToScheme(scheme)).To(Succeed())

	projectCRD := fileInModule(g, "go.miloapis.com/milo",
		"config/crd/bases/resourcemanager/resourcemanager.miloapis.com_projects.yaml")
	entitlementCRD := fileInModule(g, "go.miloapis.com/service-catalog",
		"config/base/crd/bases/services.miloapis.com_serviceentitlements.yaml")
	consumerCRD := fileInModule(g, "go.miloapis.com/service-catalog",
		"config/base/crd/bases/services.miloapis.com_serviceconsumers.yaml")

	platform := &controlPlane{env: &envtest.Environment{
		CRDDirectoryPaths:     []string{crdPath, projectCRD},
		WebhookInstallOptions: envtest.WebhookInstallOptions{Paths: []string{webhookPath, entitlementWebhookPath, consumerWebhookPath}},
	}}
	one := &controlPlane{env: &envtest.Environment{CRDDirectoryPaths: []string{crdPath, entitlementCRD}}}
	two := &controlPlane{env: &envtest.Environment{CRDDirectoryPaths: []string{crdPath, entitlementCRD}}}
	// The project that owns the service has the ServiceConsumers. The platform
	// has no record of it here, so a check of the wrong project fails.
	owner := &controlPlane{env: &envtest.Environment{CRDDirectoryPaths: []string{crdPath, consumerCRD}}}
	startAll(t, scheme, platform, one, two, owner)
	owner.client = clientInProject(g, owner, "datum-cloud")
	one.client = clientInProject(g, one, "one")
	two.client = clientInProject(g, two, "two")

	// Milo serves the class API in projects too. A class there must be ignored.
	// It is created before the webhooks are installed, which would refuse it.
	g.Expect(one.client.Create(ctx, newClass("0-in-project"))).To(Succeed())
	for _, project := range []*controlPlane{one, two, owner} {
		installWebhooks(ctx, g, platform, project)
	}

	proxy := httptest.NewServer(newMiloProxy(t, platform, map[string]*controlPlane{"one": one, "two": two}))
	defer proxy.Close()

	webhooks := platform.env.WebhookInstallOptions
	mgr, err := ctrl.NewManager(&rest.Config{Host: proxy.URL}, ctrl.Options{
		Scheme:  scheme,
		Metrics: metricsserver.Options{BindAddress: "0"},
		WebhookServer: webhook.NewServer(webhook.Options{
			Host: webhooks.LocalServingHost, Port: webhooks.LocalServingPort, CertDir: webhooks.LocalServingCertDir,
		}),
	})
	g.Expect(err).NotTo(HaveOccurred())
	projectMgr, err := projects.NewManager(mgr, config.DiscoveryModeMilo)
	g.Expect(err).NotTo(HaveOccurred())
	usage, err := projects.NewClassUsage(mgr, config.DiscoveryModeMilo)
	g.Expect(err).NotTo(HaveOccurred())
	bucketUsage, err := projects.NewBucketUsage(mgr, config.DiscoveryModeMilo)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect((&objectstoragecontroller.ObjectStoreReconciler{}).SetupWithManager(projectMgr)).To(Succeed())
	g.Expect((&objectstoragecontroller.BucketReconciler{}).SetupWithManager(projectMgr)).To(Succeed())
	g.Expect(objectstoragewebhookv1alpha1.SetupObjectStorageClassWebhookWithManager(mgr, usage)).To(Succeed())
	g.Expect(objectstoragewebhookv1alpha1.SetupObjectStoreWebhookWithManager(mgr, bucketUsage)).To(Succeed())
	serviceswebhookv1alpha1.SetupServiceEntitlementWebhookWithManager(mgr, bucketUsage)
	serviceswebhookv1alpha1.SetupServiceConsumerWebhookWithManager(mgr, bucketUsage)

	managerCtx, cancel := context.WithCancel(ctx)
	stopped := make(chan error, 1)
	go func() { stopped <- projectMgr.Start(managerCtx) }()
	stop := sync.OnceFunc(func() {
		cancel()
		select {
		case err := <-stopped:
			if err != nil {
				t.Errorf("running manager: %v", err)
			}
		case <-time.After(20 * time.Second):
			t.Error("the manager didn't stop")
		}
	})
	defer stop()
	g.Eventually(func() error { return mgr.GetWebhookServer().StartedChecker()(nil) }, 10*time.Second, 50*time.Millisecond).Should(Succeed())

	g.Expect(platform.client.Create(ctx, newClass("a"))).To(Succeed())

	// The first project gets the platform's default class and its own Ready.
	createProject(ctx, g, platform, "one")
	g.Expect(one.client.Create(ctx, newStore())).To(Succeed())
	g.Expect(getStore(ctx, g, one).Spec.ObjectStorageClassRef.Name).To(Equal("a"))
	expectReady(ctx, t, one, "Pending")
	reportProviderReady(ctx, g, one, metav1.ConditionTrue, "Ready")
	expectReady(ctx, t, one, "Ready")

	// The second project is added later and can't be reached at first. Its
	// ObjectStore can still be created, and the first project keeps working.
	two.down.Store(true)
	createProject(ctx, g, platform, "two")
	g.Expect(two.client.Create(ctx, newStore())).To(Succeed())
	g.Expect(getStore(ctx, g, two).Spec.ObjectStorageClassRef.Name).To(Equal("a"))
	reportProviderReady(ctx, g, one, metav1.ConditionFalse, "Failing")
	expectReady(ctx, t, one, "Failing")
	g.Expect(getStore(ctx, g, two).Status.Conditions).To(BeEmpty())

	// It is picked up once it answers, without a restart.
	two.down.Store(false)
	expectReady(ctx, t, two, "Pending")
	expectReady(ctx, t, one, "Failing")

	// Buckets in every namespace follow the ObjectStore of their own project.
	reportProviderReady(ctx, g, one, metav1.ConditionTrue, "Ready")
	reportProviderReady(ctx, g, two, metav1.ConditionTrue, "Ready")
	for _, bucket := range []struct {
		project   *controlPlane
		namespace string
	}{{one, "default"}, {one, "kube-public"}, {two, "default"}} {
		createReadyBucket(ctx, g, bucket.project, bucket.namespace)
		expectBucketReady(ctx, t, bucket.project, bucket.namespace, "Ready")
	}
	reportProviderReady(ctx, g, one, metav1.ConditionFalse, "Failing")
	expectBucketReady(ctx, t, one, "default", "ProviderUnavailable")
	expectBucketReady(ctx, t, one, "kube-public", "ProviderUnavailable")
	g.Consistently(func(g Gomega) {
		g.Expect(bucketReadyReason(ctx, g, two, "default")).To(Equal("Ready"))
	}, time.Second, 100*time.Millisecond).Should(Succeed())

	// With a bucket, neither the storage nor the service can be deleted, and a
	// refused deletion changes nothing.
	const (
		ours      = "objectstorage-datumapis-com"
		oursToo   = "objectstorage.datumapis.com"
		other     = "compute-datumapis-com"
		keepStore = "the project's storage can't be deleted while the project has buckets; delete the buckets first"
		stayOn    = "Object Storage can't be turned off while the project has buckets. Delete the buckets first."
	)
	for _, project := range []*controlPlane{one, two} {
		for _, service := range []string{ours, oursToo, other} {
			g.Expect(project.client.Create(ctx, newEntitlement(service))).To(Succeed())
		}
	}
	err = two.client.Delete(ctx, newStore())
	g.Expect(apierrors.IsInvalid(err)).To(BeTrue(), "got %v", err)
	g.Expect(err).To(MatchError(ContainSubstring(keepStore)))
	g.Expect(getStore(ctx, g, two).DeletionTimestamp.IsZero()).To(BeTrue())
	for _, service := range []string{ours, oursToo} {
		err = two.client.Delete(ctx, newEntitlement(service))
		g.Expect(apierrors.IsForbidden(err)).To(BeTrue(), "%s: got %v", service, err)
		g.Expect(err).To(MatchError(HaveSuffix(stayOn)))
		entitlement := newEntitlement(service)
		g.Expect(two.client.Get(ctx, client.ObjectKeyFromObject(entitlement), entitlement)).To(Succeed())
		g.Expect(entitlement.GetDeletionTimestamp().IsZero()).To(BeTrue())
	}
	g.Expect(two.client.Delete(ctx, newEntitlement(other))).To(Succeed())

	// The service's record of the project can't be deleted either.
	for _, consumer := range []*servicesv1alpha1.ServiceConsumer{
		newConsumer(ours, "one"), newConsumer(ours, "two"), newConsumer(oursToo, "two"),
		newConsumer(other, "two"), newConsumer(ours, "gone"),
	} {
		g.Expect(owner.client.Create(ctx, consumer)).To(Succeed())
	}
	expectConsumerKept := func(service string) {
		t.Helper()
		err := owner.client.Delete(ctx, newConsumer(service, "two"))
		g.Expect(apierrors.IsForbidden(err)).To(BeTrue(), "%s: got %v", service, err)
		g.Expect(err).To(MatchError(HaveSuffix(
			`Object Storage's record of project "two" can't be deleted while the project has buckets. Delete the buckets first.`)))
		consumer := newConsumer(service, "two")
		g.Expect(owner.client.Get(ctx, client.ObjectKeyFromObject(consumer), consumer)).To(Succeed())
		g.Expect(consumer.DeletionTimestamp.IsZero()).To(BeTrue())
	}
	expectConsumerKept(ours)
	expectConsumerKept(oursToo)
	g.Expect(owner.client.Delete(ctx, newConsumer(other, "two"))).To(Succeed())
	g.Expect(owner.client.Delete(ctx, newConsumer(ours, "gone"))).To(Succeed())

	// Without a bucket they can, but only when that is certain.
	g.Expect(two.client.Delete(ctx, newBucket("default"))).To(Succeed())
	two.down.Store(true)
	err = two.client.Delete(ctx, newStore())
	g.Expect(apierrors.IsInternalError(err)).To(BeTrue(), "got %v", err)
	g.Expect(err).To(MatchError(ContainSubstring("can't confirm that the project has no buckets")))
	err = two.client.Delete(ctx, newEntitlement(ours))
	g.Expect(err).To(MatchError(ContainSubstring("Object Storage can't be turned off right now")))
	err = owner.client.Delete(ctx, newConsumer(ours, "two"))
	g.Expect(apierrors.IsInternalError(err)).To(BeTrue(), "got %v", err)
	g.Expect(err).To(MatchError(ContainSubstring(`project "two" can't be deleted right now`)))
	two.down.Store(false)
	g.Expect(two.client.Delete(ctx, newEntitlement(oursToo))).To(Succeed())

	// A bucket created after turning off was accepted still keeps the record, so
	// the teardown doesn't start.
	g.Expect(two.client.Create(ctx, newBucket("default"))).To(Succeed())
	expectConsumerKept(ours)
	g.Expect(two.client.Delete(ctx, newBucket("default"))).To(Succeed())
	g.Expect(owner.client.Delete(ctx, newConsumer(ours, "two"))).To(Succeed())

	// Deleting the project removes everything, even with buckets.
	holdDeletion(ctx, g, platform, "one")
	for _, service := range []string{ours, oursToo} {
		g.Expect(one.client.Delete(ctx, newEntitlement(service))).To(Succeed())
	}
	g.Expect(owner.client.Delete(ctx, newConsumer(ours, "one"))).To(Succeed())
	var left objectstoragev1alpha1.BucketList
	g.Expect(one.client.List(ctx, &left)).To(Succeed())
	g.Expect(left.Items).To(HaveLen(2))

	// The class can't be deleted while either project uses it, or while one
	// can't be read.
	deleteClass := func() error { return platform.client.Delete(ctx, newClass("a")) }
	g.Expect(one.client.Delete(ctx, newStore())).To(Succeed())
	err = deleteClass()
	g.Expect(apierrors.IsInvalid(err)).To(BeTrue(), "got %v", err)
	g.Expect(err).To(MatchError(ContainSubstring(`ObjectStorageClass "a" is used by project "two"`)))

	g.Expect(two.client.Delete(ctx, newStore())).To(Succeed())
	two.down.Store(true)
	err = deleteClass()
	g.Expect(apierrors.IsInternalError(err)).To(BeTrue(), "got %v", err)
	g.Expect(err).To(MatchError(ContainSubstring(`1 of 2 projects couldn't be read, such as "two"`)))

	two.down.Store(false)
	g.Expect(deleteClass()).To(Succeed())

	// While the operator is down, only Object Storage can't be turned off.
	g.Expect(two.client.Create(ctx, newEntitlement(other))).To(Succeed())
	g.Expect(owner.client.Create(ctx, newConsumer(other, "two"))).To(Succeed())
	stop()
	g.Expect(two.client.Delete(ctx, newEntitlement(other))).To(Succeed())
	err = two.client.Delete(ctx, newEntitlement(ours))
	g.Expect(apierrors.IsInternalError(err)).To(BeTrue(), "got %v", err)
	g.Expect(err).To(MatchError(ContainSubstring("failed calling webhook")))
	g.Expect(owner.client.Delete(ctx, newConsumer(other, "two"))).To(Succeed())
	err = owner.client.Delete(ctx, newConsumer(oursToo, "two"))
	g.Expect(apierrors.IsInternalError(err)).To(BeTrue(), "got %v", err)
	g.Expect(err).To(MatchError(ContainSubstring("failed calling webhook")))
}

// clientInProject returns a client whose requests name the project, as Milo
// makes every request to a project do.
func clientInProject(g *WithT, plane *controlPlane, name string) client.Client {
	cfg := rest.CopyConfig(plane.config)
	cfg.Impersonate = rest.ImpersonationConfig{
		UserName: "customer",
		Groups:   []string{"system:masters"},
		Extra: map[string][]string{
			iamv1alpha1.ParentAPIGroupExtraKey: {resourcemanagerv1alpha1.GroupVersion.Group},
			iamv1alpha1.ParentKindExtraKey:     {"Project"},
			iamv1alpha1.ParentNameExtraKey:     {name},
		},
	}
	c, err := client.New(cfg, client.Options{Scheme: plane.client.Scheme()})
	g.Expect(err).NotTo(HaveOccurred())
	return c
}

// newEntitlement returns an entitlement named after the service it is for.
func newEntitlement(service string) *servicesv1alpha1.ServiceEntitlement {
	entitlement := &servicesv1alpha1.ServiceEntitlement{ObjectMeta: metav1.ObjectMeta{Name: service}}
	entitlement.Spec.ServiceRef.Name = service
	return entitlement
}

// newConsumer returns the service's record of a project.
func newConsumer(service, project string) *servicesv1alpha1.ServiceConsumer {
	consumer := &servicesv1alpha1.ServiceConsumer{ObjectMeta: metav1.ObjectMeta{Name: service + "-" + project}}
	consumer.Spec.ServiceRef.Name = service
	consumer.Spec.ConsumerProjectRef.Name = project
	return consumer
}

func newBucket(namespace string) *objectstoragev1alpha1.Bucket {
	bucket := &objectstoragev1alpha1.Bucket{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: "logs"}}
	bucket.Spec.BucketNamePrefix = "logs-"
	bucket.Spec.Region = "us-east-1"
	return bucket
}

// createReadyBucket creates a bucket and reports it as a provider would.
func createReadyBucket(ctx context.Context, g *WithT, project *controlPlane, namespace string) {
	g.Expect(project.client.Create(ctx, newBucket(namespace))).To(Succeed())
	g.Eventually(func(g Gomega) {
		bucket := newBucket(namespace)
		g.Expect(project.client.Get(ctx, client.ObjectKeyFromObject(bucket), bucket)).To(Succeed())
		apimeta.SetStatusCondition(&bucket.Status.Conditions, metav1.Condition{
			Type: "ProviderReady", Status: metav1.ConditionTrue, Reason: "Ready", ObservedGeneration: bucket.Generation,
		})
		g.Expect(project.client.Status().Update(ctx, bucket)).To(Succeed())
	}, 5*time.Second, 50*time.Millisecond).Should(Succeed())
}

func bucketReadyReason(ctx context.Context, g Gomega, project *controlPlane, namespace string) string {
	bucket := newBucket(namespace)
	g.Expect(project.client.Get(ctx, client.ObjectKeyFromObject(bucket), bucket)).To(Succeed())
	ready := apimeta.FindStatusCondition(bucket.Status.Conditions, "Ready")
	g.Expect(ready).NotTo(BeNil())
	return ready.Reason
}

func expectBucketReady(ctx context.Context, t *testing.T, project *controlPlane, namespace, reason string) {
	t.Helper()
	NewWithT(t).Eventually(func(g Gomega) {
		g.Expect(bucketReadyReason(ctx, g, project, namespace)).To(Equal(reason))
	}, 30*time.Second, 100*time.Millisecond).Should(Succeed())
}

// holdDeletion deletes a Project that a finalizer keeps, as Milo's does while it
// removes what is in the project.
func holdDeletion(ctx context.Context, g *WithT, platform *controlPlane, name string) {
	project := &resourcemanagerv1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Name: name}}
	g.Expect(platform.client.Patch(ctx, project, client.RawPatch(types.MergePatchType,
		[]byte(`{"metadata":{"finalizers":["example.com/purge"]}}`)))).To(Succeed())
	g.Expect(platform.client.Delete(ctx, project)).To(Succeed())
}

// fileInModule returns the path of a file in a Go module that go.mod requires.
func fileInModule(g *WithT, module, path string) string {
	dir, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", module).Output()
	g.Expect(err).NotTo(HaveOccurred())
	return filepath.Join(strings.TrimSpace(string(dir)), path)
}

func startAll(t *testing.T, scheme *runtime.Scheme, planes ...*controlPlane) {
	t.Helper()
	errs := make(chan error, len(planes))
	for _, plane := range planes {
		plane.env.ErrorIfCRDPathMissing = true
		go func() {
			var err error
			if plane.config, err = plane.env.Start(); err == nil {
				plane.client, err = client.New(plane.config, client.Options{Scheme: scheme})
			}
			errs <- err
		}()
		t.Cleanup(func() {
			if err := plane.env.Stop(); err != nil {
				t.Errorf("stopping envtest: %v", err)
			}
		})
	}
	failed := false
	for range planes {
		if err := <-errs; err != nil {
			t.Errorf("starting envtest: %v", err)
			failed = true
		}
	}
	if failed {
		t.FailNow()
	}
}

// installWebhooks makes a project's API server call the webhooks that the
// platform's envtest prepared, as Milo does for every project.
func installWebhooks(ctx context.Context, g *WithT, platform, project *controlPlane) {
	for _, webhooks := range platform.env.WebhookInstallOptions.MutatingWebhooks {
		webhooks = webhooks.DeepCopy()
		webhooks.ObjectMeta = metav1.ObjectMeta{Name: webhooks.Name}
		g.Expect(project.client.Create(ctx, webhooks)).To(Succeed())
	}
	for _, webhooks := range platform.env.WebhookInstallOptions.ValidatingWebhooks {
		webhooks = webhooks.DeepCopy()
		webhooks.ObjectMeta = metav1.ObjectMeta{Name: webhooks.Name}
		g.Expect(project.client.Create(ctx, webhooks)).To(Succeed())
	}
}

// newMiloProxy serves the platform, and each project at its Milo path.
func newMiloProxy(t *testing.T, platform *controlPlane, byName map[string]*controlPlane) http.Handler {
	t.Helper()
	forward := func(plane *controlPlane) http.Handler {
		target, err := url.Parse(plane.config.Host)
		if err != nil {
			t.Fatal(err)
		}
		if target.Scheme == "" || target.Host == "" {
			target = &url.URL{Scheme: "https", Host: plane.config.Host}
		}
		transport, err := rest.TransportFor(plane.config)
		if err != nil {
			t.Fatal(err)
		}
		return &httputil.ReverseProxy{
			Rewrite:       func(r *httputil.ProxyRequest) { r.SetURL(target) },
			Transport:     transport,
			FlushInterval: -1,
		}
	}

	toPlatform := forward(platform)
	toProject := map[string]http.Handler{}
	for name, plane := range byName {
		toProject[name] = http.StripPrefix(projectPath+name+"/control-plane", forward(plane))
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, _, isProject := strings.Cut(strings.TrimPrefix(r.URL.Path, projectPath), "/control-plane/")
		if !isProject || !strings.HasPrefix(r.URL.Path, projectPath) {
			toPlatform.ServeHTTP(w, r)
			return
		}
		if byName[name] == nil || byName[name].down.Load() {
			http.Error(w, "the project is down", http.StatusServiceUnavailable)
			return
		}
		toProject[name].ServeHTTP(w, r)
	})
}

func newClass(name string) *objectstoragev1alpha1.ObjectStorageClass {
	class := &objectstoragev1alpha1.ObjectStorageClass{ObjectMeta: metav1.ObjectMeta{Name: name}}
	class.Spec.Provider = "example"
	class.Spec.ParametersRef.Group = "example.objectstorage.datumapis.com"
	class.Spec.ParametersRef.Kind = "ProviderConfig"
	class.Spec.ParametersRef.Name = "default"
	class.Spec.Default = true
	return class
}

func newStore() *objectstoragev1alpha1.ObjectStore {
	return &objectstoragev1alpha1.ObjectStore{ObjectMeta: metav1.ObjectMeta{Name: "default"}}
}

func createProject(ctx context.Context, g *WithT, platform *controlPlane, name string) {
	project := &resourcemanagerv1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Name: name}}
	project.Spec.OwnerRef = resourcemanagerv1alpha1.OwnerReference{Kind: "Organization", Name: "example"}
	g.Expect(platform.client.Create(ctx, project)).To(Succeed())
	project.Status.Conditions = []metav1.Condition{{
		Type: "Ready", Status: metav1.ConditionTrue, Reason: "Ready", LastTransitionTime: metav1.Now(),
	}}
	g.Expect(platform.client.Status().Update(ctx, project)).To(Succeed())
}

func getStore(ctx context.Context, g Gomega, project *controlPlane) *objectstoragev1alpha1.ObjectStore {
	store := newStore()
	g.Expect(project.client.Get(ctx, client.ObjectKeyFromObject(store), store)).To(Succeed())
	return store
}

func reportProviderReady(ctx context.Context, g *WithT, project *controlPlane, status metav1.ConditionStatus, reason string) {
	g.Eventually(func(g Gomega) {
		store := getStore(ctx, g, project)
		apimeta.SetStatusCondition(&store.Status.Conditions, metav1.Condition{
			Type: "ProviderReady", Status: status, Reason: reason, ObservedGeneration: store.Generation,
		})
		g.Expect(project.client.Status().Update(ctx, store)).To(Succeed())
	}, 5*time.Second, 50*time.Millisecond).Should(Succeed())
}

func expectReady(ctx context.Context, t *testing.T, project *controlPlane, reason string) {
	t.Helper()
	NewWithT(t).Eventually(func(g Gomega) {
		ready := apimeta.FindStatusCondition(getStore(ctx, g, project).Status.Conditions, "Ready")
		g.Expect(ready).NotTo(BeNil())
		g.Expect(ready.Reason).To(Equal(reason))
		g.Expect(ready.Status == metav1.ConditionTrue).To(Equal(reason == "Ready"))
	}, 30*time.Second, 100*time.Millisecond).Should(Succeed())
}
