# Design

## Context

See `proposal.md` for the motivation and `specs/service-enablement/spec.md` for the required behavior.

The service catalog does the work at runtime. This repo supplies two objects for the platform control plane, and the catalog acts on them in each project:

```
Platform                       Project                        datum-cloud project
+----------------------+       +------------------------+     +-------------------+
| Service              |       | ServiceEntitlement     |---->| ServiceConsumer   |
| ServiceConfiguration |------>|   owns                 |     |  held by provider |
+----------------------+       |     ObjectStore        |     |  until teardown   |
                               +------------------------+     +-------------------+
```

How the catalog treats a project's `ObjectStore`, read from its code at v0.18.0:

| Event | `ObjectStore` |
|---|---|
| Entitlement becomes active | Applied with an empty `spec`, and again about every hour |
| Entitlement is being deleted | Deleted; the entitlement waits for the `ServiceConsumer` to be gone |
| `Service` leaves `Published`, or is deleted | Deleted in every project |
| `enablementPolicy.mode` changes to `GatedByProvider` | Deleted in every project that has no recorded approval, because its entitlement goes back to `PendingApproval` |
| The provider denies one project | Deleted in that project |
| The `object-store` declaration is removed | Deleted in every project |
| Only the `ServiceConfiguration` is deleted or leaves `Published` | Kept, but new projects can't finish setup |

The `Service` must outlive the entitlements. Without it, the catalog can't find the `ServiceConsumer`: the entitlement no longer waits for the provider, and the `ServiceConsumer` stays behind. A `ServiceConfiguration` can't finish deleting without its `Service` either.

The catalog doesn't refuse to delete a `Service` that projects use. Flux deploys catalog entries with `prune: true`, so removing the component from Git deletes the `Service`.

## Goals / Non-Goals

**Goals:**

- The guards work without any change to the service catalog or `infra`.
- The e2e suite uses the same component that is deployed, not a copy.

**Non-Goals:**

- Protecting against a deliberate `kubectl delete` or a change made directly in a control plane.
- Showing isolation between projects in e2e. The service catalog's own suites cover it.

## Decisions

### 1. The catalog entry

`config/components/service-catalog` contains `service.yaml` and `service-configuration.yaml`, the layout compute and networking use.

| Field | Value | Why |
|---|---|---|
| `metadata.name` (both) | `objectstorage-datumapis-com` | The convention networking follows. Entitlements refer to this name |
| `spec.serviceName` | `objectstorage.datumapis.com` | The API group. Can't be changed later |
| `spec.owner.producerProjectRef.name` | `datum-cloud` | The project the other Datum services use. `ServiceConsumer`s live there |
| `spec.enablementPolicy.mode` | `SelfService` | No approval step. Can't be tightened later without deleting data |
| `spec.phase` (both) | `Published` | The catalog ignores anything else |
| Declaration name | `object-store` | Shown to customers on the entitlement |

The declared `ObjectStore` has an empty `spec`, and the existing webhook fills in the class.

The component isn't part of `config/overlays/dev`, because the catalog's types don't exist in a plain dev cluster. The e2e setup applies it.

### 2. Keeping objects that disappear from Git

Three objects get the annotation `kustomize.toolkit.fluxcd.io/prune: disabled`: the `Service`, the `ServiceConfiguration` and the `ObjectStore` CRD. Flux then leaves them in place when they leave the rendered output, and when the Flux Kustomization itself is deleted. `infra` already does this for some CRDs.

- On the CRD it's a `+kubebuilder:metadata:annotations` marker on the type, so `task manifests` keeps it.
- Deleting a CRD deletes every object of that type, so without the annotation the CRD has the same problem as the `Service`.
- Setting it here rather than in `infra` means that every environment gets it, and the CI check can cover it.

**Alternatives:** `deletionPolicy: Orphan` in `infra` covers only deleting the whole Kustomization, not removing the component from it. A webhook that refuses deletions would also block turning the service off, because it can't tell why an `ObjectStore` is being deleted. Changing the service catalog was ruled out in the proposal.

### 3. The CI check is a Go test

`test/servicecatalog/entry_test.go` reads the component's files and the generated CRD. `task test` and the existing Tests workflow run it, so it needs no new CI job.

It checks the three annotations, that both objects are `Published`, that the mode is `SelfService`, the names in decision 1, and that the declaration contains exactly one `ObjectStore` named `ObjectStoreName` with an empty `spec`. It also checks that the kustomization lists both files. Each failure says what the change would do, which is to delete projects' data or to block new projects, and points to the operator guide.

It parses YAML into plain structures instead of importing the service catalog's Go types, which would add a large dependency for one test. The e2e suite checks the entry against the real schema and webhook.

Someone retiring the service has to change this test in the same pull request. That's intended: it makes the step deliberate.

**Alternative:** a shell script with `yq`, like the alert tests. It would need its own workflow step and give worse messages.

