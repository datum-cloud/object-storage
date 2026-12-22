# Proposal

## Why

A project that turns on Object Storage needs one storage account at the provider. `ObjectStore` represents that account: creating it asks the provider to set the account up, and deleting it asks the provider to remove everything. Turning the service on (#10) and buckets (#11) both depend on it.

Once projects use a class, two gaps left by #8 start to affect customers: nobody is paged when there is no default class, and a class that projects depend on can be deleted.

Implements [#9](https://github.com/datum-cloud/object-storage/issues/9), including its follow-ups from #8.

## What Changes

- Add the cluster-scoped `ObjectStore` resource, which lives in each project's control plane. A project can have only one, named `default`.
- Give a new `ObjectStore` the default class, and never change it afterwards. Creation is rejected when there is no usable class.
- Add two status conditions with one owner each: `ProviderReady`, written by the provider controller, and `Ready`, written by a new controller in this repo.
- Connect the manager to every project's control plane, so the controller can reach each `ObjectStore`. A setting chooses between a single cluster, for development and tests, and real Milo projects.
- Refuse to delete a class while any project's `ObjectStore` uses it.
- Page on-call when no class is the default, including when the only class is deleted.
- Document both for operators.

This departs from #9 in these ways:

| #9 | This change | Why |
|---|---|---|
| Customers read `ObjectStore` | Only staff read it | Decided while planning this change |
| `Ready` never contains the provider's wording | `Ready` carries the provider's reason and message | Safe because only staff read it, and it says what went wrong |
| `Ready` starts as `Unknown` | Starts as `False`, reason `Pending` | Same as `ObjectStorageClass` |
| `Ready` needs `ProviderReady` for the current generation | Any generation counts | The only field in `spec` can't change, so the provider's last result still holds |
| `Ready` needs the class to exist | The class is checked only on creation | Classes in use can't be deleted, and a mistake with a class shouldn't mark every project's storage as down |
| A `RequiresProvider` condition | Left out | `Pending` already means that no provider has reported |
| Deletion isn't mentioned | `Ready` is `False` with reason `Deleting` | Otherwise storage would look ready while it's being erased |
| A provider finalizer could protect a class | The deletion is refused at admission | A refused deletion changes nothing; a held one can't be cancelled |

Out of scope:

- Creating and deleting the `ObjectStore` when the service is turned on or off (#10).
- Connecting only to projects that use the service. It needs the service catalog entry from #10.
- The provider controller, including the storage account, `ProviderReady` and its cleanup finalizer.
- IAM roles (#16). They must not let customers read `ObjectStore`.
- How customers see that their storage is being set up (#10, #21).
- Deploying to staging or production, which happens in the `infra` repo (#24).

## Capabilities

### New Capabilities

- `object-store`: the one storage account each project has, which class it uses, and how staff see whether it's ready.

### Modified Capabilities

- `object-storage-class`: a class in use can't be deleted, and on-call is paged when no class is the default.

## Impact

- **API:** one new CRD. Deleting an `ObjectStorageClass` can now be refused.
- **Code:** new types in `api/objectstorage/v1alpha1`; rules in `internal/validation/objectstorage`; a defaulting and validating webhook for `ObjectStore` and a deletion check in the class webhook; an `ObjectStore` controller; a `discovery` setting in `internal/config`; and multi-project wiring in `cmd/object-storage/cmd/operator.go`.
- **Dependencies:** `go.miloapis.com/milo` and `sigs.k8s.io/multicluster-runtime`, which compute and service-catalog already use.
- **Manifests:** generated CRD, webhook configurations, and manager RBAC (read `objectstores` and `projects`, write `objectstores/status`).
- **Monitoring:** the critical `ObjectStorageNoDefaultClass` alert, using metrics that #8 already exports.
- **`infra`:** must set `discovery.mode: milo`, give the manager access to `ObjectStore`s in projects, and raise its memory limit, because it now keeps a connection to every project.
- **Provider controller:** acts only on `ObjectStore`s whose class names it in `spec.provider`, imports the condition constants, writes only `ProviderReady`, and adds its own finalizer.
- **Other issues to update:** #10 (the Portal can't read readiness from `ObjectStore`), #11 (a bucket's message must not copy one from `ObjectStore`), and #16 (viewers must not read `ObjectStore`).
