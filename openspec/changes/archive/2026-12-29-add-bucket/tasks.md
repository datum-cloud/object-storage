# Tasks

## 1. API type and schema rules

- [x] 1.1 Add `api/objectstorage/v1alpha1/bucket_types.go`: the namespaced type and its list, the `spec` and `status` fields, the schema and CEL rules from design decision 1, the condition and reason constants from decision 2, the S3 name, region, ready and age columns, the `parent-contexts=Project` and `prune=disabled` annotations, and the `SchemeBuilder` registration. Declare `spec` without `omitempty`. The comment on `BucketProviderReady` says who writes it, that customers can read it, and that it must not reveal the provider. Verify with `go build ./...`.
- [x] 1.2 Run `task generate && task manifests`. Verify that the CRD is in `config/base/crd/bases` and its kustomization, requires `spec` and `region`, and has both annotations.
- [x] 1.3 Add envtest tests for the schema, with one case for each scenario in the `bucket` spec from "S3 name is chosen in one of two ways" to "Tags follow S3 limits". Check the field and the message of each rejection. Include 50 tags of the largest size, and adding a label or a finalizer to a bucket with every option set.
- [x] 1.4 Add `config/samples/objectstorage_v1alpha1_bucket.yaml` with every option, and list it in the samples kustomization. Verify with `kustomize build config/samples`, and that an envtest or the dev cluster accepts it.
- [x] 1.5 Add the `Bucket` CRD to the annotation check in `test/servicecatalog`, with a case in `TestProblems` that removes it. Verify that the case fails with a message naming the CRD, and that `task test` passes.
- [x] 1.6 Add the reserved names from design decision 1 to both name fields, with each list written once, and run `task manifests`. Verify with envtest cases for every reserved start and end, checking the field and the message, and for the accepted names in the spec. Verify that a bucket whose name is reserved after it was created can still change its tags and finalizers.

## 2. Bucket controller

- [x] 2.1 Add the function that computes a bucket's `Ready` (design decision 2). Verify with a table-driven test covering all eight rows, `ProviderReady` `Unknown`, `NameTaken` for an older generation, and deletion while everything is ready. Assert the exact messages, and that a provider's reason and message that name a provider appear in none of them.
- [x] 2.2 Add the `Bucket` controller with the multi-cluster builder, the `ObjectStore` watch and its predicate (decision 3), and its RBAC markers (`get`, `list`, `watch` on `buckets`, `update` on their status). Add `Bucket` to `PrestartInformers`, register the controller in `operator.go`, and run `task manifests`. Verify with envtest that `Ready` goes from `SettingUp` to `Pending`, `Ready`, `Updating` after a tag change, and `Deleting`; that it follows the `ObjectStore` both ways without a change to the bucket; that the provider's `bucketName`, `endpoint` and condition are kept; that a stale update gets a conflict; and that the resource version settles.
- [x] 2.3 Extend `internal/projects/milo_test.go`. Verify that buckets in two projects and two namespaces get their own `Ready`, and that an `ObjectStore` that stops being ready affects only its own project.
- [x] 2.4 Add `docs/buckets.md` for staff and link it from `README.md`: the fields and what can change later, the status, what each reason means and what to check. Verify that the reasons and messages match the code.
- [x] 2.5 Add the `bucket` e2e suite. A script writes `bucketName`, `endpoint` and `ProviderReady` as a provider would. Verify each step's `Ready`: `SettingUp`, `Pending`, `True`, `Updating` after a tag change, `True`, `NameTaken`, `Failed` for an unknown reason without the provider's text, `ProviderUnavailable` and recovery when the `ObjectStore` changes, `Deleting`, then gone. Verify that the provider's fields are never changed. Run `task test:e2e -- bucket`.

## 3. ObjectStore guard

- [x] 3.1 Add the check from design decision 4 to `internal/projects`, behind an interface, for both discovery modes, sharing the REST client code with the class check. Verify with tests that it finds a bucket in any namespace and one being deleted; reports none for an empty project; ignores other projects' buckets; exempts a project being deleted; and returns an error for a request without a project, a parent that isn't a `Project`, a `Project` that is missing or unreadable, a 404 or a server error from the list, and running out of time.
- [x] 3.2 Add `delete` to the `ObjectStore` validating webhook, with `ValidateObjectStoreDelete` in `internal/validation/objectstorage` (decision 5). Update the comments that say deletes are never blocked, and run `task manifests`. Verify with unit tests that a project with buckets is refused with the message, an uncertain check is an internal error, and an `ObjectStore` that is already being deleted isn't checked.
- [x] 3.3 In `milo_test.go`, make the project clients send the project in the user's `extra` fields, as Milo does. Verify that deleting an `ObjectStore` is refused with a bucket, accepted without one, accepted with a bucket once the `Project` is being deleted, and refused while the project can't be read.
- [x] 3.4 Add to the `objectstore` e2e suite: with a bucket, deleting the `ObjectStore` is refused, and after the bucket is deleted it works. Verify with `task dev:deploy && task dev:redeploy`, then `task test:e2e -- objectstore`. If no cluster is running, ask the user to create one with `task dev:setup`.

