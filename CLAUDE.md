# object-storage

Datum Cloud object storage service. Built from [controller-template](https://github.com/milo-os/controller-template), bootstrapped from the `crm` service foundation and modeled after the `billing` service conventions.

## Architecture

- **CRD-based**: kubebuilder v4 CRDs under `objectstorage.datumapis.com/v1alpha1`, served by Milo's API server.
- **One controller manager**: `cmd/object-storage` runs the `operator` subcommand (controller-runtime). Reconcilers and admission webhooks are registered in `cmd/object-storage/cmd/operator.go`.
- **Milo control plane aware**: the `kubeconfigPath` operator config field points the manager at Milo's API server; empty means in-cluster config.
- **Platform and project resources**: `ObjectStorageClass` lives in the platform control plane, and `ObjectStore` and `Bucket` in each project's. See [Project resources](#project-resources).

## Repo layout

```
cmd/object-storage/     # binary entrypoint and cobra commands
api/objectstorage/v1alpha1/ # object storage CRD type definitions
api/example/v1alpha1/   # template example resource (reference only)
internal/webhook/       # admission webhooks, per API group
internal/validation/    # admission validation rules, per API group
test/e2e/               # chainsaw e2e tests, one folder per suite
test/alerts/            # promtool unit tests for the alert rules
test/servicecatalog/    # checks that the service catalog entry keeps projects' data
internal/config/        # operator configuration (ObjectStorageOperator)
internal/projects/      # connections to project control planes, and checks across all projects
config/base/            # CRDs and manager
config/resources-metrics/ # resource fields exported as metrics, for alerts
config/components/      # namespace, RBAC, leader election, activity policies, monitoring
config/components/service-catalog/ # Object Storage's entry in the service catalog, not in the dev overlay
config/overlays/dev/    # kind development overlay
hack/                   # boilerplate and generation helpers
hack/service-catalog/   # the service catalog for the e2e cluster
docs/runbooks/          # what to check when an alert fires
```

## Adding a resource

1. Add `api/objectstorage/v1alpha1/<kind>_types.go` with the type and list type, `+kubebuilder:object:root=true`, a `+kubebuilder:resource:scope=...` marker, and an `init()` that registers both through `SchemeBuilder.Register`.
2. Run `task generate && task manifests`. `hack/sync-crd-kustomization.sh` adds the CRD to `config/base/crd/kustomization.yaml`.

- Declare `Spec` as `json:"spec"`, without the `omitempty` the example resource has. An optional `spec` lets an object skip the checks on the fields inside it.
- Use a spec field, not a label, for anything a controller must confirm. A label change doesn't change `generation`, so `observedGeneration` can't show that the controller saw it.

## Admission webhooks

Follow the service-catalog layout. Webhooks live in `internal/webhook/<group>/v1alpha1` (package `v1alpha1`), expose `Setup<Kind>WebhookWithManager`, handle defaulting and logging, and delegate their rules to `internal/validation/<group>`. Put each rule in the first place that can express it: the CRD schema (required fields, lengths, enums), then a CEL rule (`+kubebuilder:validation:XValidation`), for example for immutable fields, and Go only for what CEL can't do, such as comparing with other objects. Cover schema and CEL rules with envtest. Validation functions are named `Validate<Kind>Create/Update/Delete`, return a `field.ErrorList`, and are covered by table-driven unit tests; the webhook turns the list into `apierrors.NewInvalid`. Every `+kubebuilder:webhook` marker must set `serviceName=object-storage-webhook`, the manager's webhook Service; controller-gen otherwise writes `webhook-service`, which does not exist.

When a rule compares with other objects, list them with the manager's `GetAPIReader()`, because the cache can be stale right after a change. If the list fails, return an internal error so the write is refused. On update, run the check only when the field it covers changes, so unrelated edits aren't blocked.

`serviceentitlement.yaml` and `serviceconsumer.yaml` in `config/base/webhook` are written by hand, because our controller-gen can't generate `matchConditions`. Their webhooks refuse to turn off Object Storage, or to delete the service catalog's record of a project, while that project has buckets. Keep the filters: without them, an outage of our webhook would keep every service from being turned off. Their lists of names must match `objectStorageServiceRefs` in `internal/webhook/services/v1alpha1`.

## Project resources

`ObjectStore` is the reference for a resource that lives in project control planes. The operator's `discovery.mode` says where those are:

- **`single`** (default): everything is in one cluster. For development and tests.
- **`milo`**: each project has its own control plane, and the manager connects to every `Ready` project. Staging and production need it.

Rules that follow from this:

- **Controllers** use the multi-cluster builder (`mcbuilder.ControllerManagedBy`) with the manager from `projects.NewManager`, and get the project's client with `GetCluster(ctx, req.ClusterName)`. Add the type to `PrestartInformers` in `internal/projects/manager.go`. Don't use the plain manager's client, which reads the platform.
- **Webhooks must not depend on a connection to a project.** Only the leader connects, and a new project's first request can arrive before that. `ObjectStore`'s webhooks read classes through `GetAPIReader()`, and buckets with `projects.BucketUsage`, which makes its own live request.
- **A webhook that needs to know the project** gets it from the request's user, where Milo adds it to `extra`. `projects.BucketUsage` is the reference. An object about another project, such as `ServiceConsumer`, names it in its spec. Whether the project is being deleted comes only from the platform's `Project`, because users can change what's inside the project. Treat anything it can't read as an error, and refuse.
- **Never block deleting the project.** Milo's deletes pass through our webhooks, so a check that refuses a delete must allow it when the `Project` is being deleted.
- **There is no list across projects.** `projects.ClassUsage` reads each project live, and treats one it can't read as an error, not as empty.
- Mark the type with `parent-contexts=Project`.
- Test Milo mode as in `internal/projects/milo_test.go`, with a separate API server for the platform and for each project.

## Service catalog entry

`config/components/service-catalog` makes the service catalog create an `ObjectStore` in each project that turns on Object Storage. **Edits to it can delete every project's data**, for example changing `phase` or `enablementPolicy.mode`, or renaming the `object-store` resource. Read "What deletes object stores" in `docs/object-stores.md` first.

- `test/servicecatalog` fails on these edits. Don't change it to make CI pass, unless the user is retiring the service on purpose.
- Keep the `kustomize.toolkit.fluxcd.io/prune: disabled` annotation on both objects and on the `ObjectStore` and `Bucket` CRDs.
- The versions in `hack/service-catalog/kustomization.yaml`, and `go.miloapis.com/service-catalog` in `go.mod`, must change together. See [External versions](#external-versions).

## Activity policies

Each user-facing resource gets an `ActivityPolicy` in `config/components/activity-policies/<kind>-policy.yaml` (listed in that component's kustomization) and a `test/activity-policies/<kind>.test.yaml`. Follow the `test-policy` skill: test every rule, assert exact summaries and links, and cover no-match cases (system actors, reads, status, failed and dry-run requests). Never copy actual output into an expectation. `task test:activity-policies` runs with `--fail-on-untested --fail-on-untested-rules`. Keep `ACTIVITYTOOL_VERSION` in the Taskfile and `activitytool-version` in `.github/workflows/activity-policies.yaml` in sync.

## Example resource

The template's example `Resource` kind is kept as a working reference: in its own `example.miloapis.com` API group: `api/example/v1alpha1/resource_types.go`, its reconciler in `internal/controller/example/`, its defaulting and validating webhooks in `internal/webhook/example/v1alpha1/` with their rules in `internal/validation/example/`, and a sample in `config/samples/`. Follow it when adding object storage resources, controllers, and webhooks. Remove it once real resources exist.

## Status conditions

When a provider controller reports on a resource, use two conditions with one writer each. `ObjectStorageClass` and `ObjectStore` are the references (`internal/controller/objectstorage/`), and share `readyFromProvider`.

- **`ProviderReady`**: written only by the provider controller, with `observedGeneration`.
- **`Ready`**: written only by this repo's controller, computed from `ProviderReady` by a function with no API client. This is the condition readers check.

| `ProviderReady` | `Ready` |
|---|---|
| Missing | `False`, reason `Pending` |
| `False` or `Unknown` | `False`, with the provider's reason |
| `True` | `True`, reason `Ready` |

This ignores the generation of `ProviderReady`, which is right only while nothing the provider acts on can change, as in `ObjectStorageClass` and `ObjectStore`. If the spec has an editable field that the provider acts on, treat a `ProviderReady` for an older generation as missing. Otherwise `Ready` would describe the old spec.

A resource whose deletion the provider holds with a finalizer is `Ready` `False` with reason `Deleting` until it's gone, whatever `ProviderReady` says.

Copy the provider's message only on resources customers can't read. `Bucket` is the reference for one they can: `bucketReady` doesn't use `readyFromProvider`. It writes every message itself, turns reasons it doesn't know into `Failed`, and reports `Updating` while `ProviderReady` is for another generation. Export condition types and reasons as constants from the API package.

Write status with `Status().Update(ctx, obj, client.FieldOwner(<manager>))` on the object you just read:

- If someone else wrote in between, the `resourceVersion` no longer matches and the API server returns a conflict. Return that error from `Reconcile`, and it retries with fresh data, so another writer's condition is never overwritten.
- The field owner doesn't prevent overwrites. It records in `managedFields` which controller changed what.
- Skip the write when nothing changed, or the update triggers another reconcile forever.
- Don't use `client.Apply`, which is deprecated, or a merge patch without a `resourceVersion`, which replaces the whole `conditions` list.

## Reconcile errors

Return an error from `Reconcile` only when a retry can fix it.

- **A failure no retry can fix**: set a condition naming the case and return `reconcile.TerminalError(err)`.
- **A wait for something else**: set a condition, watch what you wait for, and return no error; if you cannot watch it, return `ctrl.Result{RequeueAfter: <interval>}`. Do not use `Result.Requeue`.
- **Anything else** (timeouts, conflicts, server errors): return the error.

## Verification

```bash
export TASK_X_REMOTE_TASKFILES=1
export KUBEBUILDER_ASSETS="$(./hack/envtest-assets.sh)"   # the controller tests fail at startup without it
task generate && task manifests
task build && task test && task lint
task test:alerts            # after changing an alert rule
kustomize build config/overlays/dev

# End to end, against the test-infra kind cluster (the user creates it with task dev:setup)
task dev:deploy
task dev:service-catalog    # needed by the service-enablement suite
task test:e2e -- <suite>    # a folder under test/e2e; omit to run all
```

Add a chainsaw suite under `test/e2e/<suite>/` for each resource's controller and webhook behavior.

## External versions

Renovate must be able to update every external version we pin. It uses Datum's shared preset plus the rules in `renovate.json`, and lists everything it finds on the Dependency Dashboard (issue #4).

- **Found without a rule:** `go.mod`, Dockerfile images, GitHub Actions, and in a kustomization, `newTag` and `?ref=` in GitHub URLs.
- **Taskfile and workflow variables:** end the name in `VERSION`, and put `# renovate: datasource=<source> depName=<name>` on the line above.
- **Anything else**, such as a `raw.githubusercontent.com` URL: add a rule to `customManagers` in `renovate.json`.
- **Better than a new pin:** take the version from one that is already tracked, as `hack/envtest-assets.sh` does with `go.mod`.

Two groups are never merged by Renovate:

- **Service catalog for e2e:** the service catalog must be the version production runs, both in `hack/service-catalog` and as `go.miloapis.com/service-catalog` in `go.mod`, and billing the version in that release's `go.mod`. A newer billing release alone is not a reason to update.
- **Code generators:** run `task generate && task manifests` on the branch and commit the changes.

## Metrics and logs

To alert on a resource's status, don't add a Go metric. Export its fields with `kube-state-metrics` configuration in `config/resources-metrics`, and write the alert on those metrics. `ObjectStorageDefaultClassNotReady` is the reference.

- Export `status_condition`, `generation` and `observed_generation`, plus any spec field the alert needs.
- Write the rule as "should be ready `unless` it is ready for the current generation", so a missing or outdated `Ready` also fires.
- Group by `resource_name`; the exporter's scrape config renames `name` to it.
- The `infra` repo must deploy the configuration before the alert can fire.
- The exporter reads the platform control plane. Before using this for a resource in project control planes, such as `ObjectStore`, check that it can be read there.

Each alert in `config/components/prometheus-controller-manager/vmrule.yaml` gets a test in `test/alerts/alerts.test.yaml`: when it fires, and the cases it must stay quiet for. Work out the expected firing times from the rule; never copy promtool output into an expectation. `task test:alerts` runs them, and so does CI. Each alert also gets a section in `docs/runbooks/README.md`, which its `runbook_url` links to.

Create every metric and logger through `go.miloapis.com/instrumentation`, naming labels with its labels constants. The instrumentation adoption test enforces this; see https://github.com/milo-os/instrumentation/blob/main/ADOPTING.md.
