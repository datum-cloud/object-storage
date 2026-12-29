# Object stores

An `ObjectStore` is a project's account at the storage provider. Each project that turns on Object Storage has exactly one, named `default`, in its own control plane.

This page is for staff. **Customers must not get access to `ObjectStore`s**, because the status carries the provider's own messages.

## Turn the service on and off

A project turns on Object Storage by creating a `ServiceEntitlement` in its own control plane. No approval is needed:

```yaml
apiVersion: services.miloapis.com/v1alpha1
kind: ServiceEntitlement
metadata:
  name: objectstorage-datumapis-com
spec:
  serviceRef:
    name: objectstorage-datumapis-com
```

To see whether setup worked, read the entitlement. Customers can read it too:

```sh
kubectl get serviceentitlement objectstorage-datumapis-com
kubectl describe serviceentitlement objectstorage-datumapis-com
```

| `SetupComplete` | `object-store` in `provisionedResources` | Meaning |
| --- | --- | --- |
| `True` | `Installed` | The `ObjectStore` exists. The provider may still be creating the account, so check the `ObjectStore` too. |
| `False` | `Failed` | The `ObjectStore` was refused. The message says why. The service catalog keeps trying. |

Deleting the entitlement turns the service off. The entitlement stays until the provider has closed the account:

```sh
kubectl delete serviceentitlement objectstorage-datumapis-com
```

**This is refused while the project has a [bucket](buckets.md)** in any namespace, even one that is still being deleted:

> Object Storage can't be turned off while the project has buckets. Delete the buckets first.

If Object Storage can't find out whether there are buckets, it also refuses, and says to try again later.

**Deleting the project is the only way to erase everything at once.** It isn't blocked by buckets, and it can't be undone.

### Unpaid accounts

There is no way for staff to erase a project's storage and keep the project. Suspend the project first, and delete it once the data may go.

### Services that depend on Object Storage

When a project turns off a service that turned on Object Storage as its dependency, the service catalog also deletes Object Storage's entitlement. With buckets, that is refused, and the other service's entitlement stays in deletion until the buckets are gone. When this was written, no service was known to depend on Object Storage.

## Who creates it

The service catalog creates it when a project turns on Object Storage, with an empty `spec`:

```yaml
apiVersion: objectstorage.datumapis.com/v1alpha1
kind: ObjectStore
metadata:
  name: default
spec: {}
```

Object Storage fills in the default [`ObjectStorageClass`](object-storage-classes.md). The provider controller named in that class then creates the account.

**The class never changes after that.** Switching the default affects only projects that turn on Object Storage later. The service catalog applies the same empty `spec` again from time to time, which keeps the class the project already has.

If there is no default class, the `ObjectStore` is refused with `Object Storage can't be set up right now, because there is no default storage class`. Customers can see this message.

## Read the status

Run these against the project's control plane, not the platform's:

```sh
kubectl get objectstore default
kubectl describe objectstore default
```

| Condition | Written by | Meaning |
| --- | --- | --- |
| `Ready` | Object Storage | The project's storage can be used. This is the one to check. |
| `ProviderReady` | The provider controller | The account exists and works. |

When `Ready` is `False`, the reason says why:

| Reason | Meaning | What to check |
| --- | --- | --- |
| `Pending` | The provider has never reported on this `ObjectStore`. | Is the provider controller for the class running, and is the class itself `Ready`? |
| `Deleting` | The `ObjectStore` is being deleted, and the provider is still removing the data. | If it stays this way, read the provider controller's logs. |
| Anything else | The provider reported a problem. | The reason and message are the provider's own. |

If there is no `Ready` condition at all, Object Storage isn't connected to the project. Check that the `Project` is `Ready` in the platform control plane, then read the `object-storage-manager` logs. The `server config loaded` line must show `discoveryMode` `milo` in staging and production.

## Delete it

Deleting an `ObjectStore` closes the project's account at the provider, and it can't be undone. **It's refused while the project has a bucket**, unless the project itself is being deleted. If Object Storage can't find out whether there are buckets, it's refused with an internal error.

The check runs before the deletion starts, because a deletion can't be cancelled. The provider controller holds the deletion with a finalizer until the data is gone, and `Ready` is `False` with reason `Deleting` until then.

Don't remove the finalizer by hand. The `ObjectStore` would disappear while the account and its data stay at the provider.

## What deletes object stores

Object Storage's entry in the service catalog is in [`config/components/service-catalog`](../config/components/service-catalog). **Some changes to it affect every project**, because the service catalog deletes what it installed. This is what happens to `ObjectStore`s:

