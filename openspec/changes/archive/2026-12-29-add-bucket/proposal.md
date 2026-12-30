# Proposal

## Why

Customers can turn on Object Storage, but they can't create a bucket yet. `Bucket` is the resource they manage from the Portal and `datumctl`.

Buckets also mean that projects hold data. Today, one delete of the project's `ServiceEntitlement` would erase all of it.

Implements [#11](https://github.com/datum-cloud/object-storage/issues/11), and the schema rules of [#12](https://github.com/datum-cloud/object-storage/issues/12).

## What Changes

- Add the namespaced `Bucket` resource, which lives in each project's control plane: S3 name, region, versioning, object lock and tags.
- Reject invalid buckets and changes that can't be applied, when they're submitted.
- Add a controller that sets `Ready` from the provider's report and the project's `ObjectStore`, with messages that never reveal the provider.
- **BREAKING:** refuse to turn off Object Storage while the project has a bucket. Today it's always accepted, and deletes everything.
- **BREAKING:** refuse to delete the project's `ObjectStore` while the project has a bucket.
- **BREAKING:** refuse to delete Object Storage's `ServiceConsumer`, the service's own record of a project, while that project has a bucket. Deleting it starts the provider's teardown.
- Allow all three when the project itself is being deleted.
- Protect the `Bucket` CRD, which is deployed from Git, from being deleted if it's ever removed from there. Deleting the CRD would delete every bucket that customers created through the API. `ObjectStore`'s CRD already has this protection.
- Document buckets, and what the provider controller must do so that the data is really protected.

This departs from the issues and the enhancement in these ways:

| Source | It says | This change | Why |
|---|---|---|---|
| #11 | Turning off is accepted, and finishes once the last bucket is deleted | It's refused until the last bucket is gone | The service catalog starts the provider's teardown before it deletes the `ObjectStore`, so by then it's too late to protect the data. An accepted deletion can't be cancelled either |
| Enhancement | Turning off is never blocked, and deletes everything | Only deleting the project does that | One action shouldn't erase all of a project's data while the project lives on |
| #12 | Schema rules come later | They're part of this change | Buckets that break the rules could be stored in between |
| #12 | The message for `Compliance` retention says it's planned for v2 | It lists `Governance` as the only supported value | A schema enum also shows the allowed values to the Portal and other clients |
| #12 | IP addresses are rejected as names | No separate rule | Names can't contain dots |

Out of scope:

- Checking that the project has an `ObjectStore` when a bucket is created, and the end-to-end rejection tests (#12).
- Quota (#13), IAM (#16) and activity policies (#17).
- Creating buckets at the provider, checking that an exact name is free, and checking that a bucket is empty. These belong to the provider controller.
- A way for staff to erase a project's storage and keep the project. For unpaid accounts, staff suspend the project and then delete it.
- A general "don't turn off while resources exist" feature in the service catalog.

## Capabilities

### New Capabilities

- `bucket`: what customers can ask for in a bucket, which changes are allowed, and how they see whether it's ready.

### Modified Capabilities

- `object-store`: it can't be deleted while the project has buckets, unless the project is being deleted.
- `service-enablement`: Object Storage can't be turned off while the project has buckets, retiring the service keeps the storage of projects that have them, and the `Bucket` type is protected from being undeployed.

## Impact

- **API:** one new CRD. Deleting an `ObjectStore`, or Object Storage's `ServiceEntitlement` or `ServiceConsumer`, can now be refused.
- **Code:** new types in `api/objectstorage/v1alpha1`, a `Bucket` controller, a live check for buckets in `internal/projects`, a deletion check in the `ObjectStore` webhook, and new webhooks for `ServiceEntitlement` and `ServiceConsumer`.
- **Service catalog:** no change to its code. This repo registers webhooks on its `ServiceEntitlement` and `ServiceConsumer` types, so it depends on their group, version, `spec.serviceRef.name` and `spec.consumerProjectRef.name`. It imports the types from the service catalog's Go module.
- **Dependencies:** adds `go.miloapis.com/service-catalog` v0.18.0, the version the end-to-end tests already use. It also raises the Ginkgo and Gomega test libraries.
- **Manifests:** the CRD, manager RBAC for `buckets`, and two more webhook configurations.
- **`infra`:** must inject the webhook CA into the new webhook configurations, and allow for more manager memory, because it caches every project's buckets.
- **Provider controller:** has new requirements, listed in `docs/object-stores.md`. Without them, some operator mistakes can still erase data.
- **Other issues to update:** #11, #12, and the enhancement.
