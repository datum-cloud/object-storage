# Object stores

An `ObjectStore` is a project's account at the storage provider. Each project that turns on Object Storage has exactly one, named `default`, in its own control plane.

This page is for staff. **Customers must not get access to `ObjectStore`s**, because the status carries the provider's own messages.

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
