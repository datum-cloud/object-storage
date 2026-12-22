# Tasks

## 1. The service catalog in the e2e cluster

- [x] 1.1 Add `hack/service-catalog/kustomization.yaml` with the pinned release (design decision 4) and a `dev:service-catalog` task that applies it and waits for the deployment and the webhook certificate. Verify in the test-infra cluster that the operator stays running next to Object Storage for 5 minutes without restarts, and that the `objectstore` and `objectstorageclass` suites still pass. **If they can't run together, stop and ask the user before choosing another approach.**
- [x] 1.2 Run `task dev:service-catalog` in `.github/workflows/e2e.yaml` after `dev:setup`, and collect the operator's logs and pods in the debug step. Verify that the workflow's commands run locally in the same order.

## 2. The catalog entry

- [x] 2.1 Add `config/components/service-catalog` with `service.yaml`, `service-configuration.yaml` and its kustomization, using the values in design decision 1, and the prune annotation on both objects (decision 2). Include a comment in each file saying which edits delete every project's data. Verify with `kustomize build config/components/service-catalog`, and by applying it to the e2e cluster, where the catalog's webhooks must accept both objects.
- [x] 2.2 Add the prune annotation marker to `ObjectStore` in `api/objectstorage/v1alpha1/objectstore_types.go`, with a comment that explains it, and run `task manifests`. Verify that the generated CRD has the annotation and still has `parent-contexts: Project`, and that nothing else changed.
- [x] 2.3 Add `test/servicecatalog/entry_test.go` with the checks in design decision 3. Put the checks in a function that takes the parsed objects and returns the problems. Verify that the real files pass, and with table-driven cases that each of these fails with the expected message: a missing annotation on each of the three objects, each phase other than `Published`, `GatedByProvider`, a removed or renamed declaration, a renamed, second or non-empty `ObjectStore`, and a file missing from the kustomization. Verify that a changed description passes.

## 3. End-to-end suite

- [x] 3.1 Add the chainsaw suite `test/e2e/service-enablement` for turning the service on (design decision 5, steps 1 to 3): nothing is created before the entitlement, setup fails without a default class and recovers when one is added, exactly one `ObjectStore` exists with the default class, and `SetupComplete` is `True` while the `ObjectStore` is still `Pending`. Verify with `task test:e2e -- service-enablement`.
- [x] 3.2 Extend the suite with turning the service off (steps 4 to 6): with the provider's finalizers set, the `ObjectStore` is being deleted while the entitlement and the `ServiceConsumer` remain; without them, all three are gone. Add cleanup that removes the finalizers if a step fails. Verify that the suite passes twice in a row on the same cluster, and that the cluster is clean after a run that is made to fail halfway.

## 4. Documentation

- [x] 4.1 Update `docs/object-stores.md`: how a project turns the service on and off, how to read the entitlement, everything that deletes `ObjectStore`s (the table in the design's Context), what the two guards cover and what they don't, how to stop new projects without deleting anything, how to retire the service on purpose, and what the provider controller must do with the `ServiceConsumer`. Link it from the comments in 2.1 and the messages in 2.3. Verify every command against the e2e cluster.
- [x] 4.2 Update `CLAUDE.md`: the new component and folders in the repo layout, `task dev:service-catalog` in the verification commands, and a rule that edits to the catalog entry can delete every project's data. Verify that it matches the repo.

## 5. Integration check

- [x] 5.1 Run `task generate && task manifests`, `task build`, `task test`, `task lint`, `kustomize build config/overlays/dev` and every e2e suite in one run. Verify that all of them pass and that regenerating leaves no differences in generated files.

## Workflow follow-up

- Archive the change once it has been reviewed.
- Update #10 with the differences listed in the proposal, and #21 with the condition the Portal reads.
- In `infra` (#24): follow the migration plan in the design, including the two manual checks (deleting a project in staging, and Flux keeping the annotated objects).
- In the provider repo: hold the `ServiceConsumer` with `services.miloapis.com/provider-teardown` until the account is closed.
