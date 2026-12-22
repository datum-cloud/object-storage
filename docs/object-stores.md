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

**Deleting the entitlement turns the service off and erases the project's data.** The entitlement stays until the provider has closed the account:

```sh
kubectl delete serviceentitlement objectstorage-datumapis-com
```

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

**Deleting an `ObjectStore` erases all of the project's data at the provider, and it can't be undone.** The provider controller holds the deletion with a finalizer until the data is gone, and `Ready` is `False` with reason `Deleting` until then.

Don't remove the finalizer by hand. The `ObjectStore` would disappear while the account and its data stay at the provider.

## What deletes object stores

Object Storage's entry in the service catalog is in [`config/components/service-catalog`](../config/components/service-catalog). **Some changes to it erase the data of every project**, because the service catalog deletes what it installed:

| Change | Effect on `ObjectStore`s |
| --- | --- |
| A project deletes its entitlement, or the project is deleted | Deleted in that project |
| The provider denies a project | Deleted in that project |
| The `Service` moves out of `Published`, for example to `Deprecated` | Deleted in every project |
| The `Service` is deleted | Deleted in every project |
| `enablementPolicy.mode` changes to `GatedByProvider` | Deleted in every project without a recorded approval |
| The `object-store` resource is removed from the `ServiceConfiguration` | Deleted in every project |
| The `ObjectStore` CRD is deleted | Deleted in every project |
| Only the `ServiceConfiguration` is deleted or leaves `Published` | Kept, but new projects can't finish setup |

Two guards protect against doing this by mistake:

- **Removed from Git:** the `Service`, the `ServiceConfiguration` and the `ObjectStore` CRD have the annotation `kustomize.toolkit.fluxcd.io/prune: disabled`, so Flux leaves them in the cluster.
- **Edited in this repo:** `test/servicecatalog` fails in CI when an edit to the entry would delete data or remove the annotation.

They don't cover a patch in the `infra` repo, or a change made directly in a control plane.

## Stop new projects

To stop new projects from turning on the service without touching existing ones, leave no class marked as the default. In the platform control plane:

```sh
kubectl patch objectstorageclass <name> --type=merge -p '{"spec":{"default":false}}'
```

New projects then see that setup failed, and existing projects keep their storage. On-call is paged after 5 minutes. Setup finishes by itself once there is a default class again.

Don't change the phase or the enablement mode for this. Both delete data.

## Retire the service

**This erases the data of every project, and it can't be undone.** The order matters:

1. In one pull request, set `phase: Deprecated` in `service.yaml` and change `test/servicecatalog` to match. When it's deployed, every `ObjectStore` is deleted.
2. Wait until every project's entitlement is gone. In the project that owns the service, `datum-cloud`, no `ServiceConsumer` for `objectstorage-datumapis-com` may be left:

   ```sh
   kubectl get serviceconsumers
   ```

3. Remove the entry from Git. Because of the annotation, also delete the objects by hand in the platform control plane, the configuration first:

   ```sh
   kubectl delete serviceconfiguration objectstorage-datumapis-com
   kubectl delete services.services.miloapis.com objectstorage-datumapis-com
   ```

Don't delete the `Service` earlier. Entitlements would no longer wait for the provider, their `ServiceConsumer`s would stay behind, and the `ServiceConfiguration` couldn't finish deleting.

## What the provider controller must do

The service catalog creates a `ServiceConsumer` in the `datum-cloud` project for each project that turns on the service. The provider controller must:

1. Add the finalizer `services.miloapis.com/provider-teardown` to the `ServiceConsumer` before it creates the account.
2. When the `ObjectStore` is being deleted, remove the data and close the account. Then remove its finalizer from the `ObjectStore`.
3. Remove the finalizer from the `ServiceConsumer`.

Without the finalizer on the `ServiceConsumer`, the entitlement can disappear before the account is closed.