| Change | Projects without buckets | Projects with buckets |
| --- | --- | --- |
| A project deletes its entitlement | Deleted in that project | Refused. Nothing changes |
| Someone deletes a project's `ServiceConsumer` | Kept, but **the provider's cleanup starts** | Refused. Nothing changes |
| A project is deleted | Deleted in that project | **Deleted in that project, with its buckets** |
| The `Service` moves out of `Published`, for example to `Deprecated` | Deleted in every project | Kept until the last bucket is deleted |
| The `object-store` resource is removed from the `ServiceConfiguration` | Deleted in every project | Kept until the last bucket is deleted |
| The provider denies a project | Deleted in that project | Kept, but **the data depends on the provider** |
| `enablementPolicy.mode` changes to `GatedByProvider` | Deleted in every project without a recorded approval | Kept, but in projects without a recorded approval **the data depends on the provider** |
| The `Service` is deleted | Deleted in every project | Kept, but **the data depends on the provider** |
| The `ObjectStore` CRD is deleted | Deleted in every project | **Deleted in every project** |
| The `Bucket` CRD is deleted | Kept | **Kept, but every bucket is deleted** |
| Only the `ServiceConfiguration` is deleted or leaves `Published` | Kept, but new projects can't finish setup | The same |

- **"Kept until the last bucket is deleted":** Object Storage refuses to delete the `ObjectStore`, and the service catalog keeps trying. After the last bucket is gone, it can take several minutes until the next try.
- **"The data depends on the provider":** the service catalog also tells the provider controller to clean up the project. That doesn't pass through our checks, so only [a provider controller that follows the rules](#what-the-provider-controller-must-do) keeps the data.
- **CRDs:** Kubernetes deletes a CRD's objects without asking any webhook, so no check applies.

Two more guards protect against doing this by mistake:

- **Removed from Git:** the `Service`, the `ServiceConfiguration`, and the `ObjectStore` and `Bucket` CRDs have the annotation `kustomize.toolkit.fluxcd.io/prune: disabled`, so Flux leaves them in the cluster.
- **Edited in this repo:** `test/servicecatalog` fails in CI when an edit to the entry would delete data or remove the annotation.

They don't cover a patch in the `infra` repo, or a change made directly in a control plane.

## How the protection works

Three checks keep a project's data while it has buckets. All of them run in the operator, as admission webhooks, so a refused deletion changes nothing:

| Check | Protects against |
| --- | --- |
| Deleting Object Storage's `ServiceEntitlement` | Someone turning off the service |
| Deleting Object Storage's `ServiceConsumer`, the service catalog's record of the project | Someone deleting it directly, or a bucket created just after turning off was accepted |
| Deleting the `ObjectStore` | A mistake in the catalog entry, or someone deleting it directly |

**All three are needed:**

- When an entitlement is deleted, the service catalog deletes the `ServiceConsumer`, which starts the provider's cleanup, before it deletes the `ObjectStore`. So the last check alone would be too late.
- Without the first check, turning off would be accepted and then wait, and an entitlement's deletion can't be cancelled.
- The first two don't see changes to the catalog entry, because those delete the `ObjectStore` without deleting the entitlement.

Each check asks the project whether it has a bucket. It refuses the deletion if there is one, or if it can't find out. If the platform says that the `Project` is being deleted, it allows the deletion without asking.

`ServiceConsumer`s are in the `datum-cloud` project, so that check reads the customer's project from `spec.consumerProjectRef`. It also allows the deletion when that project no longer exists, because the service catalog then removes the record. Deleting the `datum-cloud` project itself waits while any customer has a bucket.

`ServiceEntitlement` and `ServiceConsumer` belong to the service catalog, but our webhooks are on them. The API server calls us only when one for Object Storage is deleted. Creating or updating one, or deleting another service's, never reaches us. The filters for this are in [`serviceentitlement.yaml`](../config/base/webhook/serviceentitlement.yaml) and [`serviceconsumer.yaml`](../config/base/webhook/serviceconsumer.yaml).

### When turning off is refused by mistake