## 4. Entitlement guard

- [x] 4.1 Add the handler in `internal/webhook/services/v1alpha1` (design decision 6) and register it in `operator.go`. Verify with unit tests that both names of the service are checked, any other name is allowed without a check, a project with buckets is refused with the exact message from the spec, an uncertain check is refused, and an entitlement that is already being deleted is allowed.
- [x] 4.2 Add `config/base/webhook/serviceentitlement.yaml` with the filter, and list it in the kustomization. Verify that `kustomize build config/overlays/dev` gives it the right Service, namespace and CA annotation, and that `task manifests` leaves it alone.
- [x] 4.3 In `milo_test.go`, load that file and a minimal `ServiceEntitlement` CRD from `testdata` (replaced in 4.5). Verify that turning off is refused with a bucket for both names, accepted without one, and accepted with a bucket once the `Project` is being deleted. Stop the webhook server and verify that another service's entitlement can still be deleted, and that Object Storage's can't.
- [x] 4.4 Extend the `service-enablement` e2e suite: with a bucket, deleting the entitlement is refused with the message, and the entitlement, `ServiceConsumer` and `ObjectStore` aren't being deleted. After the bucket is deleted, the existing steps for turning off pass. Verify with `task dev:service-catalog`, then `task test:e2e -- service-enablement`.
- [x] 4.5 Import `ServiceEntitlement` from `go.miloapis.com/service-catalog` at the version in `hack/service-catalog`, and use it in the handler and its tests instead of the hand-written struct. In `milo_test.go`, load the real CRD from the module and delete `testdata/serviceentitlements.yaml`. Verify that the existing webhook and Milo tests pass with their expectations unchanged.
- [x] 4.6 In `renovate.json`, add the module to the "service catalog for e2e" group, and update "External versions" in `CLAUDE.md` and the comment in `hack/service-catalog/kustomization.yaml`. Verify with Renovate's config validator.
- [x] 4.7 Extend the shared check to take a project's name (design decision 4), and add the `ServiceConsumer` handler (decision 6). Verify with unit tests for every scenario in the spec, both names of the service, another service, and a `ServiceConsumer` that is already being deleted.
- [x] 4.8 Add `config/base/webhook/serviceconsumer.yaml` and cover it in `milo_test.go`. Verify that the deletion is refused with a bucket, accepted without one, while the project is being deleted and once it's gone, and refused while the project can't be read or the operator is down. Verify that another service's `ServiceConsumer` can be deleted while the operator is down, and that a bucket created after the entitlement's deletion was accepted keeps the `ServiceConsumer`.
- [x] 4.9 In the `service-enablement` e2e suite, delete the `ServiceConsumer` directly while there is a bucket. Verify that it's refused and that nothing is being deleted.

## 5. Operator documentation

- [x] 5.1 Update `docs/object-stores.md`: turning off is refused while there are buckets; deleting the project is the only way to erase everything at once; the effect of each row in "What deletes object stores" on projects with and without buckets, and which rows depend on the provider; what retiring the service does now; how staff handle unpaid accounts; and a service that depends on Object Storage. Verify every row against the design and the service catalog's code.
- [x] 5.2 Add the provider contract from design decision 7 to "What the provider controller must do" in the same file. Verify that all four requirements are there.
- [x] 5.3 Update `CLAUDE.md`: `Bucket` as the reference for a resource customers can read (own messages, generation check); the project check for webhooks that need to know the project; the hand-written webhook configuration and why; and the annotation on the `Bucket` CRD. Verify that it matches the code.
- [x] 5.4 Add the rule about Governance locks to the provider contract in `docs/object-stores.md`, and to `docs/buckets.md` the reserved names and where to change them. Verify that both match the design and the code.
- [x] 5.5 Add "How the protection works" to `docs/object-stores.md`: the two checks and why both are needed, which requests reach our webhook, what happens when the operator is down, and what to check if deletes are refused for every service. Verify it against the code and the webhook configuration.
- [x] 5.6 Update `docs/object-stores.md` and `CLAUDE.md` for the third check: the table of what deletes object stores, how the protection works, and the second hand-written webhook configuration. Verify against the code and the service catalog's code.

## 6. Integration check

- [x] 6.1 Run `task generate && task manifests`, then `task build`, `task test`, `task lint`, `task test:alerts`, `kustomize build config/overlays/dev` and `kustomize build config/samples`, and the `bucket`, `objectstore`, `objectstorageclass` and `service-enablement` e2e suites. Verify that all of them pass and that regenerating leaves no uncommitted differences.

## Workflow follow-up

- Archive the change once it has been reviewed.
- Update #11 and #12 with the differences listed in the proposal.
- Update the enhancement: turning off is refused while the project has buckets.
- In the provider's issues: add the contract, change the check for non-empty buckets to include a `Project` being deleted, and block S3 access for suspended projects.
- Open a `service-catalog` issue for a general way to refuse turning off a service while its resources exist.
- In the `infra` repo: follow the migration plan in the design.