### 4. The service catalog in the e2e cluster

`hack/service-catalog/kustomization.yaml` refers to the service catalog's own e2e overlay at a pinned release, and sets the published image:

```yaml
resources:
  - objectstore-access.yaml
  - https://github.com/milo-os/service-catalog//config/overlays/e2e?ref=v0.18.0
  - # five billing CRDs, from milo-os/billing v0.7.4
images:
  - name: ghcr.io/milo-os/service-catalog
    newTag: v0.18.0
```

That overlay runs the operator in its single-cluster mode, where every project resolves to the one cluster. Its CRDs and webhook configurations don't clash with ours. It needs two additions:

- **Billing types.** The operator doesn't start without them, and the overlay leaves some out. They come from the billing version in that release's `go.mod`.
- **Access to `ObjectStore`.** The overlay gives the operator a limited role. In production it runs as `system:masters`, so nothing is needed there.

- It lives in `hack/`, not `config/`, because everything in `config/` is published in this repo's bundle.
- v0.18.0 is the version production runs. The tag appears twice, and both must change together.
- `task dev:service-catalog` installs it and waits for its deployment and webhook certificate. The E2E workflow runs it after `dev:setup`. It stays separate from `dev:setup`, so developers who don't need it don't pay for it.

**Alternatives:** a script that applies the `ObjectStore` as the catalog does, which the `objectstore` suite already has, wouldn't test the catalog entry. The service catalog's multi-project environment runs a real Milo, but costs much more to run and still can't cover project deletion, because it has no Milo controller manager.

### 5. The e2e suite

`test/e2e/service-enablement`, not concurrent, because the default class and the `ObjectStore` name are shared by the whole cluster.

1. Apply `config/components/service-catalog` and create the `Project`, which must be named `e2e-single-cluster` in this mode. No `ObjectStore` appears.
2. Create the entitlement with no default class. It reports `Failed`.
3. Create a default class. The `ObjectStore` appears with it, and the entitlement reports `Installed` and `SetupComplete` `True`, with no provider running.
4. Add the provider's finalizers to the `ServiceConsumer` and the `ObjectStore`, as the provider controller would.
5. Delete the entitlement without waiting. The `ObjectStore` is being deleted, and the entitlement and `ServiceConsumer` are still there.
6. Remove both finalizers. All three are gone.

If a step fails, cleanup removes the finalizers first, or the cluster would be left with objects that can't be deleted.

The guard against undeploying and the effect of deprecating the service aren't in the suite. The first is Flux's behavior, which is checked once by hand (see Migration Plan). The second is the service catalog's own rule.

### 6. What the Portal reads

`SetupComplete` on the project's `ServiceEntitlement`. It's `True` once the `ObjectStore` is installed, which can be before the storage account exists. Buckets have their own `Ready` for that time (#11).

**Alternatives:** letting customers read `ObjectStore` would expose the provider's messages, which #9 ruled out. The catalog has a `ProviderAcknowledgement` setup stage that fits, but it's hard-coded as complete. If it's implemented later, the Portal can keep reading `SetupComplete`.

## Risks / Trade-offs

- **[A failed account looks like a working service]** `SetupComplete` stays `True`. → Buckets report that they aren't ready, and staff see the cause on the `ObjectStore`.
- **[The annotation protects only what's already in the cluster with it]** Flux looks at the live object. → It ships in the first version of the catalog entry. For a CRD that's already deployed, the annotated version must roll out before anything is removed.
- **[An `infra` patch can still remove the declaration, or change the phase or the mode]** The CI check covers only this repo. → The operator guide says so.
- **[The provider doesn't hold the `ServiceConsumer`]** Then the entitlement can go before the account is closed. The `ObjectStore`'s own finalizer still holds the data's cleanup. → It's part of the provider contract, and listed in the operator guide.
- **[E2e depends on another repo's test overlay]** An upgrade can break it. → It's pinned, so it breaks only in the pull request that upgrades it.
- **[E2e setup gets slower]** One more image and deployment. → Only the E2E workflow installs it by default.

## Migration Plan

1. Release this repo. The component is in the bundle, but nothing deploys it.
2. In `infra` staging, make sure that Object Storage, a default class and the provider controller are running. Then deploy the component to the platform control plane.
3. In staging, with test projects: turn the service on and off, and delete a project that uses it. Check that the project stays until the provider finishes. Until the provider controller exists, set and remove the finalizers by hand.
4. In a disposable cluster with Flux, remove the component from a Kustomization, then delete the Kustomization. Check that the annotated objects stay both times.
5. Repeat step 2 for production.

To stop new projects from turning the service on, leave no class marked as the default. Their setup then fails with a clear message, existing projects keep their storage, and on-call is paged after 5 minutes.

**Don't roll back by deleting the `Service`, or by changing its phase or its enablement mode.** Each of these deletes projects' data.