**Only Object Storage can't be turned off**, and the error has `failed calling webhook` or `can't be turned off right now`: the operator is down, or it can't read the project.

1. Check that the `object-storage-manager` pods are running, and read their logs.
2. Check that the project's control plane answers.

Deleting a project that uses Object Storage also waits until the operator is back, because its entitlement, `ServiceConsumer` and `ObjectStore` pass through the same webhooks.

**No service can be turned off**, and the error names one of our webhooks: the API server can't apply our filter. The likely cause is a service catalog release that renamed `spec.serviceRef.name`. The name says which filter it is. For `vserviceconsumer`, turning off is accepted but never finishes, and the error is in the service catalog's logs.

| Name in the error | Type | Webhook configuration |
| --- | --- | --- |
| `vserviceentitlement.services.objectstorage.datumapis.com` | `ServiceEntitlement` | `object-storage-service-entitlement` |
| `vserviceconsumer.services.objectstorage.datumapis.com` | `ServiceConsumer` | `object-storage-service-consumer` |

1. Compare the filter with the type's CRD in the project.
2. To unblock everyone, delete the webhook configuration in the control plane that serves it:

   ```sh
   kubectl delete validatingwebhookconfiguration <configuration>
   ```

   **Until it's back, that check doesn't protect projects with buckets.** The other checks still work, but without `object-storage-service-consumer`, deleting a `ServiceConsumer` directly starts the provider's cleanup, and the data depends on the provider. Restore it as soon as the filter is fixed. Flux may also put it back before that.

## Stop new projects

To stop new projects from turning on the service without touching existing ones, leave no class marked as the default. In the platform control plane:

```sh
kubectl patch objectstorageclass <name> --type=merge -p '{"spec":{"default":false}}'
```

New projects then see that setup failed, and existing projects keep their storage. On-call is paged after 5 minutes. Setup finishes by itself once there is a default class again.

Don't change the phase or the enablement mode for this. Both delete the storage of projects without buckets, and requiring approval can delete data.

## Retire the service

**This can't be undone.** Projects without buckets lose their storage right away. Projects with buckets keep it, and their data, until their last bucket is deleted. The order matters:

1. In one pull request, set `phase: Deprecated` in `service.yaml` and change `test/servicecatalog` to match. When it's deployed, no project can turn on the service any more, and the `ObjectStore` of every project without buckets is deleted.
2. Have every project delete its buckets and then its entitlement, and wait until all entitlements are gone. In the project that owns the service, `datum-cloud`, no `ServiceConsumer` for `objectstorage-datumapis-com` may be left:

   ```sh
   kubectl get serviceconsumers
   ```

3. Remove the entry from Git. Because of the annotation, also delete the objects by hand in the platform control plane, the configuration first:

   ```sh
   kubectl delete serviceconfiguration objectstorage-datumapis-com
   kubectl delete services.services.miloapis.com objectstorage-datumapis-com
   ```

Don't delete the `Service` earlier. The provider would be told to clean up projects that still have buckets. Entitlements would also no longer wait for the provider, their `ServiceConsumer`s would stay behind, and the `ServiceConfiguration` couldn't finish deleting.

## What the provider controller must do

The service catalog creates a `ServiceConsumer` in the `datum-cloud` project for each project that turns on the service. The provider controller must:

1. Add the finalizer `services.miloapis.com/provider-teardown` to the `ServiceConsumer` before it creates the account.
2. When the `ObjectStore` is being deleted, remove the data and close the account. Then remove its finalizer from the `ObjectStore`.
3. Remove the finalizer from the `ServiceConsumer`.

Without the finalizer on the `ServiceConsumer`, the entitlement can disappear before the account is closed.

Object Storage can refuse to delete an `ObjectStore`, but it can't stop the provider controller itself. To keep customers' data safe, the provider controller must also:

1. **Never erase data while the `ObjectStore` exists and isn't being deleted**, unless the `Project` is being deleted. The service catalog's teardown hook can run earlier, for example when a project is denied. It must then return an error, so that it's tried again.
2. **Allow deleting a bucket that isn't empty when the `Project` or the `ObjectStore` is being deleted.** Milo deletes a project's buckets before its `ObjectStore`, so checking only the `ObjectStore` would block deleting the project forever. **When the `Project` is being deleted, also delete locked object versions**, by bypassing their `Governance` retention, or a lock could block deleting the project for years. Never bypass locks when only the bucket is being deleted.
3. **Keep `ProviderReady` on a `Bucket` neutral**, because customers can read it. Raw errors belong in the provider's logs or its own resources. Its `observedGeneration` must be the generation that was applied, or the bucket stays `Updating`. Use the reasons in [Buckets](buckets.md#read-the-status) where they fit.
4. **Act only on buckets in projects whose `ObjectStorageClass` names it.**
