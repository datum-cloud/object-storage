# Proposal

## Why

`ObjectStore` exists (#9), but nothing creates one: customers have no way to turn Object Storage on. The service catalog already installs and removes a service's resources in each project, so Object Storage only has to register with it and declare its `ObjectStore`.

The catalog also deletes what it installed when a service disappears from it. For Object Storage that means every customer's data, so removing the entry by accident must not have that effect.

Implements [#10](https://github.com/datum-cloud/object-storage/issues/10).

## What Changes

- Register Object Storage in the service catalog, so a project can turn it on without approval.
- Declare the `default` `ObjectStore`, which the catalog creates when a project turns the service on and deletes when it turns it off.
- Keep the catalog entry and the `ObjectStore` type in the cluster when they disappear from the deployed configuration by accident.
- Fail CI when an edit to the catalog entry would delete `ObjectStore`s.
- Run the service catalog in the e2e cluster, and test turning the service on and off against it.
- Document what deletes `ObjectStore`s and how to retire the service on purpose.

This departs from #10 in these ways:

| #10 | This change | Why |
|---|---|---|
| The Portal reads `ObjectStore` `Ready` | The Portal reads `SetupComplete` on the project's entitlement | Customers can't read `ObjectStore` (#9). A bucket's own `Ready` (#11) covers the time until the account exists |
| Milo's project purger skips cluster-scoped resources | It deletes them and waits for those with finalizers | Milo changed this in v0.36.12 |
| Doesn't mention accidental removal | Two guards | Removing the entry would erase every project's data |

Out of scope:

- The provider controller, including its finalizers and erasing the data.
- Changes to the service catalog. Its rules stay as they are: deprecating or deleting the service removes it from every project.
- Connecting only to projects that use the service. The catalog's library disconnects from a project when its teardown starts, so `Ready` could no longer report `Deleting`.
- An automated test of project deletion. It's checked by hand in staging.
- Quota (#13) and pricing (#26), which will extend the same `ServiceConfiguration`.
- Portal work (#21) and deploying to staging and production (#24).

## Capabilities

### New Capabilities

- `service-enablement`: how a project turns Object Storage on and off, what that creates and deletes, and what keeps projects' storage from being deleted by accident.

### Modified Capabilities

None. `object-store` already covers repeated requests from the catalog and deletions that are never blocked.

## Impact

- **Manifests:** a new `config/components/service-catalog` with a `Service` and a `ServiceConfiguration`, and one annotation on the `ObjectStore` CRD.
- **Code:** one marker on the `ObjectStore` type. No change to controllers or webhooks.
- **Tests and CI:** a Go test for the catalog entry, a new e2e suite, and the service catalog installed in the e2e cluster, which makes its setup slower.
- **Dependencies:** the published service-catalog release, used only in tests and pinned to the version production runs.
- **`infra` (#24):** deploys the component to the platform control plane. Deploying it lets every project in that environment turn the service on, so the default class and the provider controller must be there first.
- **Provider controller:** must hold each project's `ServiceConsumer` with the `services.miloapis.com/provider-teardown` finalizer until the account is closed.
- **Other issues to update:** #10 with the differences above, and #21 with the condition the Portal reads.
