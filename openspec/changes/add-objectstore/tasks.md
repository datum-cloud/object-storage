# Tasks

## 1. API type and schema rules

- [x] 1.1 Add `api/objectstorage/v1alpha1/objectstore_types.go` with the type, its list, `spec.objectStorageClassRef.name`, status conditions and `observedGeneration`, the CEL rules for the name and the immutable reference (design decision 1), the condition constants (decision 9), the class, ready and age columns, the cluster scope and `parent-contexts=Project` markers, and the `SchemeBuilder` registration. Declare `spec` and `objectStorageClassRef` without `omitempty`. In the comment on `ObjectStoreProviderReady`, say that only the provider controller named in `spec.provider` of the `ObjectStore`'s class writes it, and that others must ignore the `ObjectStore` (decision 6). Verify with `go build ./...`.
- [x] 1.2 Run `task generate && task manifests`. Verify that the CRD is in `config/base/crd/bases` and its kustomization, that it requires `spec`, `objectStorageClassRef` and a non-empty `name`, and that both CEL rules and the `Project` annotation are present.
- [x] 1.3 Add envtest tests for the schema. Verify that a name other than `default`, a missing or empty class and a changed class are rejected with the expected messages, and that adding a finalizer or a label is accepted.
- [x] 1.4 Add `config/samples/objectstorage_v1alpha1_objectstore.yaml` with an empty `spec` and list it in the samples kustomization. Verify with `kustomize build config/samples`.

## 2. ObjectStore admission

- [x] 2.1 Add the rules to `internal/validation/objectstorage/objectstore.go`: choosing the default class and checking a named one (design decision 2). Verify with table-driven tests that cover one default, two defaults, no default, a default being deleted, a default that isn't ready, and a named class that exists, doesn't exist or is being deleted, with exact messages. Include a test that the message for a missing default contains no class or provider name.
- [x] 2.2 Add `internal/webhook/objectstorage/v1alpha1/objectstore_webhook.go` with the defaulting webhook (create and update) and the validating webhook (create), reading classes through `GetAPIReader()`, with the names from decision 9 and `serviceName=object-storage-webhook`. Verify with unit tests on a fake client that an empty class is filled in on create and restored from the old object on update, that a given class is never changed, that rule failures are `Invalid` errors, that a read failure is an internal error, and that updates don't read classes.
- [x] 2.3 Register the webhooks in `cmd/object-storage/cmd/operator.go` and run `task manifests`. Verify that both webhook configurations include `objectstores` and that `kustomize build config/overlays/dev` succeeds.
- [x] 2.4 Add an envtest suite that installs the webhooks. Verify that applying `spec: {}` with forced server-side apply stores the default class, and that applying it again after the default changes, and again with no default, succeeds and keeps the class.

## 3. Project wiring

- [x] 3.1 Add `go.miloapis.com/milo` and `sigs.k8s.io/multicluster-runtime` at versions that match this repo's `controller-runtime` and Kubernetes versions. Verify with `go mod tidy`, `go build ./...` and the existing tests.
- [x] 3.2 Add `discovery.mode` (`single` or `milo`, default `single`) to `ObjectStorageOperator`, and run `task generate`. Verify with unit tests that it defaults to `single` and that an unknown mode is an error.
- [x] 3.3 Wrap the manager as a multi-cluster manager in `operator.go`, with the provider chosen by the mode and the Milo options from design decision 5, and log the mode at startup. Add the RBAC marker for reading `projects`. Verify that the manager starts in the dev overlay in `single` mode, that the class controller and webhooks still work, and that the instrumentation adoption test passes.

## 4. ObjectStore controller

- [x] 4.1 Move the part of the class's `Ready` computation that both kinds share into one function (design decision 6). Verify that the existing class tests pass without changes to what they expect.
- [x] 4.2 Add the function that computes an `ObjectStore`'s `Ready`, including `Deleting`. Verify with a table-driven test covering every row of the table in decision 6, `ProviderReady` for an older generation, and deletion while `ProviderReady` is `True`.
- [x] 4.3 Add the `ObjectStore` controller with the multi-cluster builder, its RBAC markers (`get`, `list`, `watch` on `objectstores`, `update` on their status), and its registration in `operator.go`. Verify with envtest that `Ready` starts as `Pending`, follows `ProviderReady` to `True` and back, becomes `Deleting` while a test finalizer holds the object, that a stale update gets a conflict and keeps the provider's newer condition, that no finalizer is added, and that the resource version stops changing once the status is settled.
- [x] 4.4 Test the Milo mode with one envtest API server as the platform and one for each of two projects, behind a proxy that maps the `/projects/<name>/control-plane` path to the right server, using the real Milo provider. Verify that each project's `ObjectStore` gets its own `Ready`, that classes are read only from the platform, that a project added later is picked up without a restart, that an unreachable project doesn't stop the other, and that an `ObjectStore` can be created before the controller has connected to its project. Keep the added test time to about a minute.

