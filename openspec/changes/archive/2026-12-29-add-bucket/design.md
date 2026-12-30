# Design

## Context

See `proposal.md` for the motivation and `specs/` for the required behavior.

`ObjectStore` set the pattern for project resources: a multi-cluster controller on the leader, and webhooks that work on every replica without a connection to the project. `Bucket` follows it. The deletion checks are new, and what the service catalog and Milo do around them decides where they must sit.

**Turning the service off**, from the service catalog at v0.18.0:

```
ServiceEntitlement deleted
   1. delete the ServiceConsumer  -->  the catalog's consumer library stops the
   2. remove the quota grants          provider's controllers for the project and
   3. delete the ObjectStore           runs its teardown hook
```

Refusing step 3 comes after step 1. The data could already be gone, or, if the hook waits, nothing deletes the buckets any more.

**Deleting a project**, from Milo at v0.43.0: Milo deletes all namespaced objects, then the cluster-scoped ones, including the entitlement and the `ObjectStore`, and retries. These deletes go through admission webhooks like any others, while finalizers can still hold the buckets.

**What a webhook knows:** for a request to a project's control plane, Milo adds `iam.miloapis.com/parent-type: Project` and `iam.miloapis.com/parent-name: <project>` to the user's `extra` fields, whoever the caller is.

## Goals / Non-Goals

**Goals:**

- A refused deletion changes nothing.
- The checks work on every replica, and before the manager has connected to the project.
- An outage of our webhook can't stop other services from being turned off.

**Non-Goals:**

- Protecting data from a provider controller that ignores its contract.
- Protecting against deleting a CRD. Kubernetes then deletes the objects without calling webhooks.

## Decisions

### 1. Where each rule lives

Every rule in the `bucket` spec is in the CRD, so `Bucket` needs no webhook in this change.

| Rule | Layer |
|---|---|
| Characters, lengths, ranges, enums, number of tags, required fields | OpenAPI schema |
| Exactly one name field; name fields unchanged, including added or removed | CEL on `spec` |
| Reserved starts and ends of names | CEL on each name field |
| Object lock needs versioning; lock unchanged; versioning not removed | CEL on `spec` |
| `region` unchanged | CEL on the field |
| Retention needs the lock; exactly one of `days` or `years` | CEL on `objectLock` and `defaultRetention` |
| Tag keys and characters | CEL on `tags` |

Rules that compare optional fields with the old object sit on `spec`, because a transition rule on an optional field doesn't run when the field is added or removed. `objectLock` left out counts the same as `enabled: false`.

I tested these rules against a real API server before writing this. All of them fit CEL's cost limit, and a bucket with the largest allowed tags is accepted. The patterns:

- `bucketName`: `^[a-z0-9][a-z0-9-]*[a-z0-9]$`
- `bucketNamePrefix`: `^[a-z0-9][a-z0-9-]*$`
- tag keys and values: `^[\p{L}\p{Z}\p{N}_.:/=+@-]*$`

