// SPDX-License-Identifier: AGPL-3.0-only

package v1alpha1

import (
	"context"
	"testing"
	"time"

	"github.com/go-logr/logr/testr"
	. "github.com/onsi/gomega"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/webhook"

	objectstoragev1alpha1 "go.datum.net/object-storage/api/objectstorage/v1alpha1"
)

// TestObjectStoreAdmission goes through a real API server, because only it
// shows how the webhook, the schema and server-side apply work together.
func TestObjectStoreAdmission(t *testing.T) {
	g := NewWithT(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	scheme := runtime.NewScheme()
	g.Expect(objectstoragev1alpha1.AddToScheme(scheme)).To(Succeed())

	env := &envtest.Environment{
		CRDDirectoryPaths:     []string{"../../../../config/base/crd/bases"},
		ErrorIfCRDPathMissing: true,
		WebhookInstallOptions: envtest.WebhookInstallOptions{Paths: []string{"../../../../config/base/webhook/manifests.yaml"}},
	}
	cfg, err := env.Start()
	g.Expect(err).NotTo(HaveOccurred())
	defer func() {
		cancel()
		if err := env.Stop(); err != nil {
			t.Errorf("stopping envtest: %v", err)
		}
	}()

	mgr, err := ctrl.NewManager(cfg, ctrl.Options{
		Scheme:  scheme,
		Logger:  testr.New(t),
		Metrics: metricsserver.Options{BindAddress: "0"},
		WebhookServer: webhook.NewServer(webhook.Options{
			Host:    env.WebhookInstallOptions.LocalServingHost,
			Port:    env.WebhookInstallOptions.LocalServingPort,
			CertDir: env.WebhookInstallOptions.LocalServingCertDir,
		}),
	})
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(SetupObjectStorageClassWebhookWithManager(mgr, classUsage{})).To(Succeed())
	g.Expect(SetupObjectStoreWebhookWithManager(mgr, bucketUsage{})).To(Succeed())

	stopped := make(chan error, 1)
	go func() { stopped <- mgr.Start(ctx) }()
	defer func() {
		cancel()
		if err := <-stopped; err != nil {
			t.Errorf("running manager: %v", err)
		}
	}()
	g.Eventually(func() error { return mgr.GetWebhookServer().StartedChecker()(nil) }, 10*time.Second, 50*time.Millisecond).Should(Succeed())

	c, err := client.New(cfg, client.Options{Scheme: scheme})
	g.Expect(err).NotTo(HaveOccurred())

	// The service catalog applies this same object every hour.
	applyEmpty := func() error {
		obj := &unstructured.Unstructured{Object: map[string]any{"spec": map[string]any{}}}
		obj.SetGroupVersionKind(objectstoragev1alpha1.GroupVersion.WithKind("ObjectStore"))
		obj.SetName("default")
		return c.Apply(ctx, client.ApplyConfigurationFromUnstructured(obj),
			client.FieldOwner("services-operator-provisioning"), client.ForceOwnership)
	}
	expectClass := func(want string) {
		t.Helper()
		var store objectstoragev1alpha1.ObjectStore
		g.Expect(c.Get(ctx, client.ObjectKey{Name: "default"}, &store)).To(Succeed())
		g.Expect(store.Spec.ObjectStorageClassRef.Name).To(Equal(want))
		g.Expect(store.Generation).To(Equal(int64(1)), "the spec must not change")
	}
	setDefault := func(name string, isDefault bool) {
		t.Helper()
		var class objectstoragev1alpha1.ObjectStorageClass
		g.Expect(c.Get(ctx, client.ObjectKey{Name: name}, &class)).To(Succeed())
		class.Spec.Default = isDefault
		g.Expect(c.Update(ctx, &class)).To(Succeed())
	}

	// No default class yet.
	err = applyEmpty()
	g.Expect(apierrors.IsInvalid(err)).To(BeTrue(), "got %v", err)
	g.Expect(err).To(MatchError(ContainSubstring("Object Storage can't be set up right now, because there is no default storage class")))

	g.Expect(c.Create(ctx, newClass("a", true))).To(Succeed())
	g.Expect(c.Create(ctx, newClass("b", false))).To(Succeed())

	err = c.Create(ctx, newStore("missing"))
	g.Expect(apierrors.IsInvalid(err)).To(BeTrue(), "got %v", err)
	g.Expect(err).To(MatchError(ContainSubstring(`ObjectStorageClass "missing" doesn't exist`)))

	// The default is filled in, and applying again changes nothing.
	g.Expect(applyEmpty()).To(Succeed())
	expectClass("a")
	g.Expect(applyEmpty()).To(Succeed())
	expectClass("a")

	// Without a default.
	setDefault("a", false)
	g.Expect(applyEmpty()).To(Succeed())
	expectClass("a")

	// With another default.
	setDefault("b", true)
	g.Expect(applyEmpty()).To(Succeed())
	expectClass("a")

	// Naming another class is still refused.
	var store objectstoragev1alpha1.ObjectStore
	g.Expect(c.Get(ctx, client.ObjectKey{Name: "default"}, &store)).To(Succeed())
	store.Spec.ObjectStorageClassRef.Name = "b"
	err = c.Update(ctx, &store)
	g.Expect(apierrors.IsInvalid(err)).To(BeTrue(), "got %v", err)
	g.Expect(err).To(MatchError(ContainSubstring("the class can't be changed after the ObjectStore is created")))

	// A new ObjectStore gets the new default.
	g.Expect(c.Delete(ctx, &store)).To(Succeed())
	g.Expect(applyEmpty()).To(Succeed())
	expectClass("b")
}