## 5. Class deletion guard

- [x] 5.1 Add the check that finds a project using a class (design decision 4), behind an interface, with a version for each discovery mode. Verify with tests against the proxy from 4.4 or an HTTP test server that it finds a user, including one that is being deleted or in a project that isn't ready, that it reports none when there is none, that an unreadable project and running out of time are errors, that it never runs more than 20 requests at once, and that a user is reported even if another project can't be read.
- [x] 5.2 Add `delete` to the class's validating webhook with `timeoutSeconds=30`, and the rule and messages to `internal/validation/objectstorage`. Update the comment on `ValidateDelete`, which says deletes aren't validated. Verify with unit tests that a class in use is refused with the project's name, an uncertain check is refused with its reason, and an unused class can be deleted, including the default.
- [x] 5.3 Run `task manifests`. Verify that the class webhook lists `DELETE` and the timeout, and that `kustomize build config/overlays/dev` succeeds.
- [x] 5.4 Add deleting a class to `docs/object-storage-classes.md`: when it's refused, how to read the message, and what it means for a class removed from `infra`. Verify that it matches the messages in the code.

## 6. Missing default alert

- [x] 6.1 Add the critical `ObjectStorageNoDefaultClass` alert from design decision 8 to `vmrule.yaml`. Verify with promtool tests that it fires after 5 minutes and not before, when classes exist without a default and when the only class is deleted, and that it stays quiet with a default, during a switch shorter than 5 minutes, where no class was ever added, when the exporter is down, and for another cluster that has a default. Work out the expected times from the rule, then run `task test:alerts`.
- [x] 6.2 Add its section to `docs/runbooks/README.md`: how to see the classes, how to mark one as the default, how to recreate a deleted class, and that the alert stops after 30 days. Correct the text in `ObjectStorageDefaultClassNotReady` and the operator guide that says a missing default isn't covered, and say in the guide that a switch longer than 5 minutes pages. Verify that `runbook_url` matches the heading.

## 7. End-to-end tests and documentation

- [x] 7.1 Add the chainsaw suite `test/e2e/objectstore`, set to not run concurrently because the default class is cluster-wide. Cover rejection without a default class, the injected class, a rejected second name, a rejected class change, applying the original request again after a default switch, `Ready` going from `Pending` to `Ready` and to `Deleting`, a refused deletion of the class in use, and deleting the class once the `ObjectStore` is gone. Verify with `task dev:deploy && task dev:redeploy`, then the `objectstore` and `objectstorageclass` suites. If no cluster is running, ask the user to create one with `task dev:setup`.
- [x] 7.2 Add `docs/object-stores.md` for staff and link it from `README.md`: what an `ObjectStore` is, who creates it, how to read its status, what each reason means, that deleting it erases the project's data, and that customers must not get access to it. Verify every command against the dev cluster.
- [x] 7.3 Update `CLAUDE.md`: the two discovery modes, that project resources use the multi-cluster builder, that webhooks must not depend on a connection to a project, and `ObjectStore` as the reference for project resources. Verify that it matches the code.

## 8. Integration check

- [x] 8.1 Run `task generate && task manifests`, then `task build`, `task test`, `task lint`, `task test:alerts`, `kustomize build config/overlays/dev` and `kustomize build config/samples`. Verify that all of them pass and that regenerating leaves no uncommitted differences in generated files.

## Workflow follow-up

- Archive the change once it has been reviewed.
- Update #9 with the differences listed in the proposal.
- Update #10: the Portal can't read readiness from `ObjectStore`, and the connection and the deletion check can be limited to projects that use the service.
- Update #11: a bucket's `Ready` message must not copy anything from `ObjectStore`.
- Update #16: customers must not be able to read `ObjectStore`.
- In the `infra` repo: follow the migration plan in the design.
- In the provider repo: act only on `ObjectStore`s whose class names this provider in `spec.provider`, write only `ProviderReady`, and add a finalizer before creating the storage account.
