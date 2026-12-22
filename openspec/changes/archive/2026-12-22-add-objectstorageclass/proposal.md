# Proposal

## Why

The Object Storage service must work with any storage provider without holding provider-specific fields. It needs a resource that lets operators name the provider controller in charge, point at that provider's configuration, choose which one new projects get, and see whether it's ready. `ObjectStore` (#9) can't be built until this exists.

Implements [#8](https://github.com/datum-cloud/object-storage/issues/8).

## What Changes

- Add the cluster-scoped `ObjectStorageClass` resource to `objectstorage.datumapis.com/v1alpha1`, with a required `spec.provider` and `spec.parametersRef` (`group`, `kind`, `name`).
- Make `provider` and `parametersRef` immutable.
- Mark the default class with the field `spec.default`, and reject a second default at admission.
- Reject a class that points at the same configuration as an existing one.
- Add two status conditions with one owner each: `ProviderReady`, written by the provider controller, and `Ready`, written by a new controller in this repo. `Ready` is `True` while the provider is ready, and switching the default doesn't change it.
- Publish the condition types and reasons as constants.
- Show the provider, default and readiness when listing classes.
- Page on-call when the default class hasn't been ready for 5 minutes, because new projects then can't get storage. This adds a critical alert, a runbook section, and the `kube-state-metrics` configuration the alert reads. It needs no Go code.
- Hide the type from API discovery in organization, project and user contexts.
- Document how an operator adds a class and switches the default.
- Record in `CLAUDE.md` that validation uses CEL where it can, and Go only where it can't.

This departs from #8 and the enhancement in three ways:

| #8 and the enhancement | This change | Why |
|---|---|---|
| The default is marked by a label | `spec.default` | A label change doesn't change the object's generation, so nobody could tell whether the provider had seen it |
| No controller in this repo; the provider sets the status | A controller sets `Ready` from `ProviderReady` | Readers get one condition to check, as #9 plans for `ObjectStore` |
| Doesn't mention immutability or duplicates | Both are enforced | Projects depend on the class staying the same |

Out of scope:

- The provider controller and its configuration resource.
- Injecting the default class into `ObjectStore` (#9).
- IAM roles and protected resources (#16).
- Protecting a class that is in use from deletion, and alerting when no class is the default. Both belong with #9, because no project can use a class before it.
- Deploying a class to staging or production, which happens in the `infra` repo.

## Capabilities

### New Capabilities

- `object-storage-class`: how operators register a storage provider with the service, choose the default for new projects, and see whether the provider is ready.

### Modified Capabilities

None.

## Impact

- **API:** one new CRD. Nothing existing changes.
- **Code:** new types in `api/objectstorage/v1alpha1`, cross-object rules in `internal/validation/objectstorage`, a validating webhook in `internal/webhook/objectstorage/v1alpha1`, a controller in `internal/controller/objectstorage`, and their registration in `cmd/object-storage/cmd/operator.go`.
- **Manifests:** generated CRD, webhook configuration and manager RBAC (read `objectstorageclasses`, write their status).
- **Monitoring:** a `config/resources-metrics` component that tells the shared collector which class fields to export, and the `ObjectStorageDefaultClassNotReady` alert in `config/components/prometheus-controller-manager`.
- **`infra`:** must deploy `config/resources-metrics`, as it does for billing. The alert can't fire until then.
- **Tests and docs:** unit, envtest and promtool tests, a runbook section, a new `objectstorageclass` chainsaw suite (also listed in #18), a sample, an operator guide and `CLAUDE.md`.
- **Provider controller:** imports the condition constants and writes only `ProviderReady`.
- **#9:** must find the default by `spec.default` instead of by label.