**Reserved names** come from [AWS's naming rules](https://docs.aws.amazon.com/AmazonS3/latest/userguide/bucketnamingrules.html). AWS also reserves the end `.mrap`, which can't occur because names have no dots. This rule wasn't part of the test above.

| Part of the name | Reserved | Applies to |
|---|---|---|
| Start | `xn--`, `sthree-`, `amzn-s3-demo-` | `bucketName`, `bucketNamePrefix` |
| End | `-s3alias`, `--ol-s3`, `--x-s3`, `--table-s3`, `-an` | `bucketName` |

The lists must be easy to change:

- **Each list is written once,** as a CEL list in one marker, next to the message that repeats it: `['xn--', 'sthree-'].exists(p, self.startsWith(p))`. The starts are on a string type that both name fields share. To change a list, edit that marker and run `task manifests`.
- **The rules run only when the name is first set,** with `optionalOldSelf`. Names can't change, so nothing is missed. Without this, reserving another name could block every update to an existing bucket that has it, including removing its finalizer.

**Alternative:** a list in the operator's configuration could change without a release. It would need a webhook on `Bucket`, and creating buckets would then depend on it being up.

**Alternative:** tags as a list of `key` and `value` would let the schema limit key lengths. A map is what the enhancement shows, matches labels, and turned out to be affordable.

### 2. Status and its owners

`bucketName`, `endpoint` and `ProviderReady` belong to the provider. `Ready` and `observedGeneration` belong to our controller. It writes them as the `ObjectStore` controller does: `Status().Update` on the object it just read, conflicts returned, and nothing written when nothing changed.

`Ready` is computed by a function with no API client, from the bucket and whether the `ObjectStore` is ready. The first match wins:

| # | Situation | `Ready` | Reason |
|---|---|---|---|
| 1 | Bucket is being deleted | `False` | `Deleting` |
| 2 | `ObjectStore` missing or not `Ready`, no `ProviderReady` | `False` | `SettingUp` |
| 3 | `ObjectStore` missing or not `Ready`, `ProviderReady` present | `False` | `ProviderUnavailable` |
| 4 | No `ProviderReady` | `False` | `Pending` |
| 5 | `ProviderReady` for another generation | `False` | `Updating` |
| 6 | `ProviderReady` not `True`, reason `NameTaken`, `UnsupportedRegion` or `ProviderUnavailable` | `False` | The same reason |
| 7 | `ProviderReady` not `True`, any other reason | `False` | `Failed` |
| 8 | Otherwise | `True` | `Ready` |

- It doesn't use `readyFromProvider`, which copies the provider's text. Every message is ours. Those for `NameTaken` and `UnsupportedRegion` include the name or region from the bucket's own `spec`.
- An unknown reason becomes `Failed`, because a reason can name the provider as easily as a message can.
- **Customers can also read `ProviderReady` itself.** We can't enforce what's in it, so the provider contract requires neutral text there, with raw errors in the provider's logs or its own resources. The comment on the `BucketProviderReady` constant says so.

### 3. The Bucket controller

It uses the multi-cluster builder for `Bucket`, and also watches `ObjectStore`. When an `ObjectStore`'s `Ready` status changes, or it's created or deleted, every bucket in that project is queued. A predicate drops other `ObjectStore` changes, because a project can have up to 1,000 buckets.

The controller reads the `ObjectStore` from the project's cache. Both types are in `PrestartInformers`. It uses the same workers and time limit as the `ObjectStore` controller, and adds no finalizer.

### 4. One check for every guard

`internal/projects` gets a check that answers "must this project's storage be kept?" from the admission request:

1. Get the project's name from the request's `extra` fields. If the parent isn't a `Project`, return an error.
2. Read that `Project` live from the platform. If it has a `deletionTimestamp`, the answer is no.
3. List `buckets` across all namespaces of the project live, with `limit=1`. If there is one, the answer is yes.

Any failure is an error, and the webhooks refuse the request. That includes a missing `Project` and a 404 for the list, which can mean that the type isn't served. The check stops itself after 8 seconds, within the webhook's default 10, so the caller gets a clear message.

It uses one REST client for all projects, as the class check does, and doesn't need a connection to the project. In `single` mode, it lists buckets in the one cluster. Requests there name no project, so there's no exemption for deleted projects.

The check can also start at step 2 with a project's name, for the `ServiceConsumer` guard. A `ServiceConsumer` is in the project that owns the service, so its request names that project, not the customer's. There, a `Project` that doesn't exist means that the storage isn't in use, because the service catalog deletes the records of projects that are gone.

An object that already has a `deletionTimestamp` can be deleted again without a check. The service catalog and Milo both repeat deletes, and there's nothing left to protect.

**Alternative for step 2:** checking whether the namespaces are being deleted. That depends on the order Milo works in, and someone inside the project could cause it.

### 5. The `ObjectStore` guard

`ObjectStore`'s validating webhook also handles `delete`. The rule and its message are in `internal/validation/objectstorage` as `ValidateObjectStoreDelete`, returned as `Invalid`.

It covers operator mistakes: deprecating the service, or removing the `object-store` declaration. In both cases the catalog leaves the `ServiceConsumer` alone, so refusing the deletion keeps everything working. The catalog retries, so the `ObjectStore` goes once the last bucket is gone. With retry backoff, that can take several minutes.

**Alternative:** a finalizer. It can't be cancelled, so a mistake in the catalog would leave every project's storage being deleted for good.

### 6. The guards on the service catalog's types

**Turning off the service.** A new webhook on `delete` of `services.miloapis.com/v1alpha1` `serviceentitlements`, served by our manager:

```yaml
matchConditions:
  - name: only-object-storage
    expression: >-
      oldObject.spec.serviceRef.name in
      ['objectstorage-datumapis-com', 'objectstorage.datumapis.com']
failurePolicy: Fail
```

- **The API server applies the filter,** so other services' entitlements never depend on our webhook being up. Both names are needed because the catalog accepts either one.
- **The handler checks the name again,** and allows anything else. If the filter is ever lost, other services still aren't refused while we're up.
- **It decodes the service catalog's own `ServiceEntitlement` type,** from `go.miloapis.com/service-catalog`. This repo imports Milo's types the same way. The handler stays a plain `admission.Handler`, because it controls the exact refusal and error messages.
- **The module and the end-to-end catalog share one version.** Renovate updates both in the "service catalog for e2e" group, which a person approves. Alone, the module could move ahead of production.
- **It answers with a plain refusal** (403) and the message from the spec, which customers see.
- **The name** is `vserviceentitlement.services.objectstorage.datumapis.com`, with the suffix that the unreachable-webhook alert relies on.

**Deleting the `ServiceConsumer`.** That starts the provider's teardown too. A second webhook on `delete` of `serviceconsumers` works the same way, with the same filter and the catalog's own type. It gets the project from `spec.consumerProjectRef.name`.

- **The catalog's own deletes pass.** It deletes a `ServiceConsumer` only when the entitlement is being deleted, or when the project is gone.
- **It closes a gap.** If a bucket is created just after turning off was accepted, the catalog's delete is refused and retried, and the teardown doesn't start until that bucket is gone.
- **Deleting the project that owns the service is refused** while customers have buckets. Nothing exempts it, because that would delete every customer's data.
- **The name** is `vserviceconsumer.services.objectstorage.datumapis.com`.

**The configurations are written by hand,** in `serviceentitlement.yaml` and `serviceconsumer.yaml` in `config/base/webhook`, each as a separate `ValidatingWebhookConfiguration`. Our `controller-gen` (v0.17.3) can't generate `matchConditions`. As separate files, the tests can load exactly what's deployed. The dev overlay's CA injection selects by kind, so it covers them.

**Alternatives:**

- **A newer `controller-gen`** can patch webhooks from a marker. It would regenerate every CRD in this change for one field.
- **A kustomize patch on the generated file.** The tests load the generated file directly, so they'd run without the filter.
- **A feature in the service catalog** would be the better long-term place, and would help other services. This change would have to wait for its release and rollout. It's a follow-up.

### 7. The provider contract

Some paths start the provider's teardown without passing any guard: denying a project, requiring approval, and deleting the `Service`. So `docs/object-stores.md` gets these requirements for the provider controller:

1. **Never erase data while the `ObjectStore` exists and isn't being deleted,** unless the `Project` is being deleted. A teardown hook that runs earlier must return an error, so that it's retried.
2. **Allow deleting a non-empty bucket when the `Project` or the `ObjectStore` is being deleted.** Milo deletes buckets before the `ObjectStore`, so checking only the `ObjectStore` would block project deletion for good. When the `Project` is being deleted, also delete locked object versions, by bypassing their Governance retention. Otherwise a lock could block deleting the project for years. Never bypass locks when only the bucket is being deleted.
3. **Keep `ProviderReady` on a `Bucket` neutral,** and set its `observedGeneration`.
4. **Act only on buckets in projects whose class names it.**

### 8. Protecting the type

Deleting the `Bucket` CRD deletes every bucket without calling a webhook. It gets the same `prune: disabled` annotation as `ObjectStore`, and `test/servicecatalog` checks it.

### 9. Tests

- **Schema:** envtest, one case per rule.
- **`Ready`:** a table-driven unit test, one case per row.
- **Guards:** extend `internal/projects/milo_test.go`. Its API servers don't add the project to requests, so its clients impersonate a user with the `extra` fields. The existing test deletes `ObjectStore`s directly and needs the same. They load the real `ServiceEntitlement` and `ServiceConsumer` CRDs from the service catalog's module, as they do for Milo's `Project`.
- **The deployed `Bucket` controller:** a `bucket` e2e suite, where a script plays the provider's part.
- **The real service catalog types:** the `service-enablement` e2e suite, which runs the real service catalog. If an upgrade ever changes the fields we filter on, this suite fails.

Real project deletion can't be tested here, because no Milo controller manager runs in these tests. It's a staging step.

## Risks / Trade-offs

- **[The provider ignores the contract]** Denying a project or deleting the `Service` could still erase data. → It's documented before the provider is written, and staging checks it.
- **[A bucket is created while the service is being turned off]** The entitlement's check passes, then the bucket appears. → The `ServiceConsumer` guard refuses, so the teardown doesn't start. The entitlement stays in deletion until that bucket is gone. Only a bucket created after the `ServiceConsumer`'s deletion was accepted depends on requirement 1 of the contract.
- **[A service that depends on Object Storage is turned off]** The catalog would delete our entitlement as a dependency, get refused, and leave that service in deletion until the buckets are gone. → I found no such service in the repos I have locally. The guide mentions it.
- **[The service catalog renames a field]** The API server can't evaluate the filter, and with `failurePolicy: Fail` it refuses to delete any service's entitlement or `ServiceConsumer`. A new API version, or a new resource name, would skip the guard instead. → When the pinned version is raised, the build or `milo_test.go` fails in that pull request, and the e2e suite covers it with the real catalog.
- **[A tag edit makes a working bucket not ready for a moment]** → That's what #11 asks for. The `Updating` message says that the bucket can still be used.
- **[More memory]** The leader caches every bucket of every project. → The objects are small, and `infra` watches the limit.
- **[Customers with large buckets must empty them first]** → That's the decision. Deleting the project remains the way to erase everything at once.

## Migration Plan

1. Release this repo. No buckets exist, so nothing changes for projects that already use the service.
2. In `infra`, make sure that CA injection covers `object-storage-service-entitlement` and `object-storage-service-consumer`, or turning off Object Storage is refused everywhere. Check the manager's memory limit. Its identity must be able to list `buckets` and write their status in every project.
3. In staging, in a project with a bucket: check that turning off and deleting its `ServiceConsumer` are refused, that another service can be turned off, and that deleting the bucket makes turning off work.
4. In staging, delete a project that has a bucket held by a finalizer. Check that its entitlement and `ObjectStore` are deleted, and that the project finishes once the finalizers are removed.
5. Repeat steps 3 and 4 with the provider controller and a bucket that holds data before customers can create buckets.

**To roll back,** deploy the previous version and delete the `object-storage-service-entitlement` and `object-storage-service-consumer` configurations. If they stay without a handler, turning off Object Storage is refused. Keep the `Bucket` CRD if any bucket exists, because removing it deletes them.
